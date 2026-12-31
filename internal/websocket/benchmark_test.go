package websocket

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// Exercise the public adapter over an actual connection, including JSON and
// framing. The same benchmark is used before and after the transport change.
func BenchmarkJSONTransport(b *testing.B) {
	for _, size := range []int{128, 4096, 65536} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			finished := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(finished)
				c, err := Accept(w, r)
				if err != nil {
					return
				}
				defer c.Close()
				v := struct {
					Data string `json:"data"`
				}{strings.Repeat("x", size)}
				for i := 0; i < b.N; i++ {
					if err := c.WriteJSON(v); err != nil {
						return
					}
				}
			}))
			defer server.Close()
			u, _ := url.Parse(server.URL)
			conn, err := net.Dial("tcp", u.Host)
			if err != nil {
				b.Fatal(err)
			}
			defer conn.Close()
			fmt.Fprintf(conn, "GET / HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n", u.Host)
			reader := bufio.NewReader(conn)
			response, err := http.ReadResponse(reader, nil)
			if err != nil || response.StatusCode != 101 {
				b.Fatal(response, err)
			}
			b.ReportAllocs()
			b.SetBytes(int64(size))
			b.ResetTimer()
			// These lengths are fixed for the benchmark payloads and shared across
			// transports: 2, 4 and 10-byte server frame headers.
			header := 2
			if size+11 >= 126 {
				header = 4
			}
			if size+11 > 65535 {
				header = 10
			}
			for i := 0; i < b.N; i++ {
				if _, err := io.CopyN(io.Discard, reader, int64(size+11+header)); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
			conn.Close()
			<-finished
		})
	}
}
