package websocket

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

// An EOF-terminated in-memory transport avoids sockets, blocked peers and real
// network activity. Writes are discarded; allocations remain message-bounded.
type memoryConnection struct {
	input  *bytes.Reader
	closed atomic.Bool
}

func (c *memoryConnection) Read(p []byte) (int, error) {
	if c.closed.Load() {
		return 0, net.ErrClosed
	}
	return c.input.Read(p)
}
func (c *memoryConnection) Write(p []byte) (int, error) {
	if c.closed.Load() {
		return 0, net.ErrClosed
	}
	return len(p), nil
}
func (c *memoryConnection) Close() error                   { c.closed.Store(true); return nil }
func (*memoryConnection) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (*memoryConnection) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (*memoryConnection) SetDeadline(time.Time) error      { return nil }
func (*memoryConnection) SetReadDeadline(time.Time) error  { return nil }
func (*memoryConnection) SetWriteDeadline(time.Time) error { return nil }

type memoryUpgrade struct {
	*httptest.ResponseRecorder
	conn *memoryConnection
}

func (w memoryUpgrade) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return w.conn, bufio.NewReadWriter(bufio.NewReader(w.conn), bufio.NewWriter(w.conn)), nil
}

func FuzzReadFrames(f *testing.F) {
	for _, data := range [][]byte{nil, {0x81, 0xff}, clientFrame(0x81, []byte(`{}`)), clientFrame(0x81, []byte{'"', 0xff, '"'}), clientFrame(0xc1, []byte(`{}`)), clientFrame(0x89, []byte("ping")), append(clientFrame(0x01, []byte(`{"ok":`)), clientFrame(0x80, []byte(`true}`))...)} {
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<20 {
			t.Skip()
		}
		req := httptest.NewRequest("GET", "http://localhost/", nil)
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Sec-WebSocket-Version", "13")
		req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		transport := &memoryConnection{input: bytes.NewReader(data)}
		c, err := Accept(memoryUpgrade{httptest.NewRecorder(), transport}, req)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		var message json.RawMessage
		err = c.ReadJSON(&message)
		if err == nil && (!json.Valid(message) || !utf8.Valid(message) || len(message) > MaxMessageSize) {
			t.Fatal("accepted invalid or oversized JSON")
		}
		if err == nil && len(data) >= 2 && (data[0]&0x70 != 0 || data[1]&128 == 0) {
			t.Fatal("accepted reserved bits or unmasked client frame")
		}
	})
}
