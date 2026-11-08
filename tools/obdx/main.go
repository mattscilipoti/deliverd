// obdx: explore a BLE ELM327-style OBD adapter (e.g. VeePeak OBDCheck BLE+).
//
// Purpose: scan for the adapter, connect, list its GATT services and
// characteristics, pick a notify and a write characteristic, then give a raw
// command prompt for trying ELM327 / OBD requests (hunting for the Toyota
// odometer request). Go port of tools/obd_explore.py.
//
// Usage:
//
//	obdx                         scan, pick a device
//	obdx -a AA:BB:CC:DD:EE:FF    connect to that address (still scans to find it)
//	obdx -notify fff1 -write fff2
//
// Prompt commands: :init  :hdr <id>  :quit ; anything else is sent as typed.
// Runs on the host (needs BlueZ); it cannot see Bluetooth from the devcontainer.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"tinygo.org/x/bluetooth"
)

var adapter = bluetooth.DefaultAdapter

// likely lists characteristic UUID fragments BLE ELM327 adapters commonly use.
var likely = []string{"fff1", "fff2", "ffe1", "bef8d6c9"}

var initCmds = []string{"ATZ", "ATE0", "ATL0", "ATH1", "ATSP6"}

func main() {
	addr := flag.String("a", "", "device address to connect to")
	notifyFlag := flag.String("notify", "", "notify characteristic UUID (or fragment)")
	writeFlag := flag.String("write", "", "write characteristic UUID (or fragment)")
	probe := flag.Bool("probe", false, "run the unattended odometer probe, then exit")
	sweeps := flag.Bool("sweep", false, "run phase 2 sweeps (other ECUs, service 1A), then exit")
	scan := flag.Bool("scan", false, "scan CAN IDs 700-7F7 for ECUs, then exit")
	session := flag.Bool("session", false, "try diagnostic sessions on 7C0 and sweep inside them, then exit")
	hdrs := flag.String("hdrs", "", "with -sweep: comma-separated request IDs to sweep with service 21 instead of the defaults")
	svc := flag.String("svc", "21", "with -sweep -hdrs: service to sweep, e.g. 21 or 22")
	canmap := flag.Bool("canmap", false, "map active CAN broadcast IDs with filtered captures, then exit (-secs = seconds per ID)")
	odo := flag.Bool("odo", false, "read the odometer from broadcast CAN ID 611, then exit")
	listenMode := flag.Bool("listen", false, "passively monitor CAN broadcast frames (ATMA), then exit")
	secs := flag.Int("secs", 20, "with -listen: seconds to capture")
	out := flag.String("o", "probe.log", "probe log file")
	note := flag.String("note", "", "free text for the log, e.g. dash odometer reading")
	flag.Parse()

	must(adapter.Enable(), "enable adapter")
	res := pickDevice(*addr, *probe || *sweeps || *scan || *session || *listenMode || *canmap || *odo)
	var dev bluetooth.Device
	var err error
	for try := 1; try <= 4; try++ { // first connect often fails transiently
		fmt.Printf("Connecting to %s (try %d) ...\n", res.Address.String(), try)
		dev, err = adapter.Connect(res.Address, bluetooth.ConnectionParams{})
		if err == nil {
			break
		}
		fmt.Println("  ", err)
		time.Sleep(2 * time.Second)
	}
	must(err, "connect")
	defer dev.Disconnect()

	notify, write := pickChars(dev, *notifyFlag, *writeFlag)
	if notify == nil || write == nil {
		fatal("could not choose notify/write characteristics; use -notify and -write")
	}
	fmt.Printf("\nUsing notify=%s write=%s\n", notify.UUID().String(), write.UUID().String())

	var mu sync.Mutex
	var buf []byte
	prompt := make(chan struct{}, 1)
	must(notify.EnableNotifications(func(b []byte) {
		mu.Lock()
		buf = append(buf, b...)
		hasPrompt := strings.Contains(string(buf), ">")
		mu.Unlock()
		if hasPrompt {
			select {
			case prompt <- struct{}{}:
			default:
			}
		}
	}), "enable notifications")

	send := func(cmd string, timeout time.Duration) string {
		mu.Lock()
		buf = nil
		mu.Unlock()
		select { // drain a stale signal
		case <-prompt:
		default:
		}
		data := []byte(cmd + "\r")
		if _, err := write.Write(data); err != nil {
			if _, err2 := write.WriteWithoutResponse(data); err2 != nil {
				fmt.Println("write failed:", err, "/", err2)
				return "WRITE FAILED"
			}
		}
		select {
		case <-prompt:
		case <-time.After(timeout):
			fmt.Println("(timeout, no '>' prompt; partial reply follows)")
		}
		mu.Lock()
		text := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(string(buf), "\r", "\n"), ">", ""))
		mu.Unlock()
		if text == "" {
			text = "(empty)"
		}
		fmt.Println(text)
		return text
	}

	// listen starts ATMA (monitor all), captures for d, then sends a CR to stop it.
	listen := func(d time.Duration) string {
		mu.Lock()
		buf = nil
		mu.Unlock()
		select {
		case <-prompt:
		default:
		}
		wr := func(s string) {
			data := []byte(s)
			if _, err := write.Write(data); err != nil {
				write.WriteWithoutResponse(data)
			}
		}
		wr("ATMA\r")
		select {
		case <-prompt:
			// The ELM ended monitoring itself (e.g. BUFFER FULL). Do NOT send a CR:
			// a bare CR repeats the previous command and would restart ATMA.
		case <-time.After(d):
			wr("\r") // any character stops monitoring
			select {
			case <-prompt:
			case <-time.After(5 * time.Second):
			}
		}
		time.Sleep(150 * time.Millisecond) // let trailing frames/STOPPED arrive
		mu.Lock()
		text := strings.ReplaceAll(string(buf), "\r", "\n")
		mu.Unlock()
		return text
	}

	if *probe || *sweeps || *scan || *session || *listenMode || *canmap || *odo {
		f, err := os.Create(*out)
		must(err, "create log")
		defer f.Close()
		lw := io.MultiWriter(os.Stdout, f)
		switch {
		case *odo:
			runOdo(lw, send, listen)
		case *canmap:
			runCanMap(lw, send, listen, time.Duration(*secs)*time.Second, *note)
		case *listenMode:
			runListen(lw, send, listen, time.Duration(*secs)*time.Second, *note)
		case *scan:
			runScan(lw, send, *note)
		case *session:
			runSession(lw, send, *note)
		case *sweeps:
			if *hdrs != "" {
				runSweepList(lw, send, strings.Split(*hdrs, ","), *svc, *note)
			} else {
				runSweeps(lw, send, *note)
			}
		default:
			runProbe(lw, send, *note)
		}
		fmt.Println("log written to", *out)
		return
	}

	fmt.Println("Ready. Try :init, then 0100, 010C, ATDP. :quit to exit.")
	in := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("obd> ")
		if !in.Scan() {
			break
		}
		line := strings.TrimSpace(in.Text())
		switch {
		case line == "":
		case line == ":quit":
			return
		case line == ":init":
			for _, c := range initCmds {
				fmt.Println("> " + c)
				t := 6 * time.Second
				if c == "ATZ" {
					t = 10 * time.Second
				}
				send(c, t)
			}
		case strings.HasPrefix(line, ":hdr "):
			send("ATSH"+strings.TrimSpace(line[5:]), 6*time.Second)
		default:
			send(line, 6*time.Second)
		}
	}
}

// pickDevice scans 8s, then either matches addr or lets the user choose.
func pickDevice(addr string, auto bool) bluetooth.ScanResult {
	fmt.Println("Scanning 8s for BLE devices...")
	seen := map[string]bluetooth.ScanResult{}
	go func() {
		time.Sleep(8 * time.Second)
		adapter.StopScan()
	}()
	must(adapter.Scan(func(_ *bluetooth.Adapter, r bluetooth.ScanResult) {
		seen[r.Address.String()] = r
	}), "scan")

	devs := make([]bluetooth.ScanResult, 0, len(seen))
	for _, r := range seen {
		devs = append(devs, r)
	}
	sort.Slice(devs, func(i, j int) bool { return devs[i].RSSI > devs[j].RSSI })
	if addr != "" {
		for _, r := range devs {
			if strings.EqualFold(r.Address.String(), addr) {
				return r
			}
		}
		fatal("address " + addr + " not seen in scan")
	}
	if len(devs) == 0 {
		fatal("no devices found; is the adapter powered (car ignition on)?")
	}
	if auto { // unattended: first device whose name looks like an OBD adapter
		for _, r := range devs {
			l := strings.ToLower(r.LocalName())
			for _, h := range []string{"obd", "veepeak", "vlink", "elm", "carista"} {
				if strings.Contains(l, h) {
					return r
				}
			}
		}
		fatal("no OBD-looking device found; pass -a <address>")
	}
	for i, r := range devs {
		name := r.LocalName()
		if name == "" {
			name = "?"
		}
		flag := " "
		l := strings.ToLower(name)
		for _, h := range []string{"obd", "veepeak", "vlink", "elm", "carista"} {
			if strings.Contains(l, h) {
				flag = "*"
			}
		}
		fmt.Printf("%s[%d] %-28s %s  rssi=%d\n", flag, i, name, r.Address.String(), r.RSSI)
	}
	fmt.Print("Pick index: ")
	var s string
	fmt.Scanln(&s)
	i, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || i < 0 || i >= len(devs) {
		fatal("bad index")
	}
	return devs[i]
}

// pickChars prints the GATT table and chooses notify and write characteristics.
// The library does not expose characteristic property flags, so the choice is by
// UUID: explicit flags first, then likely UUIDs, then (for write) the notify one.
func pickChars(dev bluetooth.Device, notifyFrag, writeFrag string) (notify, write *bluetooth.DeviceCharacteristic) {
	svcs, err := dev.DiscoverServices(nil)
	must(err, "discover services")
	var all []bluetooth.DeviceCharacteristic
	fmt.Println("\nGATT table:")
	for _, s := range svcs {
		fmt.Printf("  service %s\n", s.UUID().String())
		chars, err := s.DiscoverCharacteristics(nil)
		if err != nil {
			fmt.Println("    (characteristics failed:", err, ")")
			continue
		}
		for _, c := range chars {
			fmt.Printf("    char %s\n", c.UUID().String())
			all = append(all, c)
		}
	}
	find := func(frags []string) *bluetooth.DeviceCharacteristic {
		for _, f := range frags {
			f = strings.ToLower(f)
			for i := range all {
				if strings.Contains(strings.ToLower(all[i].UUID().String()), f) {
					return &all[i]
				}
			}
		}
		return nil
	}
	if notifyFrag != "" {
		notify = find([]string{notifyFrag})
	} else {
		notify = find([]string{"fff1", "ffe1", "bef8d6c9"})
	}
	if writeFrag != "" {
		write = find([]string{writeFrag})
	} else {
		write = find([]string{"fff2", "ffe1", "bef8d6c9"})
		if write == nil {
			write = notify
		}
	}
	return
}

func must(err error, what string) {
	if err != nil {
		fatal(what + ": " + err.Error())
	}
}

func fatal(msg string) {
	fmt.Fprintln(os.Stderr, "error:", msg)
	os.Exit(1)
}
