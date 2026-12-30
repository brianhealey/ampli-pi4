// Command amplipi is the AmpliPi multi-zone audio system daemon.
// Run with --mock to use simulated hardware (no I2C device required).
package main

import (
	"context"
	"embed"
	"flag"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/micro-nova/amplipi-go/internal/api"
	"github.com/micro-nova/amplipi-go/internal/auth"
	"github.com/micro-nova/amplipi-go/internal/config"
	"github.com/micro-nova/amplipi-go/internal/controller"
	"github.com/micro-nova/amplipi-go/internal/events"
	"github.com/micro-nova/amplipi-go/internal/hardware"
	"github.com/micro-nova/amplipi-go/internal/logs"
	"github.com/micro-nova/amplipi-go/internal/maintenance"
	"github.com/micro-nova/amplipi-go/internal/models"
	"github.com/micro-nova/amplipi-go/internal/streams"
	"github.com/micro-nova/amplipi-go/internal/system"
	"github.com/micro-nova/amplipi-go/internal/zeroconf"
)

//go:embed all:static
var webFiles embed.FS

// spaHandler serves static files with SPA fallback:
// if a file exists, serve it; otherwise serve index.html for client-side routing.
func spaHandler(fsys fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(fsys))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		// Try to open the file
		f, err := fsys.Open(strings.TrimPrefix(path, "/"))
		if err == nil {
			// File exists, check if it's a directory
			stat, err := f.Stat()
			f.Close()
			if err == nil && !stat.IsDir() {
				// File exists and is not a directory - serve it
				fileServer.ServeHTTP(w, r)
				return
			}
		}

		// File doesn't exist or is a directory - serve index.html for SPA routing
		r.URL.Path = "/"
		fileServer.ServeHTTP(w, r)
	})
}

func main() {
	var (
		mock     = flag.Bool("mock", false, "use mock hardware driver (no I2C device required)")
		addr     = flag.String("addr", ":80", "HTTP listen address")
		cfgDir   = flag.String("config-dir", "", "config directory (default: ~/.config/amplipi)")
		debug    = flag.Bool("debug", false, "enable debug logging")
		unitName = flag.String("systemd-unit", "amplipi.service", "systemd unit to read service logs from")
	)
	flag.Parse()

	// Configure logging. Records go to stderr as usual and are additionally
	// mirrored into a ring buffer so the debug log screen can read the
	// daemon's own log without depending on systemd.
	logLevel := slog.LevelInfo
	if *debug {
		logLevel = slog.LevelDebug
	}
	logBuffer := logs.NewRingBuffer(logs.DefaultBufferSize)
	stderrHandler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: logLevel})
	slog.SetDefault(slog.New(logs.NewHandler(stderrHandler, logBuffer)))

	// Resolve config directory
	if *cfgDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			slog.Error("cannot determine home directory", "err", err)
			os.Exit(1)
		}
		*cfgDir = filepath.Join(home, ".config", "amplipi")
	}
	if err := os.MkdirAll(*cfgDir, 0755); err != nil {
		slog.Error("cannot create config directory", "path", *cfgDir, "err", err)
		os.Exit(1)
	}

	// Graceful shutdown context
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	// Hardware driver
	var hw hardware.Driver
	if *mock {
		slog.Info("using mock hardware driver")
		hw = hardware.NewMock()
	} else {
		slog.Info("using real I2C hardware driver")
		hw = hardware.NewI2C()
	}
	if err := hw.Init(ctx); err != nil {
		if !*mock {
			slog.Error("hardware initialization failed", "err", err)
			os.Exit(1)
		}
	}

	// Hardware profile detection
	profile, err := hardware.Detect(ctx, hw)
	if err != nil {
		slog.Warn("hardware detection failed, using mock defaults", "err", err)
		profile = hardware.MockProfile()
		if !*mock {
			// The mock profile claims a DAC on every source. On a real unit the
			// DACs that actually exist decide where digital streams can play.
			profile.USBDAC = hardware.DetectUSBDAC()
			profile.AvailablePhysicalOutputs = hardware.PhysicalOutputs(profile.USBDAC)
			profile.EQBinary = hardware.DetectEQBinary()
		}
	}
	slog.Info("hardware profile",
		"units", len(profile.Units),
		"zones", profile.TotalZones,
		"sources", profile.TotalSources,
		"fan_mode", profile.FanMode,
		"display", profile.Display,
		"firmware", profile.FirmwareVersion,
		"digital_sources", profile.DigitalSources(),
	)
	slog.Info("stream capabilities", "available", profile.AvailableStreamTypes())
	slog.Info("per-source EQ", "available", profile.EQAvailable(), "camilladsp", profile.EQBinary)

	// Config store
	store := config.NewJSONStore(*cfgDir)

	// Event bus
	bus := events.NewBus()

	// Stream manager
	// configDir for streams is ~/.config/amplipi/srcs/
	streamsConfigDir := filepath.Join(*cfgDir, "srcs")
	if err := os.MkdirAll(streamsConfigDir, 0755); err != nil {
		slog.Error("cannot create streams config directory", "path", streamsConfigDir, "err", err)
		os.Exit(1)
	}

	// Configure physical outputs availability from hardware profile
	streams.SetAvailablePhysicalOutputs(profile.AvailablePhysicalOutputs)
	if d := profile.USBDAC; d != nil {
		if err := streams.SetUSBDAC(d.CardID, !d.Onboard); err != nil {
			slog.Error("cannot select the USB sound card", "card", d.CardID, "err", err)
		}
	}

	// ctrlRef is used by the stream metadata callback to forward updates.
	// It is set after controller creation; streams start during it, so reports
	// made before then are picked up by RefreshStreamInfo below.
	var ctrlRef atomic.Pointer[controller.Controller]
	streamMgr := streams.NewManager(streamsConfigDir, func(id int, info models.StreamInfo) {
		if c := ctrlRef.Load(); c != nil {
			c.UpdateStreamInfo(id, info)
		}
	})

	// Per-source EQ bridges run CamillaDSP when it is installed.
	if profile.EQAvailable() {
		streamMgr.SetEQBinary(profile.EQBinary)
	}

	// Controller
	ctrl, err := controller.New(hw, profile, store, bus, streamMgr)
	if err != nil {
		slog.Error("controller initialization failed", "err", err)
		os.Exit(1)
	}
	ctrlRef.Store(ctrl)
	ctrl.RefreshStreamInfo()

	// Auth service
	authSvc, err := auth.NewService(*cfgDir)
	if err != nil {
		slog.Error("auth service initialization failed", "err", err)
		os.Exit(1)
	}
	defer authSvc.Close()

	// WaitGroup for tracking background goroutines
	var wg sync.WaitGroup

	// Maintenance goroutines (online check, release check, config backups)
	maint := maintenance.New(*cfgDir,
		func(online bool) {
			slog.Info("online status changed", "online", online)
		},
		func(release string) {
			slog.Info("new release available", "version", release)
		},
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		maint.Start(ctx)
	}()

	// Zeroconf mDNS registration
	hostname, _ := os.Hostname()
	port := 80
	if parts := strings.SplitN(*addr, ":", 2); len(parts) == 2 && parts[1] != "" {
		if p, err := strconv.Atoi(parts[1]); err == nil {
			port = p
		}
	}
	zc := zeroconf.New(hostname, port)
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := zc.Start(ctx); err != nil {
			slog.Warn("zeroconf failed", "err", err)
		}
	}()

	// Background goroutines
	wg.Add(1)
	go func() {
		defer wg.Done()
		hardware.RunPiTempSender(ctx, hw)
	}()

	// Diagnostics: device telemetry and log readers for the about/debug pages.
	// Prime the collector so the first CPU reading is a real delta, not 0%.
	statsCollector := system.NewCollector(*cfgDir)
	statsCollector.Prime()
	logService := logs.NewService(logBuffer, *unitName)

	// HTTP server
	router := api.NewRouterWithOptions(api.Options{
		Controller: ctrl,
		Auth:       authSvc,
		Bus:        bus,
		ConfigDir:  *cfgDir,
		System:     statsCollector,
		Logs:       logService,
	})

	// Add web UI static file handler with SPA fallback
	webFS, err := fs.Sub(webFiles, "static")
	if err != nil {
		slog.Error("failed to load web files", "err", err)
		os.Exit(1)
	}
	router.(*chi.Mux).Handle("/*", spaHandler(webFS))

	srv := &http.Server{
		Addr:         *addr,
		Handler:      router,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 0, // 0 = no timeout (needed for SSE)
		IdleTimeout:  120 * time.Second,
	}

	go func() {
		slog.Info("AmpliPi listening", "addr", *addr, "mock", *mock, "config", *cfgDir)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server error", "err", err)
		}
	}()

	// Wait for shutdown signal
	<-ctx.Done()
	slog.Info("shutting down...")

	// Shutdown stream manager
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutCancel()
	if err := streamMgr.Shutdown(shutCtx); err != nil {
		slog.Warn("stream manager shutdown error", "err", err)
	}

	// Flush pending config writes
	if err := store.Flush(); err != nil {
		slog.Warn("failed to flush config", "err", err)
	}

	// Graceful HTTP shutdown
	if err := srv.Shutdown(shutCtx); err != nil {
		slog.Warn("server shutdown error", "err", err)
	}

	// Wait for background goroutines with timeout
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		slog.Info("all background tasks completed")
	case <-time.After(5 * time.Second):
		slog.Warn("timeout waiting for background tasks")
	}

	slog.Info("shutdown complete")
}
