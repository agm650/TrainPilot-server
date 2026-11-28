package station

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var ErrUnsupported = errors.New("command not supported by station driver")
var ErrOffline = errors.New("command station is offline")
var ErrInvalidAccessoryAddress = errors.New("invalid basic accessory address")
var ErrInvalidAccessoryPosition = errors.New("invalid basic accessory position")
var ErrAccessoryInitializationRequired = errors.New("accessory requires explicit initialization")

// AccessoryControlMode selects raw packets or command-station objects. It
// carries no turnout geometry and is currently configurable only for DCC-EX.
type AccessoryControlMode string

const (
	AccessoryControlRaw      AccessoryControlMode = "raw"
	AccessoryControlDeclared AccessoryControlMode = "declared"
)

func (m AccessoryControlMode) Valid() bool {
	return m == AccessoryControlRaw || m == AccessoryControlDeclared
}

const (
	// MinBasicAccessoryAddress and MaxBasicAccessoryAddress delimit the
	// portable TrainPilot range for DCC basic accessory linear addresses.
	// Addresses 2041 through 2044 are excluded because they map to the DCC
	// accessory broadcast decoder in systems such as DCC-EX.
	MinBasicAccessoryAddress = 1
	MaxBasicAccessoryAddress = 2040
)

type Connectivity string

const (
	Online   Connectivity = "online"
	Degraded Connectivity = "degraded"
	Offline  Connectivity = "offline"
)

type Health struct {
	Connectivity Connectivity `json:"connectivity"`
	LastSeen     *time.Time   `json:"lastSeen,omitempty"`
}

type Direction string

const (
	Forward Direction = "forward"
	Reverse Direction = "reverse"
)

func (d Direction) Valid() bool {
	return d == Forward || d == Reverse
}

// AccessoryPosition identifies one of the two outputs of a DCC basic
// accessory. It deliberately carries no turnout geometry.
type AccessoryPosition string

const (
	AccessoryPosition1 AccessoryPosition = "position1"
	AccessoryPosition2 AccessoryPosition = "position2"
)

func (p AccessoryPosition) Valid() bool {
	return p == AccessoryPosition1 || p == AccessoryPosition2
}

func (p AccessoryPosition) Inverted() AccessoryPosition {
	switch p {
	case AccessoryPosition1:
		return AccessoryPosition2
	case AccessoryPosition2:
		return AccessoryPosition1
	default:
		return p
	}
}

// AccessoryCommand addresses one DCC basic accessory output using the
// canonical TrainPilot linear address.
type AccessoryCommand struct {
	Address  int               `json:"address"`
	Position AccessoryPosition `json:"position"`
}

func (c AccessoryCommand) Validate() error {
	if c.Address < MinBasicAccessoryAddress || c.Address > MaxBasicAccessoryAddress {
		return fmt.Errorf("%w: got %d, want %d..%d", ErrInvalidAccessoryAddress, c.Address, MinBasicAccessoryAddress, MaxBasicAccessoryAddress)
	}
	if !c.Position.Valid() {
		return fmt.Errorf("%w: %q", ErrInvalidAccessoryPosition, c.Position)
	}
	return nil
}

// AccessoryReportQuality describes how authoritative an accessory observation
// is. It never promotes a command-station echo to physical confirmation.
type AccessoryReportQuality string

const (
	// AccessoryReportStation means the command station reported its function
	// state. It is not proof that the physical blades moved.
	AccessoryReportStation AccessoryReportQuality = "station"
	// AccessoryReportAssumed means the state is inferred from a successful
	// command or protocol echo, without authoritative station feedback.
	AccessoryReportAssumed AccessoryReportQuality = "assumed"
	// AccessoryReportPhysical is reserved for a real position sensor.
	AccessoryReportPhysical AccessoryReportQuality = "physical"
)

func (q AccessoryReportQuality) Valid() bool {
	switch q {
	case AccessoryReportStation, AccessoryReportAssumed, AccessoryReportPhysical:
		return true
	default:
		return false
	}
}

// AccessoryReportState distinguishes a known binary position from Z21 reports
// that explicitly mean "not switched yet" or "invalid combination".
type AccessoryReportState string

const (
	AccessoryReportKnown   AccessoryReportState = "known"
	AccessoryReportUnknown AccessoryReportState = "unknown"
	AccessoryReportInvalid AccessoryReportState = "invalid"
)

func (s AccessoryReportState) Valid() bool {
	return s == AccessoryReportKnown || s == AccessoryReportUnknown || s == AccessoryReportInvalid
}

// AccessoryStateEvent reports the last observed binary state of one basic
// accessory endpoint.
type AccessoryStateEvent struct {
	Address               int                    `json:"address"`
	Position              AccessoryPosition      `json:"position,omitempty"`
	State                 AccessoryReportState   `json:"state,omitempty"`
	Quality               AccessoryReportQuality `json:"quality"`
	ObservedAt            time.Time              `json:"observedAt"`
	Generation            uint64                 `json:"-"`
	PowerGeneration       uint64                 `json:"-"`
	BindingGeneration     uint64                 `json:"-"`
	ObservationGeneration uint64                 `json:"-"`
	InvalidateAll         bool                   `json:"-"`
}

// AccessorySynchronization fences cached route observations without I/O.
// Position is logical station state and is exposed only when Ready.
type AccessorySynchronization struct {
	TurnoutID             string
	EndpointID            string
	Managed               bool
	Prepared              bool
	Ready                 bool
	Generation            uint64
	PowerGeneration       uint64
	BindingGeneration     uint64
	ObservationGeneration uint64
	Position              AccessoryPosition
}

type AccessorySynchronizationProvider interface {
	BasicAccessorySynchronization(int) AccessorySynchronization
}

// BasicAccessoryInitializer must only be called after explicit operator intent
// and business safety checks. It never bypasses the driver preparation gate.
type BasicAccessoryInitializer interface {
	InitializeBasicAccessory(context.Context, AccessoryCommand) error
}

type AccessoryStateValidator interface {
	AccessoryStateEventCurrent(AccessoryStateEvent) bool
}

func (e AccessoryStateEvent) HasKnownPosition() bool {
	return (e.State == "" || e.State == AccessoryReportKnown) && e.Position.Valid()
}

type Capabilities struct {
	ExtendedAccessoryControl bool                     `json:"extendedAccessoryControl"`
	ExtendedAccessoryLimits  *ExtendedAccessoryLimits `json:"extendedAccessoryLimits,omitempty"`
	Driver                   string                   `json:"driver"`
	TrackPower               bool                     `json:"trackPower"`
	LocomotiveControl        bool                     `json:"locomotiveControl"`
	Functions                int                      `json:"functions"`
	MaxFunctionNumber        int                      `json:"maxFunctionNumber"`
	AccessoryControl         bool                     `json:"accessoryControl"`
	Feedback                 bool                     `json:"feedback"`
}

type FeedbackEvent struct {
	Source  string
	Kind    string
	Address int
	Active  bool
	// Generation fences queued observations across a station resynchronization.
	Generation      uint64
	PowerGeneration uint64
	// Non-nil Inputs is one complete frame, including an explicitly empty one.
	// Nil preserves the legacy individual observation contract.
	Inputs []FeedbackInput
}

type FeedbackInput struct {
	Address int
	Active  bool
}

// FeedbackState describes transport/data validity, independently from the
// public command-station connectivity status. Missing sensors remain unknown.
type FeedbackState struct {
	Source          string
	Generation      uint64
	Available       bool
	PowerGeneration uint64
}

type FeedbackStateProvider interface {
	FeedbackState() FeedbackState
}

type FeedbackPowerResynchronizer interface {
	BeginFeedbackPowerSync()
	RefreshFeedback(context.Context) error
}

type Status struct {
	Connectivity                 Connectivity `json:"connectivity"`
	LastSeen                     *time.Time   `json:"lastSeen,omitempty"`
	TrackPower                   string       `json:"trackPower"`
	EmergencyStop                bool         `json:"emergencyStop"`
	ShortCircuit                 bool         `json:"shortCircuit"`
	ProgrammingMode              bool         `json:"programmingMode"`
	MainCurrentMilliAmps         int16        `json:"mainCurrentMilliAmps"`
	ProgrammingCurrentMilliAmps  int16        `json:"programmingCurrentMilliAmps"`
	FilteredMainCurrentMilliAmps int16        `json:"filteredMainCurrentMilliAmps"`
	TemperatureCelsius           int16        `json:"temperatureCelsius"`
	SupplyVoltageMilliVolts      uint16       `json:"supplyVoltageMilliVolts"`
	TrackVoltageMilliVolts       uint16       `json:"trackVoltageMilliVolts"`
	HighTemperature              bool         `json:"highTemperature"`
	PowerLost                    bool         `json:"powerLost"`
	ExternalShortCircuit         bool         `json:"externalShortCircuit"`
	InternalShortCircuit         bool         `json:"internalShortCircuit"`
}

type StatusProvider interface {
	Status(context.Context) (Status, error)
}

// StatusEventProvider is implemented by station drivers that expose
// asynchronous station status updates to the service layer.
type StatusEventProvider interface {
	StatusEvents() <-chan Status
}

// AccessoryStateEventProvider is implemented by drivers that can publish
// basic accessory state observations. Drivers must document their buffering
// and backpressure policy.
type AccessoryStateEventProvider interface {
	AccessoryStateEvents() <-chan AccessoryStateEvent
}

// BasicAccessoryStateQuerier observes an endpoint without energizing an output.
// Implementations must return the response to this query, never a cached command.
type BasicAccessoryStateQuerier interface {
	QueryBasicAccessory(context.Context, int) (AccessoryStateEvent, error)
}

// BasicAccessoryQuerySupport refines optional query support when a driver's
// runtime mode or firmware can disable it. It does not establish endpoint state.
type BasicAccessoryQuerySupport interface {
	BasicAccessoryQueriesSupported() bool
}

func CanQueryBasicAccessories(driver CommandStation) bool {
	if _, ok := driver.(BasicAccessoryStateQuerier); !ok {
		return false
	}
	if support, ok := driver.(BasicAccessoryQuerySupport); ok {
		return support.BasicAccessoryQueriesSupported()
	}
	return true
}

type HealthProvider interface {
	Health() Health
}

func CheckCommandAllowed(s CommandStation) error {
	if provider, ok := s.(HealthProvider); ok && provider.Health().Connectivity == Offline {
		return ErrOffline
	}
	return nil
}

type CommandStation interface {
	Connect(context.Context) error
	Close() error
	Capabilities() Capabilities
	SetTrackPower(context.Context, bool) error
	EmergencyStop(context.Context) error
	SetLocoSpeed(context.Context, int, float64, Direction) error
	SetLocoFunction(context.Context, int, int, bool) error
	SetBasicAccessory(context.Context, AccessoryCommand) error
	Feedback() <-chan FeedbackEvent
}
