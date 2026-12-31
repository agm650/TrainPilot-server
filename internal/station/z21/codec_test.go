package z21

import (
	"bytes"
	"encoding/hex"
	"testing"

	"github.com/agm650/TrainPilot-server/internal/station"
)

func TestCodecGoldenPackets(t *testing.T) {
	extended, err := EncodeExtendedAccessory(station.ExtendedAccessoryCommand{Address: 1, Aspect: 16})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, want string
		got        []byte
	}{
		{"broadcast", "0800500003000000", broadcastFlagsPacket()},
		{"rbus-group-0", "0500810000", lan(lanRMBusGetData, 0)},
		{"rbus-group-1", "0500810001", lan(lanRMBusGetData, 1)},
		{"status", "07004000212203", xbus(0x21, 0x22)},
		{"turnout-query", "0800400043000340", turnoutInfoRequestPacket(3)},
		{"turnout-on", "09004000530003a8f8", turnoutCommandPacket(3, station.AccessoryPosition1, true)},
		{"extended", "0a004000540004100040", extended},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want, err := hex.DecodeString(tc.want)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(tc.got, want) {
				t.Fatalf("got %x, want %x", tc.got, want)
			}
		})
	}
}

func TestCodecLANRecordBoundariesAndChecksumPolicy(t *testing.T) {
	good := xbus(0x62, 0x22, 2)
	bad := bytes.Clone(good)
	bad[len(bad)-1] ^= 1
	unknown := []byte{4, 0, 0x99, 0}
	data := append(append(append(bytes.Clone(bad), unknown...), good...), 1, 2)
	for i, valid := range []bool{false, true, true} {
		r, rest, ok := decodeLANRecord(data)
		if !ok || r.valid != valid || len(rest) >= len(data) {
			t.Fatalf("record %d: %+v, ok=%v", i, r, ok)
		}
		data = rest
	}
	if _, _, ok := decodeLANRecord(data); ok {
		t.Fatal("accepted truncated tail")
	}
	for n := 0; n < len(good); n++ {
		if _, _, ok := decodeLANRecord(good[:n]); ok {
			t.Fatalf("accepted prefix length %d", n)
		}
	}
	for _, data := range [][]byte{{0, 0, 0, 0}, {3, 0, 0, 0}, {255, 255, 0, 0}} {
		if _, _, ok := decodeLANRecord(data); ok {
			t.Fatalf("accepted bad length %x", data)
		}
	}
}

func TestCodecRBusGroupsAndTypedObservations(t *testing.T) {
	for group := 0; group < 2; group++ {
		payload := make([]byte, 11)
		payload[0] = byte(group)
		payload[1] = 1
		payload[10] = 128
		inputs := decodeRBusInputs(payload)
		if len(inputs) != 80 {
			t.Fatalf("inputs=%d", len(inputs))
		}
		for i, input := range inputs {
			if input.Address != group*80+i+1 || input.Active != (i == 0 || i == 79) {
				t.Fatalf("group=%d input=%+v", group, input)
			}
		}
	}
	if decodeRBusInputs([]byte{0}) != nil || decodeRBusInputs(make([]byte, 12)) != nil {
		t.Fatal("accepted malformed R-BUS")
	}
	badGroup := make([]byte, 11)
	badGroup[0] = 2
	if decodeRBusInputs(badGroup) != nil {
		t.Fatal("invented third group")
	}
	_, turnout, ok := decodeTurnoutInfo([]byte{0x43, 0, 3, 2, 0x42})
	if !ok || turnout.Address != 4 || turnout.Position != station.AccessoryPosition2 || !turnout.ObservedAt.IsZero() {
		t.Fatal(turnout, ok)
	}
	extended, ok := decodeExtendedInfo([]byte{0x44, 0, 4, 0, 0xff, 0xbb})
	if !ok || extended.Address != 1 || extended.Aspect != nil || extended.State != station.AccessoryReportUnknown || !extended.ObservedAt.IsZero() {
		t.Fatal(extended, ok)
	}
	if value, ok := decodeFirmware([]byte{0xf3, 0x0a, 0x01, 0x42, 0xba}); !ok || value != 0x0142 {
		t.Fatal(value, ok)
	}
	if _, ok := decodeFirmware([]byte{0xf3, 0x0a, 0x01, 0xfa, 0}); ok {
		t.Fatal("accepted invalid BCD")
	}
	state := parseSystemState([]byte{0xff, 0xff, 2, 0, 3, 0, 4, 0, 5, 0, 6, 0, 0x27, 0xf, 0, 0x80})
	status := statusFromSystemState(state)
	if status.MainCurrentMilliAmps != -1 || status.TrackVoltageMilliVolts != 6 || status.TrackPower != "off" || !status.EmergencyStop || !status.ShortCircuit || !status.ProgrammingMode || !status.HighTemperature || !status.PowerLost || !status.ExternalShortCircuit || !status.InternalShortCircuit || state.capabilities != 0x80 {
		t.Fatal(status, state)
	}
}
