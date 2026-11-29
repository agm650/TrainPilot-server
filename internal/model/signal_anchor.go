package model

import (
	"bytes"
	"encoding/json"
	"fmt"
)

type LayoutSignalAnchor struct {
	Kind                  string  `json:"kind"`
	TrackSectionID        string  `json:"trackSectionId"`
	PositionRatio         float64 `json:"positionRatio"`
	LateralOffset         float64 `json:"lateralOffset"`
	RotationOffsetDegrees float64 `json:"rotationOffsetDegrees"`
}

// Presence is tracked only on input. Old archives may omit anchor; current
// writes must explicitly supply either the full object or null.
func (p LayoutSignalPosition) HasAnchorField() bool { return !p.anchorOmitted }

func (p *LayoutSignalPosition) UnmarshalJSON(data []byte) error {
	type plain LayoutSignalPosition
	var decoded plain
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&decoded); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	*p = LayoutSignalPosition(decoded)
	_, present := fields["anchor"]
	p.anchorOmitted = !present
	return nil
}

func (a *LayoutSignalAnchor) UnmarshalJSON(data []byte) error {
	var input struct {
		Kind                  *string  `json:"kind"`
		TrackSectionID        *string  `json:"trackSectionId"`
		PositionRatio         *float64 `json:"positionRatio"`
		LateralOffset         *float64 `json:"lateralOffset"`
		RotationOffsetDegrees *float64 `json:"rotationOffsetDegrees"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return err
	}
	if input.Kind == nil || input.TrackSectionID == nil || input.PositionRatio == nil || input.LateralOffset == nil || input.RotationOffsetDegrees == nil {
		return fmt.Errorf("%w: all anchor fields are required", ErrInvalidLayoutPresentation)
	}
	*a = LayoutSignalAnchor{Kind: *input.Kind, TrackSectionID: *input.TrackSectionID, PositionRatio: *input.PositionRatio, LateralOffset: *input.LateralOffset, RotationOffsetDegrees: *input.RotationOffsetDegrees}
	return nil
}
