package z21

import (
	"encoding/binary"

	"github.com/agm650/TrainPilot-server/internal/station"
)

// Payload aliases the datagram and is only valid until its receive buffer is
// reused. A bad length stops this datagram; a bad checksum skips one record.
// Unknown complete LAN records remain valid for the driver's health tracking.
type lanRecord struct {
	header  uint16
	payload []byte
	valid   bool
}

func decodeLANRecord(data []byte) (lanRecord, []byte, bool) {
	if len(data) < 4 {
		return lanRecord{}, nil, false
	}
	n := int(binary.LittleEndian.Uint16(data[:2]))
	if n < 4 || n > len(data) {
		return lanRecord{}, nil, false
	}
	r := lanRecord{header: binary.LittleEndian.Uint16(data[2:4]), payload: data[4:n]}
	r.valid = r.header != lanXHeader || (len(r.payload) > 0 && xor(r.payload) == 0)
	return r, data[n:], true
}

func decodeRBusInputs(payload []byte) []station.FeedbackInput {
	if len(payload) != 11 || payload[0] >= rbusGroupCount {
		return nil
	}
	inputs := make([]station.FeedbackInput, 0, rbusInputsPerGroup)
	for i, bits := range payload[1:] {
		for bit := 0; bit < 8; bit++ {
			inputs = append(inputs, station.FeedbackInput{Address: int(payload[0])*rbusInputsPerGroup + i*8 + bit + 1, Active: bits&(1<<bit) != 0})
		}
	}
	return inputs
}

func decodeTurnoutInfo(payload []byte) (uint16, station.AccessoryStateEvent, bool) {
	if len(payload) != 5 || payload[0] != lanXGetTurnoutInfo {
		return 0, station.AccessoryStateEvent{}, false
	}
	fAddress := uint16(payload[1])<<8 | uint16(payload[2])
	address, err := fAddressToLinearAddress(fAddress)
	if err != nil {
		return 0, station.AccessoryStateEvent{}, false
	}
	e := station.AccessoryStateEvent{Address: address, Quality: station.AccessoryReportStation}
	switch payload[3] & 3 {
	case 0:
		e.State = station.AccessoryReportUnknown
	case 1:
		e.State, e.Position = station.AccessoryReportKnown, station.AccessoryPosition1
	case 2:
		e.State, e.Position = station.AccessoryReportKnown, station.AccessoryPosition2
	case 3:
		e.State = station.AccessoryReportInvalid
	}
	return fAddress, e, true
}

func decodeFirmware(payload []byte) (uint16, bool) {
	if len(payload) != 5 || payload[0] != 0xF3 || payload[1] != 0x0A {
		return 0, false
	}
	for _, b := range payload[2:4] {
		if b&15 > 9 || b>>4 > 9 {
			return 0, false
		}
	}
	return uint16(payload[2])<<8 | uint16(payload[3]), true
}

func decodeExtendedInfo(payload []byte) (station.ExtendedAccessoryStateEvent, bool) {
	if len(payload) != 6 || payload[0] != lanXGetExtendedAccessoryInfo {
		return station.ExtendedAccessoryStateEvent{}, false
	}
	address := (int(payload[1])<<8 | int(payload[2])) - 3
	if _, err := extendedRawAddress(address); err != nil {
		return station.ExtendedAccessoryStateEvent{}, false
	}
	e := station.ExtendedAccessoryStateEvent{Address: address, Quality: station.AccessoryReportStation}
	switch payload[4] {
	case 0:
		aspect := int(payload[3])
		e.Aspect, e.State = &aspect, station.AccessoryReportKnown
	case 255:
		e.State = station.AccessoryReportUnknown
	default:
		e.State = station.AccessoryReportInvalid
	}
	return e, true
}

type systemState struct {
	mainCurrent, programmingCurrent, filteredMainCurrent, temperature int16
	supplyVoltage, trackVoltage                                       uint16
	centralState, centralStateEx, capabilities                        byte
}

func parseSystemState(payload []byte) systemState {
	return systemState{
		mainCurrent:         int16(binary.LittleEndian.Uint16(payload[0:2])),
		programmingCurrent:  int16(binary.LittleEndian.Uint16(payload[2:4])),
		filteredMainCurrent: int16(binary.LittleEndian.Uint16(payload[4:6])),
		temperature:         int16(binary.LittleEndian.Uint16(payload[6:8])),
		supplyVoltage:       binary.LittleEndian.Uint16(payload[8:10]),
		trackVoltage:        binary.LittleEndian.Uint16(payload[10:12]),
		centralState:        payload[12], centralStateEx: payload[13], capabilities: payload[15],
	}
}

func statusFromSystemState(s systemState) station.Status {
	power := "on"
	if s.centralState&0x02 != 0 {
		power = "off"
	}
	return station.Status{
		TrackPower: power, EmergencyStop: s.centralState&0x01 != 0,
		ShortCircuit: s.centralState&0x04 != 0, ProgrammingMode: s.centralState&0x20 != 0,
		MainCurrentMilliAmps: s.mainCurrent, ProgrammingCurrentMilliAmps: s.programmingCurrent,
		FilteredMainCurrentMilliAmps: s.filteredMainCurrent, TemperatureCelsius: s.temperature,
		SupplyVoltageMilliVolts: s.supplyVoltage, TrackVoltageMilliVolts: s.trackVoltage,
		HighTemperature: s.centralStateEx&0x01 != 0, PowerLost: s.centralStateEx&0x02 != 0,
		ExternalShortCircuit: s.centralStateEx&0x04 != 0, InternalShortCircuit: s.centralStateEx&0x08 != 0,
	}
}
