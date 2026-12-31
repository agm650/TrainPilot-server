package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strings"
	"time"

	"github.com/agm650/TrainPilot-server/internal/auth"
	"github.com/agm650/TrainPilot-server/internal/maintenance"
	"github.com/agm650/TrainPilot-server/internal/station"
)

type DatabaseConfig struct {
	Backend     string `json:"backend,omitempty"`
	Path        string `json:"path"`
	JournalMode string `json:"journalMode"`
}

func (d DatabaseConfig) ValidateBackend() error {
	if d.Backend != "" && d.Backend != "sqlite" {
		return errors.New("database.backend is unsupported; only sqlite is available")
	}
	return nil
}

type Config struct {
	Maintenance maintenance.Config `json:"maintenance"`
	Shutdown    struct {
		Timeout     time.Duration `json:"-"`
		TimeoutText string        `json:"timeout"`
	} `json:"shutdown"`
	Logging struct {
		File   string `json:"file"`
		Format string `json:"format,omitempty"`
		Level  string `json:"level,omitempty"`
	} `json:"logging"`
	HTTP struct {
		Listen  string `json:"listen"`
		TLSCert string `json:"tlsCert,omitempty"`
		TLSKey  string `json:"tlsKey,omitempty"`
	} `json:"http"`
	Diagnostics struct {
		Enabled     bool   `json:"enabled"`
		Listen      string `json:"listen"`
		Metrics     bool   `json:"metrics"`
		Pprof       bool   `json:"pprof"`
		LogFeedback bool   `json:"logFeedback"`
	} `json:"diagnostics"`
	Admin struct {
		Socket string `json:"socket"`
		Mode   uint32 `json:"mode"`
	} `json:"admin"`
	Database DatabaseConfig `json:"database"`
	Station  struct {
		Driver               string                       `json:"driver"`
		Address              string                       `json:"address"`
		Port                 int                          `json:"port"`
		Transport            string                       `json:"transport"`
		OfflineAfter         time.Duration                `json:"-"`
		OfflineAfterText     string                       `json:"offlineAfter"`
		AccessoryPulse       time.Duration                `json:"-"`
		AccessoryPulseText   string                       `json:"accessoryPulse"`
		DCCEXTurnoutMode     station.AccessoryControlMode `json:"dccexTurnoutMode"`
		DCCEXTurnoutIdentity string                       `json:"dccexTurnoutIdentity"`
	} `json:"station"`
	Security struct {
		LoginLimits         auth.LoginPolicy `json:"loginLimits"`
		AccessTokenTTL      time.Duration    `json:"-"`
		RefreshTokenTTL     time.Duration    `json:"-"`
		AccessTokenTTLText  string           `json:"accessTokenTTL"`
		RefreshTokenTTLText string           `json:"refreshTokenTTL"`
	} `json:"security"`
	Control struct {
		LeaseTTL          time.Duration `json:"-"`
		StopGrace         time.Duration `json:"-"`
		MonitorPeriod     time.Duration `json:"-"`
		LeaseTTLText      string        `json:"leaseTTL"`
		StopGraceText     string        `json:"stopGrace"`
		MonitorPeriodText string        `json:"monitorPeriod"`
	} `json:"control"`
	Turnout struct {
		ConfirmationTimeout     time.Duration `json:"-"`
		ConfirmationTimeoutText string        `json:"confirmationTimeout"`
	} `json:"turnout"`
	Signalling struct {
		ResyncInterval           time.Duration `json:"-"`
		ResyncIntervalText       string        `json:"resyncInterval"`
		OpeningDelay             time.Duration `json:"-"`
		OpeningDelayText         string        `json:"openingDelay"`
		RefreshInterval          time.Duration `json:"-"`
		RefreshIntervalText      string        `json:"refreshInterval"`
		SafetyDispatchBudget     time.Duration `json:"-"`
		SafetyDispatchBudgetText string        `json:"safetyDispatchBudget"`
	} `json:"signalling"`
	TestAPI  bool `json:"testAPI"`
	SeedDemo bool `json:"seedDemo"`
}

func Default() Config {
	var c Config
	c.Maintenance = maintenance.DefaultConfig()
	c.Shutdown.Timeout = 10 * time.Second
	c.Database.Backend = "sqlite"
	c.Logging.Format = "text"
	c.Logging.Level = "info"
	c.HTTP.Listen = "127.0.0.1:8080"
	c.Diagnostics.Listen = "127.0.0.1:6060"
	c.Diagnostics.Metrics = true
	c.Admin.Socket = "/tmp/dccd-admin.sock"
	c.Admin.Mode = 0o660
	c.Database.Path = "./dcc-control.db"
	c.Database.JournalMode = "wal"
	c.Station.Driver = "simulator"
	c.Station.DCCEXTurnoutMode = station.AccessoryControlRaw
	c.Station.OfflineAfter = 10 * time.Second
	c.Station.AccessoryPulse = 100 * time.Millisecond
	c.Security.AccessTokenTTL = 15 * time.Minute
	c.Security.LoginLimits = auth.DefaultLoginPolicy()
	c.Security.RefreshTokenTTL = 30 * 24 * time.Hour
	c.Control.LeaseTTL = 10 * time.Minute
	c.Control.StopGrace = 2 * time.Second
	c.Control.MonitorPeriod = 250 * time.Millisecond
	c.Turnout.ConfirmationTimeout = 2 * time.Second
	c.Signalling.SafetyDispatchBudget = 100 * time.Millisecond
	c.Signalling.OpeningDelay = 500 * time.Millisecond
	c.Signalling.ResyncInterval = 50 * time.Millisecond
	return c
}

func Load(path string) (Config, error) {
	c := Default()
	if path == "" {
		return c, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, err
	}
	if err := c.Database.ValidateBackend(); err != nil {
		return c, err
	}
	if c.Database.Backend == "" {
		c.Database.Backend = "sqlite"
	}
	if err := c.Security.LoginLimits.Validate(); err != nil {
		return c, fmt.Errorf("security.loginLimits: %w", err)
	}
	if err := c.Maintenance.Validate(); err != nil {
		return c, err
	}
	if c.Logging.Format != "text" && c.Logging.Format != "json" {
		return c, errors.New("logging.format must be text or json")
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(c.Logging.Level)); err != nil {
		return c, errors.New("logging.level must be debug, info, warn or error")
	}
	if level != slog.LevelDebug && level != slog.LevelInfo && level != slog.LevelWarn && level != slog.LevelError {
		return c, errors.New("logging.level must be debug, info, warn or error")
	}
	if !c.Station.DCCEXTurnoutMode.Valid() {
		return c, errors.New("station.dccexTurnoutMode must be raw or declared")
	}
	if c.Station.DCCEXTurnoutMode == station.AccessoryControlDeclared && c.Station.Driver != "dccex" {
		return c, errors.New("station.dccexTurnoutMode declared requires station.driver dccex")
	}
	identity := c.Station.DCCEXTurnoutIdentity
	if identity != strings.TrimSpace(identity) || len(identity) > 128 || strings.ContainsAny(identity, "\r\n\x00") || (c.Station.DCCEXTurnoutMode == station.AccessoryControlDeclared && identity == "") {
		return c, errors.New("station.dccexTurnoutIdentity must be a non-empty stable installation identifier of at most 128 bytes in declared mode, without surrounding whitespace or control separators")
	}
	parse := func(text string, target *time.Duration) error {
		if text == "" {
			return nil
		}
		d, err := time.ParseDuration(text)
		if err != nil {
			return err
		}
		*target = d
		return nil
	}
	if err := parse(c.Shutdown.TimeoutText, &c.Shutdown.Timeout); err != nil {
		return c, fmt.Errorf("shutdown.timeout: %w", err)
	}
	if c.Shutdown.Timeout <= 0 {
		return c, errors.New("shutdown.timeout must be greater than zero")
	}
	if err := parse(c.Security.AccessTokenTTLText, &c.Security.AccessTokenTTL); err != nil {
		return c, err
	}
	if err := parse(c.Security.RefreshTokenTTLText, &c.Security.RefreshTokenTTL); err != nil {
		return c, err
	}
	if err := parse(c.Control.LeaseTTLText, &c.Control.LeaseTTL); err != nil {
		return c, err
	}
	if err := parse(c.Control.StopGraceText, &c.Control.StopGrace); err != nil {
		return c, err
	}
	if err := parse(c.Control.MonitorPeriodText, &c.Control.MonitorPeriod); err != nil {
		return c, err
	}
	if err := parse(c.Turnout.ConfirmationTimeoutText, &c.Turnout.ConfirmationTimeout); err != nil {
		return c, fmt.Errorf("turnout.confirmationTimeout: %w", err)
	}
	if c.Turnout.ConfirmationTimeout <= 0 {
		return c, errors.New("turnout.confirmationTimeout must be greater than zero")
	}
	if err := parse(c.Signalling.ResyncIntervalText, &c.Signalling.ResyncInterval); err != nil {
		return c, fmt.Errorf("signalling.resyncInterval: %w", err)
	}
	if c.Signalling.ResyncInterval < 0 {
		return c, errors.New("signalling.resyncInterval must be non-negative")
	}
	if err := parse(c.Signalling.OpeningDelayText, &c.Signalling.OpeningDelay); err != nil {
		return c, fmt.Errorf("signalling.openingDelay: %w", err)
	}
	if c.Signalling.OpeningDelay < 0 {
		return c, errors.New("signalling.openingDelay must be non-negative (0s disables stability filtering)")
	}
	if err := parse(c.Signalling.RefreshIntervalText, &c.Signalling.RefreshInterval); err != nil {
		return c, fmt.Errorf("signalling.refreshInterval: %w", err)
	}
	if c.Signalling.RefreshInterval < 0 {
		return c, errors.New("signalling.refreshInterval must be non-negative (0s disables refresh)")
	}
	if err := parse(c.Signalling.SafetyDispatchBudgetText, &c.Signalling.SafetyDispatchBudget); err != nil {
		return c, fmt.Errorf("signalling.safetyDispatchBudget: %w", err)
	}
	if c.Signalling.SafetyDispatchBudget <= 0 {
		return c, errors.New("signalling.safetyDispatchBudget must be greater than zero")
	}
	if err := parse(c.Station.OfflineAfterText, &c.Station.OfflineAfter); err != nil {
		return c, fmt.Errorf("station.offlineAfter: %w", err)
	}
	if c.Station.OfflineAfter <= 0 {
		return c, errors.New("station.offlineAfter must be greater than zero")
	}
	if err := parse(c.Station.AccessoryPulseText, &c.Station.AccessoryPulse); err != nil {
		return c, fmt.Errorf("station.accessoryPulse: %w", err)
	}
	if c.Station.AccessoryPulse <= 0 {
		return c, errors.New("station.accessoryPulse must be greater than zero")
	}
	if c.HTTP.Listen == "" || c.Admin.Socket == "" || c.Database.Path == "" {
		return c, errors.New("http.listen, admin.socket and database.path are required")
	}
	if c.Database.JournalMode != "wal" && c.Database.JournalMode != "memory" {
		return c, errors.New("database.journalMode must be wal or memory")
	}
	if c.Diagnostics.Enabled {
		if c.Diagnostics.Listen == "" {
			return c, errors.New("diagnostics.listen is required when diagnostics are enabled")
		}
		if _, _, err := net.SplitHostPort(c.Diagnostics.Listen); err != nil {
			return c, fmt.Errorf("diagnostics.listen: %w", err)
		}
		if c.Diagnostics.Listen == c.HTTP.Listen {
			return c, errors.New("diagnostics.listen must differ from http.listen")
		}
	}
	return c, nil
}
