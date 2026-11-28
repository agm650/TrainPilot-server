package model

// DCCEXTurnoutBinding is deployment-local metadata, never a layout definition
// or a fresh accessory observation. CreatedAddress records the definition that
// this installation successfully created/updated, not ownership by ID alone.
type DCCEXTurnoutBinding struct {
	StationIdentity string
	TurnoutID       string
	EndpointID      string
	ObjectID        int
	LinearAddress   int
	Revision        uint64
	CreatedAddress  int
	Active          bool
}

const MaxDCCEXTurnoutObjectID = 32767

type DCCEXTurnoutDiagnostic struct {
	TurnoutID      string `json:"turnoutId"`
	EndpointID     string `json:"endpointId"`
	ObjectID       int    `json:"objectId"`
	LinearAddress  int    `json:"linearAddress"`
	CreatedAddress int    `json:"createdAddress"`
	Revision       uint64 `json:"revision"`
	State          string `json:"state"`
	Reason         string `json:"reason,omitempty"`
	ReasonCode     string `json:"reasonCode,omitempty"`
}
type DCCEXTurnoutDiagnostics struct {
	Mode            string                   `json:"mode"`
	Firmware        string                   `json:"firmware"`
	StationIdentity string                   `json:"stationIdentity"`
	Bindings        []DCCEXTurnoutDiagnostic `json:"bindings"`
	LastError       string                   `json:"lastError,omitempty"`
}
