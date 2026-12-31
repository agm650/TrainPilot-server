package dccex

import (
	"bufio"
	"bytes"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/station"
)

type fragmentReader struct {
	r    *bytes.Reader
	size int
}

func (r fragmentReader) Read(p []byte) (int, error) {
	if len(p) > r.size {
		p = p[:r.size]
	}
	return r.r.Read(p)
}

func FuzzSplitFrames(f *testing.F) {
	for _, s := range []string{"", "junk", "<Q 1><q 2>", "<H 1 DCC 2 0 1>\n<jT 1 C>", "<iDCC-EX V-5.6.6><p1 MAIN>", "noise<Q 1", "<<>>"} {
		f.Add([]byte(s), uint8(1))
	}
	f.Fuzz(func(t *testing.T, data []byte, chunk uint8) {
		if len(data) > 65536 {
			t.Skip()
		}
		for _, eof := range []bool{false, true} {
			n, token, err := splitFrames(data, eof)
			if err != nil || n < 0 || n > len(data) || (token != nil && n == 0) {
				t.Fatalf("advance=%d token=%q err=%v", n, token, err)
			}
		}
		scan := func(r io.Reader) ([]string, bool) {
			s := bufio.NewScanner(r)
			s.Split(splitFrames)
			var tokens []string
			for s.Scan() {
				tokens = append(tokens, s.Text())
				if len(tokens) > len(data)+1 {
					t.Fatal("scanner did not terminate")
				}
			}
			return tokens, s.Err() != nil
		}
		whole, e1 := scan(bytes.NewReader(data))
		fragmented, e2 := scan(fragmentReader{bytes.NewReader(data), int(chunk) + 1})
		if e1 != e2 || !reflect.DeepEqual(whole, fragmented) {
			t.Fatal("fragmentation changed frame boundaries")
		}
	})
}

func FuzzTurnoutFrames(f *testing.F) {
	for _, s := range []string{"", "<H 1 0>", "<H 32767 1>", "<H 1 DCC 1 0 1>", "<H 0 511 3 0>", "<H 1 SERVO 10 0 1>", "<H -1 1>", "<H 1 8>", "<Q 1>", "<q 2>", "<S 3 1>", "<bad frame>"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, frame string) {
		if len(frame) > 65536 {
			t.Skip()
		}
		object, ok := parseTurnoutDefinition(frame)
		if ok && (object.ID < 0 || object.ID > model.MaxDCCEXTurnoutObjectID) {
			t.Fatal(object)
		}
		id, pos, ok := parseTurnoutChange(frame)
		if ok && (id < 0 || id > model.MaxDCCEXTurnoutObjectID || (pos != station.AccessoryPosition1 && pos != station.AccessoryPosition2)) {
			t.Fatal(id, pos)
		}
		// No connection is opened: stale frames cannot establish current state.
		d := NewTCP("unused", station.DefaultOfflineAfter)
		defer d.Close()
		d.handleTurnoutFrame(frame, 1)
		d.handleControlFrame(frame, 1)
		// Match the scanner's envelope check before the feedback parser.
		if strings.HasPrefix(frame, "<") && strings.HasSuffix(frame, ">") {
			d.handleFrame(frame)
		}
		if len(d.feedback) > 1 {
			t.Fatal("single frame fabricated multiple observations")
		}
		select {
		case e := <-d.feedback:
			if e.Generation != 1 || e.PowerGeneration != 0 || e.Source != "dccex" || e.Kind != "sensor" {
				t.Fatal(e)
			}
		default:
		}
		if d.firmware != "" || d.trackPower != "" || len(d.accessoryEvents) != 0 {
			t.Fatal("frame on absent connection fabricated state")
		}
	})
}
