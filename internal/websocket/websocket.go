// Package websocket adapts the maintained wire protocol to TrainPilot's JSON
// transport. Event ordering, authentication and snapshots belong to the API.
package websocket

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	wire "github.com/coder/websocket"
)

const MaxMessageSize = 1 << 20
const closeBudget = 250 * time.Millisecond
const writeBudget = 5 * time.Second

type Conn struct {
	conn      *wire.Conn
	transport net.Conn
	closeOnce sync.Once
	writeMu   sync.Mutex
	deadline  atomic.Int64
}

// Capture the physical connection so shutdown can interrupt even the library's
// longer close handshake. All frame handling remains in coder/websocket.
type captureHijacker struct {
	http.ResponseWriter
	transport net.Conn
}

func (w *captureHijacker) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("HTTP server does not support hijacking")
	}
	c, rw, err := h.Hijack()
	if err == nil {
		w.transport = c
	}
	return c, rw, err
}

func Accept(w http.ResponseWriter, r *http.Request) (*Conn, error) {
	if _, ok := w.(http.Hijacker); !ok {
		err := errors.New("HTTP server does not support hijacking")
		http.Error(w, err.Error(), http.StatusNotImplemented)
		return nil, err
	}
	captured := &captureHijacker{ResponseWriter: w}
	c, err := wire.Accept(captured, r, &wire.AcceptOptions{CompressionMode: wire.CompressionDisabled})
	if err != nil {
		return nil, err
	}
	c.SetReadLimit(MaxMessageSize)
	return &Conn{conn: c, transport: captured.transport}, nil
}

func (c *Conn) Close() error {
	return c.closeWithStatus(wire.StatusNormalClosure)
}
func (c *Conn) closeWithStatus(status wire.StatusCode) error {
	c.closeOnce.Do(func() {
		// CloseNow alone does not interrupt an already running close handshake.
		// The physical close releases its reader/writer before the API joins them.
		timer := time.AfterFunc(closeBudget, func() { _ = c.transport.Close() })
		_ = c.conn.Close(status, "")
		timer.Stop()
	})
	return nil
}
func (c *Conn) SetWriteDeadline(deadline time.Time) error {
	if deadline.IsZero() {
		c.deadline.Store(0)
	} else {
		c.deadline.Store(deadline.UnixNano())
	}
	return c.transport.SetWriteDeadline(deadline)
}
func (c *Conn) WriteJSON(v any) error { _, err := c.WriteJSONWithSize(v); return err }
func (c *Conn) WriteJSONWithSize(v any) (int, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return 0, err
	}
	if len(data) > MaxMessageSize {
		return len(data), errors.New("websocket payload too large")
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	// The API already sets a physical deadline. Standalone callers also get a
	// bound, without allocating an additional context/timer for every event.
	if c.deadline.Load() == 0 {
		if err := c.transport.SetWriteDeadline(time.Now().Add(writeBudget)); err != nil {
			return len(data), err
		}
		defer func() {
			if c.deadline.Load() == 0 {
				_ = c.transport.SetWriteDeadline(time.Time{})
			}
		}()
	}
	return len(data), c.conn.Write(context.Background(), wire.MessageText, data)
}
func (c *Conn) ReadJSON(v any) error {
	kind, data, err := c.conn.Read(context.Background())
	if wire.CloseStatus(err) != -1 {
		return io.EOF
	}
	if err != nil {
		return err
	}
	if kind != wire.MessageText {
		_ = c.closeWithStatus(wire.StatusUnsupportedData)
		return fmt.Errorf("unsupported websocket message type %d", kind)
	}
	if !utf8.Valid(data) {
		_ = c.closeWithStatus(wire.StatusInvalidFramePayloadData)
		return errors.New("invalid UTF-8 websocket text")
	}
	return json.Unmarshal(data, v)
}
