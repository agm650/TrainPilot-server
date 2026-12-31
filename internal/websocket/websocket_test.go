package websocket

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func openTestConnection(t *testing.T, run func(*Conn)) (net.Conn, *bufio.Reader) {
	t.Helper()
	done := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		c, err := Accept(w, r)
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		run(c)
	}))
	u, _ := url.Parse(s.URL)
	c, err := net.Dial("tcp", u.Host)
	if err != nil {
		s.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c.Close()
		s.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("handler did not finish")
		}
	})
	fmt.Fprintf(c, "GET / HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n", u.Host)
	r := bufio.NewReader(c)
	response, err := http.ReadResponse(r, nil)
	if err != nil || response.StatusCode != 101 {
		t.Fatal(response, err)
	}
	return c, r
}

func clientFrame(first byte, payload []byte) []byte {
	frame := []byte{first, 0x80}
	if len(payload) < 126 {
		frame[1] |= byte(len(payload))
	} else if len(payload) <= 65535 {
		frame[1] |= 126
		frame = binary.BigEndian.AppendUint16(frame, uint16(len(payload)))
	} else {
		frame[1] |= 127
		frame = binary.BigEndian.AppendUint64(frame, uint64(len(payload)))
	}
	mask := []byte{1, 2, 3, 4}
	frame = append(frame, mask...)
	for i, b := range payload {
		frame = append(frame, b^mask[i%4])
	}
	return frame
}
func serverFrame(r *bufio.Reader) (byte, []byte, error) {
	a, err := r.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	b, err := r.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	if b&128 != 0 {
		return 0, nil, fmt.Errorf("server masked frame")
	}
	n := uint64(b & 127)
	if n == 126 {
		var p [2]byte
		if _, err = io.ReadFull(r, p[:]); err != nil {
			return 0, nil, err
		}
		n = uint64(binary.BigEndian.Uint16(p[:]))
	} else if n == 127 {
		var p [8]byte
		if _, err = io.ReadFull(r, p[:]); err != nil {
			return 0, nil, err
		}
		n = binary.BigEndian.Uint64(p[:])
	}
	if n > MaxMessageSize {
		return 0, nil, fmt.Errorf("oversized test read")
	}
	p := make([]byte, n)
	_, err = io.ReadFull(r, p)
	return a & 15, p, err
}

func TestHandshakeValidationAndOrigin(t *testing.T) {
	// Do not advertise a successful upgrade before discovering an unsupported
	// response writer; middleware may wrap the actual server implementation.
	rr := httptest.NewRecorder()
	if _, err := Accept(rr, httptest.NewRequest("GET", "http://localhost/", nil)); err == nil || rr.Code != http.StatusNotImplemented {
		t.Fatal(rr.Code, err)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := Accept(w, r)
		if err == nil {
			c.Close()
		}
	}))
	defer s.Close()
	for _, tc := range []struct {
		name, key, version, origin string
		want                       int
	}{
		{"native", "dGhlIHNhbXBsZSBub25jZQ==", "13", "", 101},
		{"same-origin", "dGhlIHNhbXBsZSBub25jZQ==", "13", s.URL, 101},
		{"cross-origin", "dGhlIHNhbXBsZSBub25jZQ==", "13", "https://other.invalid", 403},
		{"bad-key", "bad", "13", "", 400},
		{"bad-version", "dGhlIHNhbXBsZSBub25jZQ==", "12", "", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, _ := http.NewRequest("GET", s.URL, nil)
			req.Header.Set("Upgrade", "websocket")
			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Sec-WebSocket-Key", tc.key)
			req.Header.Set("Sec-WebSocket-Version", tc.version)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != tc.want {
				t.Fatal(res.StatusCode, tc.want)
			}
		})
	}
}

func TestFragmentedJSONInterleavesPing(t *testing.T) {
	got := make(chan error, 1)
	c, r := openTestConnection(t, func(c *Conn) {
		var v struct {
			OK bool `json:"ok"`
		}
		err := c.ReadJSON(&v)
		if err == nil && !v.OK {
			err = fmt.Errorf("lost fragmented JSON")
		}
		got <- err
	})
	c.Write(clientFrame(0x01, []byte(`{"ok":`)))
	c.Write(clientFrame(0x89, []byte("ping")))
	c.Write(clientFrame(0x80, []byte(`true}`)))
	c.SetReadDeadline(time.Now().Add(time.Second))
	op, p, err := serverFrame(r)
	if err != nil || op != 10 || string(p) != "ping" {
		t.Fatal(op, string(p), err)
	}
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("reader blocked")
	}
}

func TestRejectMalformedAndOversizedFrames(t *testing.T) {
	for _, tc := range []struct {
		name  string
		frame []byte
	}{
		{"unmasked", []byte{0x81, 2, '{', '}'}},
		{"reserved-bit", clientFrame(0xc1, []byte(`{}`))},
		{"fragmented-control", clientFrame(0x09, []byte("p"))},
		{"large-control", clientFrame(0x89, bytes.Repeat([]byte("p"), 126))},
		{"reserved-opcode", clientFrame(0x8b, nil)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := make(chan error, 1)
			c, r := openTestConnection(t, func(c *Conn) { var v any; got <- c.ReadJSON(&v) })
			c.SetDeadline(time.Now().Add(2 * time.Second))
			c.Write(tc.frame)
			op, p, err := serverFrame(r)
			if err != nil || op != 8 {
				t.Fatal("expected protocol close", op, err)
			}
			c.Write(clientFrame(0x88, p))
			c.Close()
			select {
			case err := <-got:
				if err == nil {
					t.Fatal("malformed frame admitted")
				}
			case <-time.After(time.Second):
				t.Fatal("protocol close blocked")
			}
		})
	}
}

func TestJSONSizeBoundaries(t *testing.T) {
	for _, n := range []int{MaxMessageSize - 1, MaxMessageSize, MaxMessageSize + 1} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			got := make(chan error, 1)
			c, r := openTestConnection(t, func(c *Conn) { var v json.RawMessage; got <- c.ReadJSON(&v) })
			payload := []byte(`"` + strings.Repeat("x", n-2) + `"`)
			c.SetDeadline(time.Now().Add(3 * time.Second))
			c.Write(clientFrame(0x81, payload))
			if n > MaxMessageSize {
				op, p, err := serverFrame(r)
				if err != nil || op != 8 {
					t.Fatal(op, err)
				}
				c.Write(clientFrame(0x88, p))
				c.Close()
			}
			select {
			case err := <-got:
				if (err != nil) != (n > MaxMessageSize) {
					t.Fatal(n, err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("size check blocked")
			}
		})
	}
}

func TestCloseInterruptsConcurrentBlockedWriterAndReader(t *testing.T) {
	done := make(chan time.Duration, 1)
	c, _ := openTestConnection(t, func(c *Conn) {
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				if c.WriteJSON(strings.Repeat("x", MaxMessageSize-2)) != nil {
					return
				}
			}
		}()
		go func() { defer wg.Done(); var v any; _ = c.ReadJSON(&v) }()
		time.Sleep(20 * time.Millisecond)
		start := time.Now()
		c.Close()
		wg.Wait()
		c.Close()
		done <- time.Since(start)
	})
	defer c.Close()
	select {
	case d := <-done:
		if d > time.Second {
			t.Fatal("shutdown exceeded budget", d)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked close")
	}
}

func TestWriteRejectsOversizeBeforeSending(t *testing.T) {
	got := make(chan error, 1)
	_, r := openTestConnection(t, func(c *Conn) {
		if _, err := c.WriteJSONWithSize(strings.Repeat("x", MaxMessageSize)); err == nil {
			got <- fmt.Errorf("oversized write accepted")
			return
		}
		got <- c.WriteJSON(map[string]bool{"ok": true})
	})
	op, p, err := serverFrame(r)
	if err != nil || op != 1 || string(p) != `{"ok":true}` {
		t.Fatal(op, string(p), err)
	}
	if err := <-got; err != nil {
		t.Fatal(err)
	}
}

func TestRejectInvalidTextAndBinaryWithProtocolStatus(t *testing.T) {
	for _, tc := range []struct {
		name   string
		frame  []byte
		status uint16
	}{
		{"invalid-utf8", clientFrame(0x81, []byte{'"', 0xff, '"'}), 1007},
		{"binary-json", clientFrame(0x82, []byte(`{}`)), 1003},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := make(chan error, 1)
			c, r := openTestConnection(t, func(c *Conn) { var value any; got <- c.ReadJSON(&value) })
			c.SetDeadline(time.Now().Add(2 * time.Second))
			if _, err := c.Write(tc.frame); err != nil {
				t.Fatal(err)
			}
			op, payload, err := serverFrame(r)
			if err != nil || op != 8 || len(payload) < 2 {
				t.Fatal("expected protocol close", op, payload, err)
			}
			if status := binary.BigEndian.Uint16(payload[:2]); status != tc.status {
				t.Errorf("close status %d, want %d", status, tc.status)
			}
			c.Write(clientFrame(0x88, payload))
			if err := <-got; err == nil {
				t.Fatal("invalid message admitted")
			}
		})
	}
}
