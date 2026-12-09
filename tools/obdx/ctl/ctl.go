// Package ctl is the recorder's control socket. The recorder owns the Bluetooth adapter, which
// takes one connection, so the one-shot tools (-probe, -sweep, -hybridlog, ...) ask the recorder
// for a "turn" instead of connecting themselves. During a turn the recorder pauses sampling
// (Recorder.Do writes the paused/resumed markers and restores the adapter afterwards) and
// forwards the tool's commands to the adapter. Only read-only requests are forwarded.
//
// The protocol is one JSON object per line over a Unix socket (mode 0600), request then reply:
//
//	{"op":"turn","reason":"sweep"}        -> {"ok":true} once the recorder has paused (may take a few seconds)
//	{"op":"send","cmd":"ATSH7E2","ms":4000} -> {"ok":true,"text":"OK"}      (only inside a turn)
//	{"op":"listen","ms":4000}             -> {"ok":true,"text":"..."}        (only inside a turn)
//	{"op":"end"}                          -> {"ok":true}                     (also: closing the connection)
//	{"op":"wake"} {"op":"mark","label":"x"} {"op":"status"}                 (any time, no turn)
//	{"op":"odo-fast","ms":90000,"ttl_s":1800} -> {"ok":true}   read the odometer every ms for ttl_s seconds
//	{"op":"odo-normal"}                       -> {"ok":true}   back to once per session
//
// odo-fast needs ms >= 30000 and 0 < ttl_s <= 7200; sending it again replaces both (a heartbeat).
//
// Errors come back as {"ok":false,"err":"..."}.
package ctl

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"obdx/recorder"
)

// SocketName is the socket's file name inside the database directory.
const SocketName = "obdx.sock"

// SocketPath is where the recorder for dbdir listens.
func SocketPath(dbdir string) string {
	if abs, err := filepath.Abs(dbdir); err == nil {
		dbdir = abs
	}
	return filepath.Join(dbdir, SocketName)
}

// Host is what the server needs from the recorder (*recorder.Recorder satisfies it).
type Host interface {
	Do(ctx context.Context, reason string, fn func(recorder.Adapter) error) error
	Wake()
	Mark(label string)
	Status() recorder.Status
	BoostOdometer(every, ttl time.Duration)
	ClearBoost()
}

type request struct {
	Op     string `json:"op"`
	Reason string `json:"reason,omitempty"`
	Cmd    string `json:"cmd,omitempty"`
	Ms     int    `json:"ms,omitempty"`
	TTLs   int    `json:"ttl_s,omitempty"`
	Label  string `json:"label,omitempty"`
}

type reply struct {
	OK   bool   `json:"ok"`
	Text string `json:"text,omitempty"`
	Err  string `json:"err,omitempty"`
}

// Limits of odo-fast: the shortest interval between odometer reads and the longest boost.
const (
	MinBoostMs   = 30000
	MaxBoostTTLs = 7200
)

// MaxTurn caps one turn; a tool that dies or hangs cannot keep the recorder paused longer.
var MaxTurn = 30 * time.Minute

const maxListen = 10 * time.Minute

var hexReq = regexp.MustCompile(`^[0-9A-F]{2,}$`)

// atRefused are adapter commands that would reset or reconfigure it under the recorder.
var atRefused = []string{"ATZ", "ATWS", "ATD", "ATPP", "ATBR", "ATIB", "ATSP", "ATTP", "ATFI", "ATSI"}

// Allowed reports whether cmd may be forwarded: AT settings that do not reset the adapter, and
// OBD requests that only read (services 01, 02, 03, 07, 09, 0A, 19, 1A, 21, 22).
func Allowed(cmd string) error {
	c := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(cmd), " ", ""))
	if c == "" {
		return errors.New("empty command")
	}
	if strings.HasPrefix(c, "AT") {
		for _, p := range atRefused {
			if c == p || (p != "ATD" && strings.HasPrefix(c, p)) {
				return fmt.Errorf("%s is not forwarded: it would reset or reconfigure the adapter", c)
			}
		}
		return nil
	}
	if !hexReq.MatchString(c) {
		return fmt.Errorf("%q is neither an AT command nor a hex request", cmd)
	}
	switch c[:2] {
	case "01", "02", "03", "07", "09", "0A", "19", "1A", "21", "22":
		return nil
	}
	return fmt.Errorf("service %s is not read-only; refused", c[:2])
}

// IsInit reports the adapter-setup commands every tool sends first (reset and protocol choice).
// Through the socket they are skipped on the client side, because the recorder has already set
// the adapter up and the server refuses them.
func IsInit(cmd string) bool {
	c := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(cmd), " ", ""))
	return c == "ATZ" || strings.HasPrefix(c, "ATSP")
}

// Serve listens on path until ctx ends. A stale socket file is removed first (the caller holds
// the recorder lock, so no other recorder owns it). It returns when the listener is closed.
func Serve(ctx context.Context, path string, h Host, logf func(string)) error {
	os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	os.Chmod(path, 0o600)
	go func() {
		<-ctx.Done()
		ln.Close()
	}()
	defer os.Remove(path)
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go serveConn(ctx, c, h, logf)
	}
}

func serveConn(ctx context.Context, c net.Conn, h Host, logf func(string)) {
	defer c.Close()
	in := bufio.NewScanner(c)
	in.Buffer(make([]byte, 64*1024), 64*1024)
	out := json.NewEncoder(c)
	for in.Scan() {
		var rq request
		if err := json.Unmarshal(in.Bytes(), &rq); err != nil {
			out.Encode(reply{Err: "bad request: " + err.Error()})
			continue
		}
		switch rq.Op {
		case "wake":
			h.Wake()
			out.Encode(reply{OK: true})
		case "mark":
			if strings.TrimSpace(rq.Label) == "" {
				out.Encode(reply{Err: "mark needs a label"})
				continue
			}
			h.Mark(rq.Label)
			out.Encode(reply{OK: true})
		case "odo-fast":
			if rq.Ms < MinBoostMs {
				out.Encode(reply{Err: fmt.Sprintf("odo-fast: ms must be at least %d (each odometer read blocks requests for about 5 s)", MinBoostMs)})
				continue
			}
			if rq.TTLs <= 0 || rq.TTLs > MaxBoostTTLs {
				out.Encode(reply{Err: fmt.Sprintf("odo-fast: ttl_s must be 1 to %d", MaxBoostTTLs)})
				continue
			}
			h.BoostOdometer(time.Duration(rq.Ms)*time.Millisecond, time.Duration(rq.TTLs)*time.Second)
			out.Encode(reply{OK: true})
		case "odo-normal":
			h.ClearBoost()
			out.Encode(reply{OK: true})
		case "status":
			b, _ := json.Marshal(h.Status())
			out.Encode(reply{OK: true, Text: string(b)})
		case "turn":
			runTurn(ctx, c, in, out, h, rq.Reason, logf)
			return // a turn always ends the connection
		default:
			out.Encode(reply{Err: "unknown op " + rq.Op + " (outside a turn only wake, mark, status and turn work)"})
		}
	}
}

// runTurn asks the recorder to pause, then serves send/listen until the client ends the turn,
// hangs up, or MaxTurn passes.
func runTurn(ctx context.Context, c net.Conn, in *bufio.Scanner, out *json.Encoder, h Host, reason string, logf func(string)) {
	if reason == "" {
		reason = "control socket"
	}
	tctx, cancel := context.WithTimeout(ctx, MaxTurn)
	defer cancel()
	err := h.Do(tctx, reason, func(ad recorder.Adapter) error {
		if ad == nil {
			out.Encode(reply{Err: "the recorder has no adapter link at the moment; try again when it is connected"})
			return errors.New("no adapter")
		}
		if tctx.Err() != nil { // the client gave up while queued
			return tctx.Err()
		}
		if logf != nil {
			logf("control socket: " + reason + " has the adapter")
		}
		out.Encode(reply{OK: true})
		for {
			c.SetReadDeadline(time.Now().Add(MaxTurn))
			if !in.Scan() {
				return nil // hung up
			}
			var rq request
			if err := json.Unmarshal(in.Bytes(), &rq); err != nil {
				out.Encode(reply{Err: "bad request: " + err.Error()})
				continue
			}
			switch rq.Op {
			case "end":
				out.Encode(reply{OK: true})
				return nil
			case "send":
				if err := Allowed(rq.Cmd); err != nil {
					out.Encode(reply{Err: err.Error()})
					continue
				}
				t := time.Duration(rq.Ms) * time.Millisecond
				if t <= 0 || t > time.Minute {
					t = 6 * time.Second
				}
				text, err := ad.Send(strings.ToUpper(strings.TrimSpace(rq.Cmd)), t)
				if err != nil {
					out.Encode(reply{Text: text, Err: err.Error()})
					if isGone(err) {
						return err
					}
					continue
				}
				out.Encode(reply{OK: true, Text: text})
			case "listen":
				d := time.Duration(rq.Ms) * time.Millisecond
				if d <= 0 || d > maxListen {
					out.Encode(reply{Err: "listen needs 1 ms to 10 minutes"})
					continue
				}
				text, err := ad.Listen(d)
				if err != nil {
					out.Encode(reply{Text: text, Err: err.Error()})
					if isGone(err) {
						return err
					}
					continue
				}
				out.Encode(reply{OK: true, Text: text})
			default:
				out.Encode(reply{Err: "unknown op " + rq.Op + " inside a turn"})
			}
		}
	})
	if err != nil && logf != nil {
		logf("control socket: " + reason + " ended: " + err.Error())
	}
}

// isGone reports a lost adapter link (the recorder then finds out on its next request anyway).
func isGone(err error) bool {
	s := err.Error()
	return strings.Contains(s, "Not connected") || strings.Contains(s, "link lost") || strings.Contains(s, "closed")
}

// Client is one connection to the recorder.
type Client struct {
	c   net.Conn
	in  *bufio.Scanner
	out *json.Encoder
}

// Dial connects to the recorder's socket for dbdir. The error satisfies errors.Is(err, ErrNoRecorder)
// when nothing is listening.
func Dial(dbdir string) (*Client, error) {
	p := SocketPath(dbdir)
	if _, err := os.Stat(p); err != nil {
		return nil, ErrNoRecorder
	}
	c, err := net.DialTimeout("unix", p, 2*time.Second)
	if err != nil {
		return nil, ErrNoRecorder
	}
	in := bufio.NewScanner(c)
	in.Buffer(make([]byte, 1<<20), 1<<20)
	return &Client{c: c, in: in, out: json.NewEncoder(c)}, nil
}

// ErrNoRecorder means there is no recorder socket, or nothing answers on it.
var ErrNoRecorder = errors.New("no recorder is listening")

func (cl *Client) call(rq request, wait time.Duration) (reply, error) {
	if err := cl.out.Encode(rq); err != nil {
		return reply{}, err
	}
	cl.c.SetReadDeadline(time.Now().Add(wait))
	if !cl.in.Scan() {
		if err := cl.in.Err(); err != nil {
			return reply{}, err
		}
		return reply{}, errors.New("the recorder closed the connection")
	}
	var rp reply
	if err := json.Unmarshal(cl.in.Bytes(), &rp); err != nil {
		return reply{}, err
	}
	if !rp.OK {
		return rp, errors.New(rp.Err)
	}
	return rp, nil
}

// Begin waits for the recorder to pause and hand over the adapter (up to wait).
func (cl *Client) Begin(reason string, wait time.Duration) error {
	_, err := cl.call(request{Op: "turn", Reason: reason}, wait)
	return err
}

// Send forwards one command and returns the reply text.
func (cl *Client) Send(cmd string, timeout time.Duration) (string, error) {
	rp, err := cl.call(request{Op: "send", Cmd: cmd, Ms: int(timeout / time.Millisecond)}, timeout+10*time.Second)
	if err != nil && rp.Text == "" {
		return "", err
	}
	return rp.Text, err
}

// Listen captures bus traffic for d.
func (cl *Client) Listen(d time.Duration) (string, error) {
	rp, err := cl.call(request{Op: "listen", Ms: int(d / time.Millisecond)}, d+15*time.Second)
	return rp.Text, err
}

// Close hangs up without starting a turn (used to test whether a recorder answers).
func (cl *Client) Close() { cl.c.Close() }

// End gives the adapter back and closes the connection.
func (cl *Client) End() {
	cl.call(request{Op: "end"}, 5*time.Second)
	cl.c.Close()
}

// OdoFast asks the recorder to read the odometer every `every` for `ttl`.
func (cl *Client) OdoFast(every, ttl time.Duration) error {
	_, err := cl.call(request{Op: "odo-fast", Ms: int(every / time.Millisecond), TTLs: int(ttl / time.Second)}, 5*time.Second)
	cl.c.Close()
	return err
}

// OdoNormal ends an odometer boost.
func (cl *Client) OdoNormal() error {
	_, err := cl.Simple("odo-normal", "")
	return err
}

// Simple runs one of the turn-less operations: wake, mark or status.
func (cl *Client) Simple(op, label string) (string, error) {
	rp, err := cl.call(request{Op: op, Label: label}, 5*time.Second)
	cl.c.Close()
	return rp.Text, err
}
