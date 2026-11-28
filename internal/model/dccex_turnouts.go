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
