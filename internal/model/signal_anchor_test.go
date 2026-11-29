package model

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSignalAnchorWireRequiresCompleteObjectAndTracksExplicitNull(t *testing.T) {
	valid := `{"kind":"track-section","trackSectionId":"ab","positionRatio":0,"lateralOffset":0,"rotationOffsetDegrees":0}`
	for _, field := range []string{"kind", "trackSectionId", "positionRatio", "lateralOffset", "rotationOffsetDegrees"} {
		t.Run(field, func(t *testing.T) {
			var fields map[string]json.RawMessage
			if err := json.Unmarshal([]byte(valid), &fields); err != nil {
				t.Fatal(err)
			}
			delete(fields, field)
			data, _ := json.Marshal(fields)
			var a LayoutSignalAnchor
			if json.Unmarshal(data, &a) == nil {
				t.Fatal("missing anchor field accepted", field)
			}
		})
	}
	for _, body := range []string{strings.Replace(valid, `"positionRatio":0`, `"positionRatio":null`, 1), strings.Replace(valid, `"lateralOffset":0`, `"lateralOffset":0,"unknown":true`, 1)} {
		var a LayoutSignalAnchor
		if json.Unmarshal([]byte(body), &a) == nil {
			t.Fatal("invalid anchor accepted", body)
		}
	}
	for _, tc := range []struct {
		body    string
		present bool
	}{{`{"signalId":"s"}`, false}, {`{"signalId":"s","anchor":null}`, true}, {`{"signalId":"s","anchor":` + valid + `}`, true}} {
		var v LayoutSignalPosition
		if err := json.Unmarshal([]byte(tc.body), &v); err != nil || v.HasAnchorField() != tc.present {
			t.Fatal(v, err)
		}
	}
}
