package maintenance

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Sessions        string `json:"sessions"`
	Audit           string `json:"audit"`
	Leases          string `json:"leases"`
	BackupRetention string `json:"backupRetention"`
	BackupDirectory string `json:"backupDirectory,omitempty"`
	RunAt           string `json:"runAt"`
	BatchSize       int    `json:"batchSize"`
}

func DefaultConfig() Config {
	return Config{Sessions: "7d", Audit: "14d", Leases: "7d", BackupRetention: "7d", RunAt: "01:00", BatchSize: 100}
}
func ParseDuration(text string) (time.Duration, error) {
	if strings.HasSuffix(text, "d") {
		n, err := strconv.ParseInt(strings.TrimSuffix(text, "d"), 10, 64)
		if err != nil || n < 1 || n > 36500 {
			return 0, ErrInvalidRequest
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(text)
	if err != nil || d <= 0 || d > 36500*24*time.Hour {
		return 0, ErrInvalidRequest
	}
	return d, nil
}
func (c Config) Validate() error {
	for name, value := range map[string]string{"sessions": c.Sessions, "audit": c.Audit, "leases": c.Leases, "backupRetention": c.BackupRetention} {
		if _, err := ParseDuration(value); err != nil {
			return fmt.Errorf("maintenance.%s: positive duration required (days use d)", name)
		}
	}
	if _, err := time.Parse("15:04", c.RunAt); err != nil {
		return fmt.Errorf("maintenance.runAt: expected HH:MM")
	}
	if c.BatchSize < 1 || c.BatchSize > 1000 {
		return fmt.Errorf("maintenance.batchSize must be 1..1000")
	}
	return nil
}
func (c Config) Duration(kind string) (time.Duration, error) {
	switch kind {
	case "audit":
		return ParseDuration(c.Audit)
	case "leases":
		return ParseDuration(c.Leases)
	case "sessions":
		return ParseDuration(c.Sessions)
	}
	return 0, ErrInvalidRequest
}

type Request struct {
	Types     []string `json:"types"`
	OlderThan string   `json:"olderThan,omitempty"`
	Apply     bool     `json:"apply"`
}

func (r Request) Categories() ([]string, error) {
	if r.OlderThan != "" {
		if _, err := ParseDuration(r.OlderThan); err != nil {
			return nil, err
		}
	}
	selected := map[string]bool{}
	for _, kind := range r.Types {
		if selected[kind] {
			return nil, ErrInvalidRequest
		}
		selected[kind] = true
	}
	if len(selected) == 0 {
		return nil, ErrInvalidRequest
	}
	if selected["all"] {
		if len(selected) != 1 {
			return nil, ErrInvalidRequest
		}
		return []string{"audit", "leases", "sessions"}, nil
	}
	for kind := range selected {
		if kind != "audit" && kind != "leases" && kind != "sessions" {
			return nil, ErrInvalidRequest
		}
	}
	// Purge references first; sessions are evaluated against the resulting DB.
	var ordered []string
	for _, kind := range []string{"audit", "leases", "sessions"} {
		if selected[kind] {
			ordered = append(ordered, kind)
		}
	}
	return ordered, nil
}
