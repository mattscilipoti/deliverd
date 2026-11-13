// ble.go: the real adapter. Scans for a BLE ELM327 (VeePeak OBDCheck BLE+),
// connects (retrying: the first connect often fails), finds the fff1 notify and
// fff2 write characteristics and speaks ELM327 text over them. Runs on the host
// (needs BlueZ), not in the devcontainer. Mirrors the connection logic of obdx.
package main

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"tinygo.org/x/bluetooth"
)

type bleELM struct {
	mu      sync.Mutex
	dev     bluetooth.Device
	write   *bluetooth.DeviceCharacteristic
	buf     []byte
	prompt  chan struct{}
	hdr     string
	up      bool
	scratch sync.Mutex // one request at a time
}

var adapter = bluetooth.DefaultAdapter

func ConnectBLE(addr string, log func(string)) (*bleELM, error) {
	if err := adapter.Enable(); err != nil {
		return nil, fmt.Errorf("enable adapter: %w", err)
	}
	seen := map[string]bluetooth.ScanResult{}
	go func() { time.Sleep(8 * time.Second); adapter.StopScan() }()
	if err := adapter.Scan(func(_ *bluetooth.Adapter, r bluetooth.ScanResult) { seen[r.Address.String()] = r }); err != nil {
		return nil, fmt.Errorf("scan: %w", err)
	}
	var pick *bluetooth.ScanResult
	for _, r := range seen {
		r := r
		l := strings.ToLower(r.LocalName())
		if addr != "" && strings.EqualFold(r.Address.String(), addr) {
			pick = &r
			break
		}
		for _, h := range []string{"obd", "veepeak", "vlink", "elm", "carista"} {
			if addr == "" && strings.Contains(l, h) {
				pick = &r
			}
		}
	}
	if pick == nil {
		return nil, fmt.Errorf("no OBD adapter in range (%d BLE devices seen); is the ignition on? pass -a <address>", len(seen))
	}
	var err error
	for try := 1; try <= 4; try++ {
		log(fmt.Sprintf("connecting to %s (try %d)", pick.Address.String(), try))
		var b *bleELM
		if b, err = dial(*pick); err == nil {
			return b, nil
		}
		log(fmt.Sprintf("connect try %d failed: %v", try, err))
		time.Sleep(3 * time.Second)
	}
	return nil, err
}

func dial(r bluetooth.ScanResult) (*bleELM, error) {
	dev, err := adapter.Connect(r.Address, bluetooth.ConnectionParams{})
	if err != nil {
		return nil, err
	}
	svcs, err := dev.DiscoverServices(nil)
	if err != nil {
		dev.Disconnect()
		return nil, fmt.Errorf("discover services: %w", err)
	}
	var notify, write *bluetooth.DeviceCharacteristic
	// fff1 is listed in two services; use the notify and write pair of the first service that has both
	// (the last fff1 belongs to a vendor service and fails with "Operation is not supported").
	for _, s := range svcs {
		chars, err := s.DiscoverCharacteristics(nil)
		if err != nil {
			continue
		}
		var n, w *bluetooth.DeviceCharacteristic
		for i := range chars {
			u := strings.ToLower(chars[i].UUID().String())
			if n == nil && strings.Contains(u, "fff1") {
				c := chars[i]
				n = &c
			}
			if w == nil && strings.Contains(u, "fff2") {
				c := chars[i]
				w = &c
			}
		}
		if n != nil && w != nil {
			notify, write = n, w
			break
		}
	}
	if notify == nil || write == nil {
		dev.Disconnect()
		return nil, fmt.Errorf("fff1/fff2 characteristics not found")
	}
	b := &bleELM{dev: dev, write: write, prompt: make(chan struct{}, 1), up: true}
	if err := notify.EnableNotifications(func(p []byte) {
		b.mu.Lock()
		b.buf = append(b.buf, p...)
		has := strings.Contains(string(b.buf), ">")
		b.mu.Unlock()
		if has {
			select {
			case b.prompt <- struct{}{}:
			default:
			}
		}
	}); err != nil {
		dev.Disconnect()
		return nil, fmt.Errorf("enable notifications: %w", err)
	}
	for _, c := range []string{"ATZ", "ATE0", "ATL0", "ATH1", "ATSP6"} {
		t := 6 * time.Second
		if c == "ATZ" {
			t = 10 * time.Second
		}
		if _, err := b.raw(c, t); err != nil {
			b.Close()
			return nil, fmt.Errorf("init %s: %w", c, err)
		}
	}
	return b, nil
}

func (b *bleELM) raw(cmd string, timeout time.Duration) (string, error) {
	b.mu.Lock()
	b.buf = nil
	b.mu.Unlock()
	select {
	case <-b.prompt:
	default:
	}
	data := []byte(cmd + "\r")
	if _, err := b.write.Write(data); err != nil {
		if _, err2 := b.write.WriteWithoutResponse(data); err2 != nil {
			b.up = false
			return "", fmt.Errorf("write failed: %v", err)
		}
	}
	select {
	case <-b.prompt:
	case <-time.After(timeout):
		return b.take(), fmt.Errorf("timeout waiting for the adapter")
	}
	return b.take(), nil
}

func (b *bleELM) take() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(string(b.buf), "\r", "\n"), ">", ""))
}

func (b *bleELM) Query(header, cmd string, timeout time.Duration) (string, error) {
	b.scratch.Lock()
	defer b.scratch.Unlock()
	if header != b.hdr {
		if _, err := b.raw("ATSH"+header, 3*time.Second); err != nil {
			return "", err
		}
		b.hdr = header
	}
	return b.raw(cmd, timeout)
}

// Listen filters to one CAN ID, monitors for d, stops, and restores the filter.
func (b *bleELM) Listen(filterID string, d time.Duration) (string, error) {
	b.scratch.Lock()
	defer b.scratch.Unlock()
	if _, err := b.raw("ATCRA"+filterID, 3*time.Second); err != nil {
		return "", err
	}
	b.mu.Lock()
	b.buf = nil
	b.mu.Unlock()
	select {
	case <-b.prompt:
	default:
	}
	b.write.WriteWithoutResponse([]byte("ATMA\r"))
	select {
	case <-b.prompt:
	case <-time.After(d):
		b.write.WriteWithoutResponse([]byte("\r"))
		select {
		case <-b.prompt:
		case <-time.After(5 * time.Second):
		}
	}
	time.Sleep(150 * time.Millisecond)
	text := b.take()
	b.raw("ATAR", 3*time.Second) // clear the receive filter
	return text, nil
}

func (b *bleELM) Connected() bool { return b.up }
func (b *bleELM) Close()          { b.up = false; b.dev.Disconnect() }
