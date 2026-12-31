package z21

import (
	"encoding/binary"
	"fmt"

	"github.com/agm650/TrainPilot-server/internal/station"
)

func xor(data []byte) byte {
	var out byte
	for _, b := range data {
		out ^= b
	}
	return out
}

func xbus(payload ...byte) []byte {
	record := make([]byte, 4+len(payload)+1)
	binary.LittleEndian.PutUint16(record[0:2], uint16(len(record)))
	binary.LittleEndian.PutUint16(record[2:4], 0x0040)
	copy(record[4:], payload)
	record[len(record)-1] = xor(payload)
	return record
}

func linearAddressToFAddress(address int) (uint16, error) {
	if address < station.MinBasicAccessoryAddress || address > station.MaxBasicAccessoryAddress {
		return 0, fmt.Errorf("%w: got %d, want %d..%d", station.ErrInvalidAccessoryAddress, address, station.MinBasicAccessoryAddress, station.MaxBasicAccessoryAddress)
	}
	return uint16(address - 1), nil
}

func fAddressToLinearAddress(fAddress uint16) (int, error) {
	address := int(fAddress) + 1
	if address < station.MinBasicAccessoryAddress || address > station.MaxBasicAccessoryAddress {
		return 0, fmt.Errorf("%w: z21 FAdr %d", station.ErrInvalidAccessoryAddress, fAddress)
	}
	return address, nil
}

func turnoutCommandPacket(fAddress uint16, position station.AccessoryPosition, activate bool) []byte {
	db2 := byte(0x80 | 0x20) // 1 0 Q 0 A 0 0 P, with Q=1.
	if activate {
		db2 |= 0x08
	}
	if position == station.AccessoryPosition2 {
		db2 |= 0x01
	}
	return xbus(lanXSetTurnout, byte(fAddress>>8), byte(fAddress), db2)
}

func turnoutInfoRequestPacket(fAddress uint16) []byte {
	return xbus(lanXGetTurnoutInfo, byte(fAddress>>8), byte(fAddress))
}

func lan(header uint16, payload ...byte) []byte {
	record := make([]byte, 4+len(payload))
	binary.LittleEndian.PutUint16(record[0:2], uint16(len(record)))
	binary.LittleEndian.PutUint16(record[2:4], header)
	copy(record[4:], payload)
	return record
}

func broadcastFlagsPacket() []byte {
	payload := make([]byte, 4)
	binary.LittleEndian.PutUint32(payload, broadcastFlags)
	return lan(lanSetBroadcastFlags, payload...)
}

// Extended addressing follows RCN-213: displayed address 1 is raw address 4.
// It must not use the basic accessory offset or turnout activation pulses.
func extendedRawAddress(address int) (uint16, error) {
	if address < station.MinExtendedAccessoryAddress || address > station.MaxExtendedAccessoryAddress {
		return 0, station.ErrInvalidExtendedAccessoryAddress
	}
	return uint16(address + 3), nil
}

func extendedAccessoryPacket(command station.ExtendedAccessoryCommand) ([]byte, error) {
	if err := command.Validate(); err != nil {
		return nil, err
	}
	raw, _ := extendedRawAddress(command.Address)
	return xbus(lanXSetExtendedAccessory, byte(raw>>8), byte(raw), byte(command.Aspect), 0), nil
}

// EncodeExtendedAccessory returns the same packet used by the driver, without
// opening a connection. Sending it does not establish physical confirmation.
func EncodeExtendedAccessory(command station.ExtendedAccessoryCommand) ([]byte, error) {
	return extendedAccessoryPacket(command)
}

func extendedInfoPacket(address int) ([]byte, error) {
	raw, err := extendedRawAddress(address)
	if err != nil {
		return nil, err
	}
	return xbus(lanXGetExtendedAccessoryInfo, byte(raw>>8), byte(raw), 0), nil
}
