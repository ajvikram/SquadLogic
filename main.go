package main

// Allow certificates with negative serial numbers (corporate proxy MITM certs).
// This is required for Go 1.23+ which rejects them even with InsecureSkipVerify.
//go:debug x509negativeserial=1

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/squadlogic/squadlogic/internal/cli"
	"github.com/squadlogic/squadlogic/internal/server"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

// init sets GODEBUG before any TLS connections are made.
// The //go:debug directive sets the binary default, but the env var ensures
// the setting is picked up regardless of Go version or build mode.
func init() {
	gd := os.Getenv("GODEBUG")
	if !strings.Contains(gd, "x509negativeserial") {
		if gd != "" {
			gd += ","
		}
		gd += "x509negativeserial=1"
		os.Setenv("GODEBUG", gd)
	}
}

func main() {
	// Proxy settings are applied from config after initialization.
	// Set HTTPS_PROXY/HTTP_PROXY env vars if already defined by the user or OS.
	// Do NOT hardcode proxy URLs — users configure proxy in Settings → Proxy.

	// Parse mode flags
	cliMode := flag.Bool("cli", false, "Run in CLI mode (headless)")
	serverMode := flag.Bool("server", false, "Run in server mode (REST API)")
	serverPort := flag.Int("port", 9090, "Server port (server mode)")
	flag.Parse()

	app := NewApp()

	switch {
	case *cliMode:
		runCLI(app, flag.Args())
	case *serverMode:
		runServer(app, *serverPort)
	default:
		runDesktop(app)
	}
}

func runDesktop(app *App) {
	err := wails.Run(&options.App{
		Title:     "SquadLogic",
		Width:     1440,
		Height:    900,
		MinWidth:  1024,
		MinHeight: 768,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 15, G: 23, B: 42, A: 1},
		OnStartup:        app.startup,
		Bind: []interface{}{
			app,
		},
		Mac: &mac.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			DisableWindowIcon:    false,
		},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}

func runCLI(app *App, args []string) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	app.StartupHeadless(ctx)
	log.Println("[cli] SquadLogic CLI mode started")

	runner := cli.NewRunner(app)
	if err := runner.Run(ctx, args); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func runServer(app *App, port int) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	app.StartupHeadless(ctx)
	log.Printf("[server] SquadLogic server mode on port %d", port)

	api := server.NewAPI(app, port)

	// Graceful shutdown on signal
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		if err := api.Start(); err != nil {
			log.Printf("[server] Server stopped: %v", err)
		}
	}()

	sig := <-sigCh
	log.Printf("[server] Received %v, shutting down...", sig)
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10e9)
	defer shutdownCancel()
	if err := api.Shutdown(shutdownCtx); err != nil {
		log.Printf("[server] Shutdown error: %v", err)
	}
}
