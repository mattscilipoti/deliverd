// Package elmble is the recorder's link to a BLE ELM327 adapter (Veepeak OBDCheck BLE+):
// scan, connect (retrying: the first connect often fails), find the fff1 notify and fff2
// write characteristics, and speak ELM327 text over them. It implements recorder.Adapter.
// Unlike the one-shot tools it reports a lost link as an error, so the recorder can
// reconnect. Needs BlueZ on the host; there is no Bluetooth in the devcontainer.
package elmble

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"tinygo.org/x/bluetooth"
)

var adapter = bluetooth.DefaultAdapter

// last is the address of the adapter we connected to before. After a dropped link BlueZ still knows
// the device, so reconnecting to it directly takes about two seconds; the 8 second scan is only the
// fallback (first connect, or the direct attempt failing).
var last *bluetooth.Address

// Link is one connection to the adapter.
type Link struct {
	mu       sync.Mutex
	dev      bluetooth.Device
	write    *bluetooth.DeviceCharacteristic
	buf      []byte
	prompt   chan struct{}
	timeouts int // consecutive requests with no prompt
	dead     bool
	req      sync.Mutex // one request at a time
}

// Connect scans for the adapter (the given address, or the first device whose name looks
// like an OBD adapter) and connects. It does not initialise the ELM; the recorder does.
func Connect(addr string, logf func(string)) (*Link, error) {
	if err := adapter.Enable(); err != nil {
		return nil, fmt.Errorf("enable adapter: %w", err)
	}
	if last != nil && addr == "" {
		if l, err := dial(*last); err == nil {
			logf("reconnected directly (no scan)")
			return l, nil
		}
		logf("direct reconnect failed; scanning")
	}
	seen := map[string]bluetooth.ScanResult{}
	var mu sync.Mutex
	go func() { time.Sleep(8 * time.Second); adapter.StopScan() }()
	if err := adapter.Scan(func(_ *bluetooth.Adapter, r bluetooth.ScanResult) {
		mu.Lock()
		seen[r.Address.String()] = r
		mu.Unlock()
	}); err != nil {
		return nil, fmt.Errorf("scan: %w", err)
	}
	mu.Lock()
	var pick *bluetooth.ScanResult
	for _, r := range seen {
		r := r
		l := strings.ToLower(r.LocalName())
		if addr != "" {
			if strings.EqualFold(r.Address.String(), addr) {
				pick = &r
				break
			}
			continue
		}
		for _, h := range []string{"obd", "veepeak", "vlink", "elm", "carista"} {
			if strings.Contains(l, h) {
				pick = &r
			}
		}
	}
	n := len(seen)
	mu.Unlock()
	if pick == nil {
		return nil, fmt.Errorf("no OBD adapter in range (%d BLE devices seen)", n)
	}
	var err error
	for try := 1; try <= 3; try++ {
		var l *Link
		if l, err = dial(pick.Address); err == nil {
			a := pick.Address
			last = &a
			logf(fmt.Sprintf("connected to %s (signal %d dBm)", pick.Address.String(), pick.RSSI))
			return l, nil
		}
		logf(fmt.Sprintf("connect try %d failed: %v", try, err))
		time.Sleep(3 * time.Second)
	}
	return nil, err
}

func dial(addr bluetooth.Address) (*Link, error) {
	dev, err := adapter.Connect(addr, bluetooth.ConnectionParams{})
	if err != nil {
		return nil, err
	}
	svcs, err := dev.DiscoverServices(nil)
	if err != nil {
		dev.Disconnect()
		return nil, fmt.Errorf("discover services: %w", err)
	}
	// The adapter lists fff1 twice: in service fff0 (the ELM327 serial service) and again in a vendor
	// service. Use the notify and write characteristics of one service, the first that has both.
	var all [][]bluetooth.DeviceCharacteristic
	var uuids [][]string
	for _, s := range svcs {
		chars, err := s.DiscoverCharacteristics(nil)
		if err != nil {
			chars = nil
		}
		all = append(all, chars)
		var u []string
		for _, c := range chars {
			u = append(u, c.UUID().String())
		}
		uuids = append(uuids, u)
	}
	si, ni, wi, ok := PickPair(uuids)
	if !ok {
		dev.Disconnect()
		return nil, errors.New("fff1/fff2 characteristics not found in one service")
	}
	notify, write := &all[si][ni], &all[si][wi]
	l := &Link{dev: dev, write: write, prompt: make(chan struct{}, 1)}
	if err := notify.EnableNotifications(func(p []byte) {
		l.mu.Lock()
		l.buf = append(l.buf, p...)
		has := strings.Contains(string(l.buf), ">")
		l.mu.Unlock()
		if has {
			select {
			case l.prompt <- struct{}{}:
			default:
			}
		}
	}); err != nil {
		dev.Disconnect()
		return nil, fmt.Errorf("enable notifications: %w", err)
	}
	return l, nil
}

// PickPair chooses the notify (fff1) and write (fff2) characteristics from the per-service lists of
// characteristic UUIDs: the first service that has both. It returns the service index and the two
// characteristic indexes. The Veepeak lists fff1 in two services; taking the last one (the vendor
// service) makes enabling notifications fail with "Operation is not supported".
func PickPair(uuids [][]string) (svc, notify, write int, ok bool) {
	for si, list := range uuids {
		n, w := -1, -1
		for i, u := range list {
			u = strings.ToLower(u)
			if n < 0 && strings.Contains(u, "fff1") {
				n = i
			}
			if w < 0 && strings.Contains(u, "fff2") {
				w = i
			}
		}
		if n >= 0 && w >= 0 {
			return si, n, w, true
		}
	}
	return 0, 0, 0, false
}

// Close lets go of the adapter, so another app can connect.
func (l *Link) Close() { l.dev.Disconnect() }

// alive asks BlueZ whether the device is still connected.
func (l *Link) alive() bool {
	ok, err := l.dev.Connected()
	return err == nil && ok
}

func (l *Link) take() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(string(l.buf), "\r", "\n"), ">", ""))
}

func (l *Link) reset() {
	l.mu.Lock()
	l.buf = nil
	l.mu.Unlock()
	select {
	case <-l.prompt:
	default:
	}
}

func (l *Link) put(data []byte) error {
	if _, err := l.write.Write(data); err != nil {
		if _, err2 := l.write.WriteWithoutResponse(data); err2 != nil {
			l.dead = true
			return fmt.Errorf("write failed: %v", err)
		}
	}
	return nil
}

// Send sends one command and returns the reply text. A request with no reply in time returns
// what arrived (often nothing) without an error, like any slow answer; three in a row, or a
// timeout with BlueZ reporting the device gone, is a lost link.
func (l *Link) Send(cmd string, timeout time.Duration) (string, error) {
	l.req.Lock()
	defer l.req.Unlock()
	if l.dead {
		return "", errors.New("link is down")
	}
	l.reset()
	if err := l.put([]byte(cmd + "\r")); err != nil {
		return "", err
	}
	select {
	case <-l.prompt:
		l.timeouts = 0
	case <-time.After(timeout):
		l.timeouts++
		if !l.alive() || l.timeouts >= 3 {
			l.dead = true
			return l.take(), fmt.Errorf("adapter not answering (%d timeouts in a row)", l.timeouts)
		}
	}
	return l.take(), nil
}

// Listen runs monitor-all (ATMA) for d, then stops it, and returns the frames. A bare CR must
// not be sent after the adapter ended monitoring itself (BUFFER FULL): it would repeat ATMA.
func (l *Link) Listen(d time.Duration) (string, error) {
	l.req.Lock()
	defer l.req.Unlock()
	if l.dead {
		return "", errors.New("link is down")
	}
	l.reset()
	if err := l.put([]byte("ATMA\r")); err != nil {
		return "", err
	}
	select {
	case <-l.prompt:
	case <-time.After(d):
		if err := l.put([]byte("\r")); err != nil {
			return "", err
		}
		select {
		case <-l.prompt:
		case <-time.After(5 * time.Second):
			if !l.alive() {
				l.dead = true
				return "", errors.New("adapter gone while listening")
			}
		}
	}
	time.Sleep(100 * time.Millisecond) // trailing frames and STOPPED
	return l.take(), nil
}
