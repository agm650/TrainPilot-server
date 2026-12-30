package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	adminapi "github.com/agm650/TrainPilot-server/internal/admin"
	httpapi "github.com/agm650/TrainPilot-server/internal/api"
	"github.com/agm650/TrainPilot-server/internal/buildinfo"
	"github.com/agm650/TrainPilot-server/internal/clock"
	"github.com/agm650/TrainPilot-server/internal/config"
	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/instance"
	"github.com/agm650/TrainPilot-server/internal/logfile"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/observability"
	"github.com/agm650/TrainPilot-server/internal/service"
	"github.com/agm650/TrainPilot-server/internal/station"
	"github.com/agm650/TrainPilot-server/internal/station/dccex"
	"github.com/agm650/TrainPilot-server/internal/station/simulator"
	"github.com/agm650/TrainPilot-server/internal/station/z21"
	"github.com/agm650/TrainPilot-server/internal/store"
	"github.com/agm650/TrainPilot-server/internal/transfer"
)

func main() {
	if buildinfo.IsVersionRequest(os.Args[1:]) {
		fmt.Print(buildinfo.Format("dccd"))
		return
	}
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "backup":
		err = backupCommand(os.Args[2:])
	case "serve":
		err = serve(os.Args[2:])
	case "user":
		err = userCommand(os.Args[2:])
	case "diagnostic":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		err = diagnosticCommand(ctx, os.Args[2:], os.Stdout, os.Stderr)
		if errors.Is(err, flag.ErrHelp) {
			return
		}
	default:
		usage()
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		log.Fatal(err)
	}
}
func usage() {
	fmt.Fprintln(os.Stderr, "usage: dccd backup <create|restore> [options] | dccd --version | dccd serve [--config file] [--log-feedback] | dccd user <bootstrap|add|list|enable|disable|role|passwd> [options] | dccd diagnostic extended-accessory [options]")
}
func loadServeConfig(args []string) (config.Config, error) {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	cfgPath := fs.String("config", "", "JSON configuration file")
	logFeedback := fs.Bool("log-feedback", false, "log station feedback events to stdout")
	if err := fs.Parse(args); err != nil {
		return config.Config{}, err
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return config.Config{}, err
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "log-feedback" {
			cfg.Diagnostics.LogFeedback = *logFeedback
		}
	})
	return cfg, nil
}

func serve(args []string) (result error) {
	cfg, err := loadServeConfig(args)
	if err != nil {
		return err
	}
	var fileLog *logfile.Writer
	var sink io.Writer = os.Stderr
	if cfg.Logging.File != "" {
		fileLog, err = logfile.Open(cfg.Logging.File)
		if err != nil {
			return fmt.Errorf("open diagnostic log: %w", err)
		}
		sink = fileLog
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(cfg.Logging.Level)); err != nil {
		if fileLog != nil {
			_ = fileLog.Close()
		}
		return err
	}
	diagnosticLog := observability.NewDiagnosticLog(sink, cfg.Logging.Format, level)
	logger := diagnosticLog.Logger
	stage := "database_lock"
	defer func() {
		if result != nil {
			logger.Error("server failed", "component", "server", "operation", stage, "phase", "result", "result", "error", "reason", "startup_or_shutdown_failed")
			result = fmt.Errorf("server failed during %s", stage)
		}
		drain, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		drained := diagnosticLog.Close(drain) == nil
		dropped, failed := diagnosticLog.Stats()
		if dropped != 0 || failed != 0 || !drained {
			fmt.Fprintf(os.Stderr, "diagnostic logs: dropped=%d write_errors=%d drained=%t\n", dropped, failed, drained)
		}
		if fileLog != nil && drained {
			_ = fileLog.Close()
		}
	}()
	releaseDatabase, err := instance.Lock(cfg.Database.Path)
	if err != nil {
		return err
	}
	defer releaseDatabase()
	stage = "database_open"
	db, err := store.OpenWithJournalMode(cfg.Database.Path, cfg.Database.JournalMode)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetLogger(logger)
	var metrics *observability.Metrics
	if cfg.Diagnostics.Enabled && cfg.Diagnostics.Metrics {
		metrics = observability.New(cfg.Database.Path)
		db.SetMetrics(metrics)
		metrics.RegisterDiagnosticLog(diagnosticLog, "server")
	}
	if cfg.SeedDemo {
		if err := db.SeedDemo(context.Background()); err != nil {
			return err
		}
	}
	clk := clock.Real{}
	bus := events.New()
	bus.SetMetrics(metrics)
	userSvc := service.NewUserService(db, clk)
	authSvc := service.NewAuthService(db, userSvc, clk, cfg.Security.AccessTokenTTL, cfg.Security.RefreshTokenTTL)
	stage = "station_connect"
	authSvc.SetLogger(logger)
	authSvc.SetMetrics(metrics)
	st, sim, err := buildStation(cfg)
	if err != nil {
		return err
	}
	if err := st.Connect(context.Background()); err != nil {
		return err
	}
	defer st.Close()
	railway := service.NewRailwayService(db, st, bus, cfg.Turnout.ConfirmationTimeout)
	if cfg.Station.DCCEXTurnoutMode == station.AccessoryControlDeclared {
		if err := railway.ConfigureDCCEXTurnouts(cfg.Station.DCCEXTurnoutIdentity); err != nil {
			return err
		}
	}
	railway.SetLogger(logger)
	if cfg.Diagnostics.LogFeedback {
		feedbackLogger := logger
		if fileLog == nil {
			feedbackLog := observability.NewDiagnosticLog(os.Stdout, cfg.Logging.Format, level)
			feedbackLogger = feedbackLog.Logger
			metrics.RegisterDiagnosticLog(feedbackLog, "feedback")
			defer func() {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				drained := feedbackLog.Close(ctx) == nil
				dropped, failed := feedbackLog.Stats()
				if dropped != 0 || failed != 0 || !drained {
					fmt.Fprintf(os.Stderr, "feedback logs: dropped=%d write_errors=%d drained=%t\n", dropped, failed, drained)
				}
			}()
		}
		railway.SetFeedbackLogger(feedbackLogger)
	}
	control := service.NewControlService(db, st, bus, clk, cfg.Control.LeaseTTL, cfg.Control.StopGrace, cfg.Control.MonitorPeriod)
	control.SetLogger(logger)
	control.SetSafetyDispatchBudget(cfg.Signalling.SafetyDispatchBudget)
	control.SetOccupancyProvider(railway.OccupancyService(), feedbackProviderID(st.Capabilities().Driver))
	signals := service.NewSignalService(db, st, bus, railway.OccupancyService())
	signals.SetLogger(logger)
	signals.SetMetrics(metrics)
	if err := signals.SetRefreshInterval(cfg.Signalling.RefreshInterval); err != nil {
		return err
	}
	if err := signals.SetOpeningDelay(cfg.Signalling.OpeningDelay); err != nil {
		return err
	}
	if err := signals.SetResyncInterval(cfg.Signalling.ResyncInterval); err != nil {
		return err
	}
	control.SetSignalService(signals)
	railway.SetSignalService(signals)
	routes := service.NewRouteService(db, railway, bus)
	routes.SetLogger(logger)
	railway.SetMetrics(metrics)
	control.SetMetrics(metrics)
	routes.SetMetrics(metrics)
	transferSvc := transfer.New(db, bus, clk)
	transferSvc.SetSignalService(signals)
	runCtx, runCancel := context.WithCancel(context.Background())
	defer runCancel()
	railway.StartFeedback(runCtx)
	control.Start()
	defer control.Close()
	if err := signals.Start(runCtx); err != nil {
		return err
	}
	defer signals.Close()
	api := httpapi.New(authSvc, control, railway, routes, transferSvc, db, bus, st, sim, cfg.TestAPI, metrics)
	api.SetLogger(logger)
	api.SetSignalService(signals)
	metrics.RegisterManagementReadiness(api.ManagementReadySnapshot)
	httpServer := &http.Server{Addr: cfg.HTTP.Listen, Handler: api.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second}
	var diagnosticsServer *http.Server
	if cfg.Diagnostics.Enabled {
		diagnosticsServer = &http.Server{
			Addr:              cfg.Diagnostics.Listen,
			Handler:           observability.DiagnosticHandler(metrics, cfg.Diagnostics.Metrics, cfg.Diagnostics.Pprof),
			ReadHeaderTimeout: 5 * time.Second,
		}
	}
	stage = "admin_start"
	adminServer := adminapi.NewServer(cfg.Admin.Socket, os.FileMode(cfg.Admin.Mode), userSvc)
	adminServer.SetLogger(logger.With("interface", "admin"))
	if err := adminServer.Start(); err != nil {
		return err
	}
	defer adminServer.Close(context.Background())
	stage = "serve_http"
	errCh := make(chan error, 2)
	go func() {
		logger.Info("public API listening", "component", "api", "operation", "listen", "phase", "requested", "result", "pending")
		if (cfg.HTTP.TLSCert == "") != (cfg.HTTP.TLSKey == "") {
			errCh <- errors.New("http.tlsCert and http.tlsKey must be configured together")
			return
		}
		if cfg.HTTP.TLSCert != "" {
			errCh <- httpServer.ListenAndServeTLS(cfg.HTTP.TLSCert, cfg.HTTP.TLSKey)
			return
		}
		errCh <- httpServer.ListenAndServe()
	}()
	if diagnosticsServer != nil {
		go func() {
			logger.Info("diagnostics listening", "component", "diagnostics", "operation", "listen", "phase", "requested", "result", "pending")
			errCh <- diagnosticsServer.ListenAndServe()
		}()
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sig)
	var serveErr error
shutdown:
	for {
		select {
		case received := <-sig:
			if received == syscall.SIGHUP {
				if fileLog != nil {
					if err := fileLog.Reopen(); err != nil {
						logger.Error("reopen logs failed", "component", "logging", "operation", "reopen", "phase", "result", "result", "error")
					} else {
						logger.Info("log file reopened", "component", "logging", "operation", "reopen", "phase", "result", "result", "success")
					}
				}
				continue
			}
			logger.Info("shutdown requested", "component", "server", "operation", "shutdown", "phase", "requested", "result", "pending", "signal", received.String())
			break shutdown
		case err := <-errCh:
			if !errors.Is(err, http.ErrServerClosed) {
				serveErr = err
			}
			break shutdown
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	api.SetShuttingDown()
	shutdownErr := httpServer.Shutdown(ctx)
	if diagnosticsServer != nil {
		shutdownErr = errors.Join(shutdownErr, diagnosticsServer.Shutdown(ctx))
	}
	return errors.Join(serveErr, shutdownErr)
}

func feedbackProviderID(driver string) string {
	switch driver {
	case "z21":
		return "z21-rbus"
	case "dccex":
		return "dccex"
	case "simulator":
		return "simulator"
	default:
		return ""
	}
}
func buildStation(cfg config.Config) (station.CommandStation, *simulator.Simulator, error) {
	if cfg.Station.DCCEXTurnoutMode == station.AccessoryControlDeclared && cfg.Station.Driver != "dccex" {
		return nil, nil, errors.New("station.dccexTurnoutMode declared requires station.driver dccex")
	}
	switch cfg.Station.Driver {
	case "simulator":
		s := simulator.New()
		return s, s, nil
	case "dccex":
		addr := cfg.Station.Address
		if cfg.Station.Port > 0 {
			addr = fmt.Sprintf("%s:%d", addr, cfg.Station.Port)
		}
		driver, err := dccex.NewTCPWithTurnoutMode(addr, cfg.Station.OfflineAfter, cfg.Station.DCCEXTurnoutMode)
		return driver, nil, err
	case "z21":
		addr := cfg.Station.Address
		port := cfg.Station.Port
		if port == 0 {
			port = 21105
		}
		return z21.New(fmt.Sprintf("%s:%d", addr, port), cfg.Station.OfflineAfter, cfg.Station.AccessoryPulse), nil, nil
	default:
		return nil, nil, fmt.Errorf("unknown station driver %q", cfg.Station.Driver)
	}
}
func userCommand(args []string) error {
	if len(args) < 1 {
		return errors.New("missing user subcommand")
	}
	sub := args[0]
	fs := flag.NewFlagSet("user "+sub, flag.ContinueOnError)
	socket := fs.String("socket", "/tmp/dccd-admin.sock", "administration socket")
	username := fs.String("username", "", "username")
	display := fs.String("display-name", "", "display name")
	roleText := fs.String("role", "driver", "role")
	mustChange := fs.Bool("must-change", false, "force password change")
	passwordStdin := fs.Bool("password-stdin", false, "read one password line from stdin without confirmation")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	client := adminapi.NewClient(*socket)
	ctx := context.Background()
	switch sub {
	case "bootstrap", "add":
		if *username == "" {
			return errors.New("--username is required")
		}
		var password string
		var err error
		if *passwordStdin {
			password, err = readPasswordLine()
		} else {
			password, err = readPassword("Password: ")
			if err == nil {
				var confirm string
				confirm, err = readPassword("Confirm password: ")
				if err == nil && password != confirm {
					err = errors.New("passwords do not match")
				}
			}
		}
		if err != nil {
			return err
		}
		u, err := client.CreateUser(ctx, *username, *display, password, model.Role(*roleText), *mustChange, sub == "bootstrap")
		if err != nil {
			return err
		}
		fmt.Printf("created %s (%s)\n", u.Username, u.Role)
		return nil
	case "list":
		users, err := client.ListUsers(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("%-20s %-15s %-8s %s\n", "USERNAME", "ROLE", "ENABLED", "DISPLAY NAME")
		for _, u := range users {
			fmt.Printf("%-20s %-15s %-8v %s\n", u.Username, u.Role, u.Enabled, u.DisplayName)
		}
		return nil
	case "enable", "disable":
		if *username == "" {
			return errors.New("--username is required")
		}
		return client.SetEnabled(ctx, *username, sub == "enable")
	case "role":
		if *username == "" {
			return errors.New("--username is required")
		}
		return client.SetRole(ctx, *username, model.Role(*roleText))
	case "passwd":
		if *username == "" {
			return errors.New("--username is required")
		}
		var password string
		var err error
		if *passwordStdin {
			password, err = readPasswordLine()
		} else {
			password, err = readPassword("New password: ")
		}
		if err != nil {
			return err
		}
		return client.SetPassword(ctx, *username, password, *mustChange)
	default:
		return fmt.Errorf("unknown user subcommand %q", sub)
	}
}
func readPasswordLine() (string, error) {
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.TrimSpace(line), err
}

func readPassword(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	_ = exec.Command("stty", "-echo").Run()
	defer func() { _ = exec.Command("stty", "echo").Run(); fmt.Fprintln(os.Stderr) }()
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.TrimSpace(line), err
}
