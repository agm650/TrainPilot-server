package buildinfo

import (
	"strings"
	"testing"
)

func TestInjectedMetadataOverridesDevelopmentFallback(t *testing.T) {
	oldVersion, oldCommit, oldDate := Version, Commit, Date
	defer func() { Version, Commit, Date = oldVersion, oldCommit, oldDate }()
	Version, Commit, Date = "2.0.0", "abc123", "2026-11-29T00:00:00Z"
	v := Current()
	if v.Version != Version || v.Commit != Commit || v.Date != Date {
		t.Fatal(v)
	}
	if !strings.Contains(Format("dccd"), "dccd version 2.0.0 (commit abc123, built 2026-11-29T00:00:00Z)") {
		t.Fatal(Format("dccd"))
	}
}
