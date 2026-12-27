// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime"
	"time"

	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func init() {
	if runtime.GOARCH == "mipsle" && os.Getenv("GODEBUG") == "" {
		_ = os.Setenv("GODEBUG", "asyncpreemptoff=1")
	}
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		sysctxDebug string
		logPath     string
		debugMode   bool
		showVersion bool
	)

	fs := flag.NewFlagSet("amnis", flag.ContinueOnError)
	fs.StringVar(&sysctxDebug, "sysctx-debug", "", "Save system context to JSON file")
	fs.StringVar(&sysctxDebug, "sd", "", "Alias for --sysctx-debug")
	fs.StringVar(&logPath, "log-file", "", "Write logs to a persistent file")
	fs.StringVar(&logPath, "l", "", "Alias for --log-file")
	fs.BoolVar(&debugMode, "debug", false, "Enable debug logging")
	fs.BoolVar(&debugMode, "d", false, "Alias for --debug")
	fs.BoolVar(&showVersion, "version", false, "Print version information")
	fs.BoolVar(&showVersion, "v", false, "Alias for --version")
	fs.Usage = printUsage

	if err := fs.Parse(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	cmdArgs := fs.Args()
	if showVersion || (len(cmdArgs) > 0 && cmdArgs[0] == "version") {
		renderVersion()
		return nil
	}
	if len(cmdArgs) == 0 {
		printUsage()
		return errors.New("missing command")
	}

	ctx, cancel := commandContext(cmdArgs)
	if cancel != nil {
		defer cancel()
	}

	l, cleanupLogs := initLoggers(cmdArgs, logPath, debugMode)
	defer cleanupLogs()

	ctx = logger.WithTrace(ctx)
	traceID := logger.FromTrace(ctx)
	l = l.WithComponent("core").With(slog.String(logger.KeyTraceID, traceID))
	ctx = logger.ToContext(ctx, l)

	app := newApp(l, sysctxDebug)
	return dispatchCommand(ctx, cmdArgs, app)
}

func commandContext(cmdArgs []string) (context.Context, context.CancelFunc) {
	switch cmdArgs[0] {
	case "start", "setup", "status":
		return context.Background(), nil
	case "update":
		return context.WithTimeout(context.Background(), 5*time.Minute)
	default:
		return context.WithTimeout(context.Background(), 60*time.Second)
	}
}

func initLoggers(cmdArgs []string, logPath string, debugMode bool) (l *logger.Logger, cleanup func()) {
	var fileWriter, queryWriter io.Writer
	var sysLogFile, queryLogFile *logger.RotatingWriter
	var err error

	if logPath != "" {
		sysLogFile, err = logger.NewRotatingFile(logPath, logger.DefaultMaxLogBytes)
		if err == nil {
			fileWriter = sysLogFile
		}
		queryLogFile, err = logger.NewRotatingFile(platform.DefaultPaths().QueryLogFile, logger.DefaultMaxLogBytes)
		if err == nil {
			queryWriter = queryLogFile
		}
	}

	if isDaemonCommand(cmdArgs) {
		l = logger.NewWithQueryFile(debugMode, fileWriter, queryWriter)
	} else {
		l = logger.NewTUI(debugMode, fileWriter, queryWriter)
	}

	cleanup = func() {
		if sysLogFile != nil {
			_ = sysLogFile.Close()
		}
		if queryLogFile != nil {
			_ = queryLogFile.Close()
		}
	}
	return l, cleanup
}

func dispatchCommand(ctx context.Context, cmdArgs []string, app *App) error {
	switch cmdArgs[0] {
	case "probe":
		if !hasFlag(cmdArgs[1:], "-h", "--help") {
			app.ensureSysCtx(ctx)
		}
		cfg, _ := app.config()
		return runProbe(ctx, cmdArgs[1:], cfg, app.netstack(), app.astGuard(), app.log)
	case "devices":
		cfg, mgr := app.config()
		return runDevices(ctx, cmdArgs[1:], cfg, mgr, app.rci(), app.netstack(), app.log)
	case "webui":
		cfg, mgr := app.config()
		return runWebUI(ctx, cmdArgs[1:], cfg, mgr, app.log)
	case "setup":
		if !hasFlag(cmdArgs[1:], "-h", "--help") {
			app.ensureSysCtx(ctx)
		}
		_, mgr := app.config()
		return runSetup(ctx, app.rci(), app.vpnStoreInstance(), mgr, app.log, cmdArgs[1:])
	case "vpn":
		cfg, mgr := app.config()
		return runVPN(ctx, cmdArgs[1:], cfg, mgr, app.vpnStoreInstance(), app.rci())
	case "ulm":
		cfg, mgr := app.config()
		return runULM(ctx, cmdArgs[1:], cfg, mgr, app.astGuard(), app.log)
	case "dns":
		cfg, mgr := app.config()
		return runDNS(cmdArgs[1:], cfg, mgr)
	case "route":
		cfg, mgr := app.config()
		return runRoute(cmdArgs[1:], cfg, mgr)
	case "service":
		_, mgr := app.config()
		return runService(ctx, cmdArgs[1:], mgr, app.log)
	case "help":
		printUsage()
		return nil
	case "logs":
		return renderServiceLogs(cmdArgs[1:])
	case "stop", "restart", "pause", "resume":
		_, mgr := app.config()
		return runService(ctx, cmdArgs, mgr, app.log)
	case "uninstall":
		_, mgr := app.config()
		return runUninstall(ctx, cmdArgs[1:], mgr, app.log)
	case "collect":
		return runCollect(ctx, app.log, cmdArgs[1:]...)
	case "start":
		app.registerNativeTunnelResolver()
		return runStartCommand(ctx, cmdArgs[1:], app)
	case "status":
		if !hasFlag(cmdArgs[1:], "-h", "--help") {
			app.ensureSysCtx(ctx)
			app.registerNativeTunnelResolver()
		}
		cfg, _ := app.config()
		return runStatusCmd(ctx, cfg, cmdArgs[1:])
	case "doctor":
		if !hasFlag(cmdArgs[1:], "-h", "--help") {
			app.registerNativeTunnelResolver()
		}
		cfg, _ := app.config()
		return runDoctor(ctx, cfg, cmdArgs[1:], os.Stdout)
	case "update":
		return runUpdate(ctx, cmdArgs[1:], app.log)
	default:
		return fmt.Errorf("unknown command: %s (run 'amnis --help' for usage)", cmdArgs[0])
	}
}

func renderVersion() {
	fmt.Printf("amnis %s (commit %s, built %s, %s/%s)\n", version, commit, date, runtime.GOOS, runtime.GOARCH)
	fmt.Printf("License: %s · Source: %s\n", platform.LicenseName, platform.SourceURL)
}

func printUsage() {
	fmt.Println("Amnis - Policy-Based AmneziaWG 3.1+ & DNS Micro-Proxy for Keenetic")
	fmt.Println("Usage: amnis [global options] <command> [options]")
	fmt.Println("\nGlobal Options:")
	fmt.Println("  -sd, --sysctx-debug <file>   Save system context to JSON file")
	fmt.Println("  -l,  --log-file <file>       Write logs to a persistent file")
	fmt.Println("  -d,  --debug                 Enable debug logging")
	fmt.Println("  -v,  --version               Print version information")
	fmt.Println("\nSetup & Service:")
	fmt.Println("  setup [--cli|--webui|--preset f]    Interactive or headless setup")
	fmt.Println("  status [-w|--watch] [--json]        Live router, tunnel & DNS report")
	fmt.Println("  doctor [--json]                     5-stage live self-diagnostics")
	fmt.Println("  stop | restart | pause | resume     Control background init service")
	fmt.Println("  service <action>                    Manage S96amnis init service")
	fmt.Println("  logs [-q|--queries] [-r|--resources] Tail daemon or DNS query logs")
	fmt.Println("  start [--foreground]                Start background daemon (or -f)")
	fmt.Println("  update [--check] [--version vX.Y.Z] Fail-closed SHA-256 OTA upgrade")
	fmt.Println("  uninstall [--full] [--yes]          Remove Amnis from the router")
	fmt.Println("\nVPN, Lists, Devices & WebUI:")
	fmt.Println("  vpn <list|add|set|apply|del|relay>  Manage AWG 3.1+ & Cascade Relay")
	fmt.Println("  ulm <catalog|list|add-list|sync|..> Manage unlock lists & OTA feed")
	fmt.Println("  devices <list|set|reset> [--json]   Per-device MAC policies")
	fmt.Println("  dns <list|add|del> [--json]         Manage trusted DoH upstreams")
	fmt.Println("  route <list|add|del> [--json]       Manage site-to-site RFC1918 subnet routes")
	fmt.Println("  webui <status|enable|disable|passwd> Manage opt-in LAN WebUI")
	fmt.Println("\nDiagnostics:")
	fmt.Println("  probe [--trace domain] [--json]     Router inventory or domain trace")
	fmt.Println("  collect [-o archive.tar.gz]         Generate sanitized diag bundle")
	fmt.Println("  version | help                      Show version or this help")
}

func statusEmoji(supported bool) string {
	if supported {
		return "YES [OK]"
	}
	return "NO  [MISSING]"
}
