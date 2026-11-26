package diagnostic

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agm650/TrainPilot-server/internal/client"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
)

func benchOptions(driver string) Options {
	return Options{Driver: driver, Address: 10, Aspect: 1, Timeout: 3 * time.Second}
}

func readRecord(t *testing.T, out *bytes.Buffer) Record {
	t.Helper()
	var r Record
	d := json.NewDecoder(out)
	if err := d.Decode(&r); err != nil {
		t.Fatal(err)
	}
	if err := d.Decode(new(Record)); !errors.Is(err, io.EOF) {
		t.Fatalf("expected exactly one structured record: %v", err)
	}
	if r.PhysicalState != "unknown" || r.Event != "diagnostic.extended_accessory" || r.At.IsZero() {
		t.Fatalf("unexpected physical assertion/event: %+v", r)
	}
	return r
}

func TestPreviewPrototypeAndDriverSpecificRepresentations(t *testing.T) {
	for aspect, checksum := range []string{"0x59", "0x58", "0x5b", "0x5a"} {
		o := benchOptions("z21")
		o.Aspect = aspect
		r, err := Preview(o)
		want := fmt.Sprintf("0a 00 40 00 54 00 0d %02x 00 %s", aspect, checksum[2:])
		if err != nil || r.PacketHex != want || r.ConvertedAddress == nil || *r.ConvertedAddress != 13 || r.XOR == nil || *r.XOR != checksum {
			t.Fatalf("record=%+v err=%v want=%s", r, err, want)
		}
		bits := strings.Fields(r.PacketBinary)
		if len(bits) != 10 || bits[0] != "00001010" || bits[6] != "00001101" || bits[7] != fmt.Sprintf("%08b", aspect) {
			t.Fatalf("binary=%q", r.PacketBinary)
		}
	}
	for _, driver := range []string{"dccex", "simulator"} {
		r, err := Preview(benchOptions(driver))
		if err != nil || r.PacketHex != "" || r.PacketBinary != "" || r.XOR != nil {
			t.Fatal(r, err)
		}
		if driver == "dccex" && (r.CommandText != "<A 10 1>\n" || r.ConvertedAddress == nil || *r.ConvertedAddress != 10) {
			t.Fatal(r)
		}
		if driver == "simulator" && (r.Transport != "in-memory" || r.ConvertedAddress != nil || r.CommandText != "") {
			t.Fatal(r)
		}
	}
}

func TestPreviewRejectsInvalidValuesWithoutTruncation(t *testing.T) {
	for _, tc := range []struct {
		driver  string
		address int
		aspect  int
		want    error
	}{
		{"z21", 0, 1, station.ErrInvalidExtendedAccessoryAddress},
		{"simulator", 2041, 1, station.ErrInvalidExtendedAccessoryAddress},
		{"z21", 10, -1, station.ErrInvalidExtendedAccessoryAspect},
		{"z21", 10, 256, station.ErrInvalidExtendedAccessoryAspect},
		{"dccex", 10, 32, station.ErrInvalidExtendedAccessoryAspect},
	} {
		_, err := Preview(Options{Driver: tc.driver, Address: tc.address, Aspect: tc.aspect})
		if !errors.Is(err, tc.want) {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
	for _, driver := range []string{"z21", "simulator", "dccex"} {
		aspect := 255
		if driver == "dccex" {
			aspect = 31
		}
		if _, err := Preview(Options{Driver: driver, Address: 2040, Aspect: aspect}); err != nil {
			t.Fatal(driver, err)
		}
	}
	if _, err := Preview(benchOptions("typo")); err == nil {
		t.Fatal("unknown driver accepted")
	}
}

func TestStandaloneDryRunNeedsNoStationAndNeverResolvesTarget(t *testing.T) {
	for _, driver := range []string{"z21", "dccex", "simulator"} {
		o := benchOptions(driver)
		o.DryRun, o.StationAddress = true, "must-not-resolve.invalid:not-a-port"
		var out bytes.Buffer
		if err := RunStandalone(context.Background(), o, &out); err != nil {
			t.Fatal(err)
		}
		r := readRecord(t, &out)
		if r.Result != "dry_run" || r.Mode != "standalone" || r.DispatchAttempted {
			t.Fatal(r)
		}
	}
}

func TestStandaloneRejectsMissingTargetTimeoutAndCancellation(t *testing.T) {
	for _, target := range []string{"", ":21105", "127.0.0.1", "127.0.0.1:0", "127.0.0.1:65536"} {
		o := benchOptions("z21")
		o.StationAddress = target
		var out bytes.Buffer
		if err := RunStandalone(context.Background(), o, &out); err == nil || !strings.Contains(err.Error(), "--station-address") {
			t.Fatal(target, err)
		}
		if readRecord(t, &out).Result != "failed" {
			t.Fatal("failure logged as success")
		}
	}
	o := benchOptions("simulator")
	o.Timeout = 0
	if err := RunStandalone(context.Background(), o, io.Discard); err == nil {
		t.Fatal("zero timeout accepted")
	}
	o.Timeout = time.Second
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := RunStandalone(ctx, o, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestStandaloneSimulatorDispatch(t *testing.T) {
	var out bytes.Buffer
	if err := RunStandalone(context.Background(), benchOptions("simulator"), &out); err != nil {
		t.Fatal(err)
	}
	if r := readRecord(t, &out); r.Result != "dispatched" || r.Transport != "in-memory" {
		t.Fatal(r)
	}
}

// The fake uses fixed LAN replies, not the driver's encoder. No physical
// station is contacted; all packets go to a loopback ephemeral UDP socket.
func fakeZ21(t *testing.T, power uint16, firmware byte, replyStatus bool) (string, <-chan []byte) {
	t.Helper()
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	packets := make(chan []byte, 128)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer close(packets)
		buf := make([]byte, 1024)
		for {
			n, peer, err := c.ReadFrom(buf)
			if err != nil {
				return
			}
			p := append([]byte(nil), buf[:n]...)
			packets <- p
			if len(p) >= 7 && p[2] == 0x40 && p[4] == 0xf1 {
				_, _ = c.WriteTo([]byte{9, 0, 0x40, 0, 0xf3, 0x0a, 1, firmware, 0xf3 ^ 0x0a ^ 1 ^ firmware}, peer)
			}
			if len(p) == 4 && p[2] == 0x85 && replyStatus {
				reply := make([]byte, 20)
				reply[0], reply[2], reply[16], reply[17] = 20, 0x84, byte(power), byte(power>>8)
				_, _ = c.WriteTo(reply, peer)
			}
		}
	}()
	t.Cleanup(func() { _ = c.Close(); <-done })
	return c.LocalAddr().String(), packets
}

func TestStandaloneZ21FourAspectsSendExactlyPreviewAndQuery(t *testing.T) {
	for aspect := 0; aspect < 4; aspect++ {
		t.Run(fmt.Sprint(aspect), func(t *testing.T) {
			o := benchOptions("z21")
			var packets <-chan []byte
			o.StationAddress, packets = fakeZ21(t, 0, 0x43, true)
			o.Aspect = aspect
			var out bytes.Buffer
			if err := RunStandalone(context.Background(), o, &out); err != nil {
				t.Fatal(err)
			}
			r := readRecord(t, &out)
			if r.Result != "dispatched" {
				t.Fatal(r)
			}
			sets, queries := 0, 0
			deadline := time.NewTimer(time.Second)
			defer deadline.Stop()
			for queries == 0 {
				select {
				case p := <-packets:
					if len(p) > 4 && p[4] == 0x54 {
						sets++
						if fmt.Sprintf("% x", p) != r.PacketHex {
							t.Fatalf("wire=% x preview=%s", p, r.PacketHex)
						}
					}
					if bytes.Equal(p, []byte{9, 0, 0x40, 0, 0x44, 0, 13, 0, 0x49}) {
						queries++
					}
				case <-deadline.C:
					t.Fatal("SET/GET not received")
				}
			}
			if sets != 1 {
				t.Fatalf("SET count=%d", sets)
			}
		})
	}
}

func TestStandaloneZ21UnavailableNeverSendsAnAspectOrPowerOn(t *testing.T) {
	for _, tc := range []struct {
		name     string
		power    uint16
		firmware byte
		status   bool
	}{
		{"off", 2, 0x43, true},
		{"emergency", 1, 0x43, true},
		{"short", 4, 0x43, true},
		{"programming", 0x20, 0x43, true},
		{"power lost", 0x0200, 0x43, true},
		{"external short", 0x0400, 0x43, true},
		{"internal short", 0x0800, 0x43, true},
		{"unsupported firmware", 0, 0x39, true},
		{"unknown power", 0, 0x43, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := benchOptions("z21")
			var packets <-chan []byte
			o.StationAddress, packets = fakeZ21(t, tc.power, tc.firmware, tc.status)
			o.Timeout = 250 * time.Millisecond
			var out bytes.Buffer
			if err := RunStandalone(context.Background(), o, &out); err == nil {
				t.Fatal("unsafe/unsupported send accepted")
			}
			if r := readRecord(t, &out); r.Result != "failed" || r.Error == "" {
				t.Fatal(r)
			}
			for {
				select {
				case p := <-packets:
					if len(p) > 4 && (p[4] == 0x54 || p[4] == 0x21 && p[5] == 0x81) {
						t.Fatalf("unexpected active command: % x", p)
					}
				default:
					return
				}
			}
		})
	}
}

func TestStandaloneDCCEXUsesObservedFirmwareAndTextCommand(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	commands := make(chan string, 8)
	done := make(chan struct{})
	go func() {
		defer close(done)
		c, err := listener.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		s := bufio.NewScanner(c)
		for s.Scan() {
			text := s.Text()
			commands <- text
			if text == "<s>" {
				_, _ = io.WriteString(c, "<iDCC-EX V-5.6.6 / MEGA / STANDARD><p1>\n")
			}
		}
	}()
	o := benchOptions("dccex")
	o.StationAddress = listener.Addr().String()
	var out bytes.Buffer
	if err := RunStandalone(context.Background(), o, &out); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("diagnostic did not close connection")
	}
	r := readRecord(t, &out)
	if r.Result != "dispatched" || r.XOR != nil {
		t.Fatal(r)
	}
	if a, b := <-commands, <-commands; a != "<s>" || b+"\n" != r.CommandText || len(commands) != 0 {
		t.Fatal(a, b, r.CommandText)
	}
}

func TestServerResolutionDryRunAndFailures(t *testing.T) {
	for _, tc := range []struct {
		name, driver string
		dry          bool
		address      int
		aspect       int
		count        int
		status       int
		wantError    string
		wantWrites   int
	}{
		{"z21 send", "z21", false, 10, 1, 1, 204, "", 1},
		{"dccex send", "dccex", false, 10, 1, 1, 204, "", 1},
		{"simulator send", "simulator", false, 10, 1, 1, 204, "", 1},
		{"dry run", "z21", true, 10, 1, 1, 204, "", 0},
		{"missing signal", "z21", false, 10, 1, 0, 204, "exactly one configured signal", 0},
		{"ambiguous signal", "z21", false, 10, 1, 2, 204, "exactly one configured signal", 0},
		{"unmapped dark", "z21", false, 10, 3, 1, 204, "exactly one configured aspect", 0},
		{"wrong address", "z21", false, 9, 1, 1, 204, "exactly one configured signal", 0},
		{"permission denied", "z21", false, 10, 1, 1, 403, "permission_denied", 1},
		{"unsafe", "z21", false, 10, 1, 1, 409, "signal_unsafe", 1},
		{"unavailable", "z21", false, 10, 1, 1, 503, "signal_unavailable", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Header.Get("Authorization") != "Bearer test-token" {
					t.Error("request missing authentication")
				}
				switch req.Method + " " + req.URL.Path {
				case "GET /api/v1/system/info":
					_ = json.NewEncoder(w).Encode(map[string]any{"station": map[string]any{"driver": tc.driver}})
				case "GET /api/v1/signals":
					signals := make([]model.Signal, tc.count)
					for i := range signals {
						signals[i].Definition = model.SignalDefinition{ID: "s1", Endpoint: model.SignalEndpoint{Kind: model.SignalEndpointDCCExtended, LinearAddress: 10, AspectCodes: map[model.SignalAspectID]int{"stop": 0, "clear": 1}}}
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"items": signals})
				case "PUT /api/v1/signals/s1/aspect":
					writes.Add(1)
					var body map[string]any
					_ = json.NewDecoder(req.Body).Decode(&body)
					if len(body) != 1 || body["aspect"] != "clear" {
						t.Errorf("unexpected command: %v", body)
					}
					w.WriteHeader(tc.status)
					if tc.status != 204 {
						code := map[int]string{403: "permission_denied", 409: "signal_unsafe", 503: "signal_unavailable"}[tc.status]
						_ = json.NewEncoder(w).Encode(map[string]any{"status": tc.status, "code": code})
					}
				default:
					t.Errorf("unexpected API request: %s %s", req.Method, req.URL)
					http.NotFound(w, req)
				}
			}))
			defer server.Close()
			c := client.New(server.URL)
			c.AccessToken = "test-token"
			o := benchOptions(tc.driver)
			o.Address, o.Aspect, o.DryRun = tc.address, tc.aspect, tc.dry
			var out bytes.Buffer
			err := RunServer(context.Background(), c, o, &out)
			if tc.wantError == "" && err != nil || tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError)) {
				t.Fatal(err)
			}
			r := readRecord(t, &out)
			if writes.Load() != int32(tc.wantWrites) || r.Mode != "server" {
				t.Fatal(writes.Load(), r)
			}
			if err != nil && r.Result != "failed" || err == nil && tc.dry && r.Result != "dry_run" || err == nil && !tc.dry && r.Result != "dispatched" {
				t.Fatal(r)
			}
		})
	}
}

func TestServerRejectsDriverMismatchBeforeSignalLookup(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/system/info" || r.Method != "GET" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		}
		_, _ = io.WriteString(w, `{"station":{"driver":"simulator"}}`)
	}))
	defer s.Close()
	if err := RunServer(context.Background(), client.New(s.URL), benchOptions("z21"), io.Discard); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatal(err)
	}
}
