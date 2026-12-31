package z21

import (
	"testing"

	"github.com/agm650/TrainPilot-server/internal/station"
)

func FuzzLANRecords(f *testing.F) {
	for _, seed := range [][]byte{nil, {0, 0, 0, 0}, {255, 255, 0, 0}, broadcastFlagsPacket(), xbus(0x62, 0x22, 2), append(xbus(0x62, 0x22, 0), xbus(0x43, 0, 3, 2)...)} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 65535 {
			t.Skip()
		}
		for len(data) > 0 {
			r, rest, ok := decodeLANRecord(data)
			if !ok {
				return
			}
			if len(rest) >= len(data) || len(data)-len(rest) != len(r.payload)+4 {
				t.Fatal("decoder made no progress")
			}
			if r.header == lanXHeader && r.valid != (len(r.payload) > 0 && xor(r.payload) == 0) {
				t.Fatal("invalid checksum admitted")
			}
			if r.valid {
				if r.header == lanRMBusDataChanged {
					checkRBusFuzz(t, r.payload)
				}
				if r.header == lanXHeader {
					decodeTurnoutInfo(r.payload)
					decodeExtendedInfo(r.payload)
					decodeFirmware(r.payload)
				}
				if r.header == 0x84 && len(r.payload) == 16 {
					statusFromSystemState(parseSystemState(r.payload))
				}
			}
			data = rest
		}
	})
}

func FuzzTypedObservations(f *testing.F) {
	for _, p := range [][]byte{nil, {0}, {0x43, 0, 3, 2, 0x42}, {0x44, 0, 4, 0, 0xff, 0xbb}, make([]byte, 11), make([]byte, 16), {0xf3, 0xa, 1, 0x42, 0xba}} {
		f.Add(p)
	}
	f.Fuzz(func(t *testing.T, p []byte) {
		if len(p) > 1024 {
			t.Skip()
		}
		checkRBusFuzz(t, p)
		_, basic, ok := decodeTurnoutInfo(p)
		if ok && (basic.Address < station.MinBasicAccessoryAddress || basic.Address > station.MaxBasicAccessoryAddress || !basic.ObservedAt.IsZero()) {
			t.Fatal(basic)
		}
		extended, ok := decodeExtendedInfo(p)
		if ok && (extended.Address < station.MinExtendedAccessoryAddress || extended.Address > station.MaxExtendedAccessoryAddress || !extended.ObservedAt.IsZero()) {
			t.Fatal(extended)
		}
		decodeFirmware(p)
		if len(p) == 16 {
			statusFromSystemState(parseSystemState(p))
		}
	})
}

func checkRBusFuzz(t *testing.T, p []byte) {
	t.Helper()
	inputs := decodeRBusInputs(p)
	valid := len(p) == 11 && p[0] < 2
	if !valid {
		if len(inputs) != 0 {
			t.Fatal("malformed R-BUS fabricated observations")
		}
		return
	}
	if len(inputs) != 80 {
		t.Fatal("incomplete batch")
	}
	for i, input := range inputs {
		if input.Address != int(p[0])*80+i+1 || input.Active != (p[1+i/8]&(1<<uint(i%8)) != 0) {
			t.Fatal("invented R-BUS state")
		}
	}
}
