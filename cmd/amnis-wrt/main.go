// Copyright (c) 2026 Amnis Project
// SPDX-License-Identifier: AGPL-3.0-only

// Command amnis-wrt is the OpenWrt 23.05/24.10/25.12+ (fw4/nftables + procd) target binary
// for Amnis Policy-Based AmneziaWG 3.1+ & DNS Micro-Proxy.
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

	"github.com/AmnisProject/amnis/internal/cli"
	"github.com/AmnisProject/amnis/internal/core/platform"
	"github.com/AmnisProject/amnis/internal/platform/logger"
)

// Build metadata injected by GoReleaser -ldflags.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func init() {
	platform.SetDefaultPaths(platform.OpenWrtPaths())
	if runtime.GOARCH == "mipsle" && os.Getenv("GODEBUG") == "" {
		_ = os.Setenv("GODEBUG", "asyncpreemptoff=1")
	}
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run(rawArgs []string) error {
	var (
		logPath     string
		debugMode   bool
		showVersion bool
	)

	fs := flag.NewFlagSet("amnis", flag.ContinueOnError)
	fs.StringVar(&logPath, "log-file", "", "Write logs to a persistent file")
	fs.StringVar(&logPath, "l", "", "Alias for --log-file")
	fs.BoolVar(&debugMode, "debug", false, "Enable debug logging")
	fs.BoolVar(&debugMode, "d", false, "Alias for --debug")
	fs.BoolVar(&showVersion, "version", false, "Print version information")
	fs.BoolVar(&showVersion, "v", false, "Alias for --version")
	fs.Usage = printUsage

	if err := fs.Parse(rawArgs); err != nil {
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

	app := newApp(l)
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
	reload := func() { restartIfDaemonRunning(ctx, app) }
	switch cmdArgs[0] {
	case "start":
		return runStartCommand(ctx, cmdArgs[1:], app)
	case "setup":
		return runSetup(ctx, cmdArgs[1:], app)
	case "service":
		return runService(ctx, cmdArgs[1:], app)
	case "stop", "restart", "reload", "pause", "resume":
		return runService(ctx, cmdArgs, app)
	case "uninstall":
		return runUninstall(ctx, cmdArgs[1:], app)
	case "logs":
		return cli.RenderServiceLogs(cmdArgs[1:])
	case "status":
		return runStatus(ctx, cmdArgs[1:], app)
	case "doctor":
		cfg, _ := app.config()
		return cli.RunDoctor(ctx, cfg, cli.ResolvePIDFile(), cmdArgs[1:], os.Stdout)
	case "probe":
		return runProbe(ctx, cmdArgs[1:], app)
	case "collect":
		return cli.RunCollect(ctx, app.log, cmdArgs[1:]...)
	case "update":
		return cli.RunUpdate(ctx, cmdArgs[1:], app.log, &cli.UpdateOptions{
			CurrentVersion: version,
			ArchivePrefix:  "amnis-wrt",
			ChecksumName:   "checksums-openwrt.txt",
			RestartService: func(rCtx context.Context) error {
				return app.procdService().Restart(rCtx)
			},
		})
	case "vpn":
		cfg, mgr := app.config()
		return cli.RunVPNUserspace(ctx, cmdArgs[1:], cfg, mgr, app.vpnStoreInstance(), app.log, reload)
	case "ulm":
		cfg, mgr := app.config()
		return cli.RunULM(ctx, cmdArgs[1:], cfg, mgr, app.astGuard(), app.log, cli.ULMOptions{OnReload: reload})
	case "dns":
		cfg, mgr := app.config()
		return cli.RunDNS(cmdArgs[1:], cfg, mgr, reload)
	case "route":
		cfg, mgr := app.config()
		return cli.RunRoute(cmdArgs[1:], cfg, mgr, nil, reload)
	case "devices":
		cfg, mgr := app.config()
		return cli.RunDevices(ctx, cmdArgs[1:], cfg, mgr, app.hostDiscovery(), app.netstack(), cli.ResolvePIDFile(), app.log)
	case "webui":
		cfg, mgr := app.config()
		return cli.RunWebUI(cmdArgs[1:], cfg, mgr, reload)
	case "help":
		printUsage()
		return nil
	default:
		return fmt.Errorf("unknown command: %s (run 'amnis --help' for usage)", cmdArgs[0])
	}
}

func renderVersion() {
	fmt.Printf("amnis-wrt %s (commit %s, built %s, %s/%s, openwrt/fw4)\n",
		version, commit, date, runtime.GOOS, runtime.GOARCH)
	fmt.Printf("License: %s · Source: %s\n", platform.LicenseName, platform.SourceURL)
}

func printUsage() {
	fmt.Println("Amnis - Policy-Based AmneziaWG 3.1+ & DNS Micro-Proxy for OpenWrt (fw4/nftables)")
	fmt.Println("Usage: amnis [global options] <command> [options]")
	fmt.Println("\nGlobal Options:")
	fmt.Println("  -l, --log-file <file>       Write logs to a persistent file")
	fmt.Println("  -d, --debug                 Enable debug logging")
	fmt.Println("  -v, --version               Print version information")
	fmt.Println("\nSetup & Service:")
	fmt.Println("  setup [--webui|--preset f]  WebUI setup link or headless JSON preset")
	fmt.Println("  status [--json]             Live router, nftables, tunnel & DNS report")
	fmt.Println("  doctor [--json]             5-stage live OpenWrt self-diagnostics")
	fmt.Println("  start [--foreground]        Start procd service or foreground daemon")
	fmt.Println("  stop | restart | pause | resume  Control /etc/init.d/amnis procd service")
	fmt.Println("  service <action>            Manage /etc/init.d/amnis init service")
	fmt.Println("  logs [-q] [-r] [-n N]       Show daemon, DNS query, or resource logs")
	fmt.Println("  update [--check] [--version vX.Y.Z] Fail-closed SHA-256 OTA upgrade")
	fmt.Println("  uninstall [--full] [--yes]  Remove Amnis from OpenWrt")
	fmt.Println("\nVPN, Lists, Devices & WebUI:")
	fmt.Println("  vpn <list|add|set|del|relay|failover> Manage AWG 3.1+ & Cascade Relay")
	fmt.Println("  ulm <catalog|list|add-list|add-domain|sync|update> Manage unlock lists")
	fmt.Println("  devices <list|set|reset> [--json]     Per-device MAC policies (nft ether)")
	fmt.Println("  dns <list|add|del|doh|doh-builtin|quic|zone> Manage DoH & Split-DNS")
	fmt.Println("  route <list|add|del> [--json]         Manage site-to-site RFC1918 subnets")
	fmt.Println("  webui <status|enable|disable|passwd>  Manage opt-in LAN WebUI")
	fmt.Println("\nDiagnostics:")
	fmt.Println("  probe [--trace domain] [--json]       OpenWrt audit or domain route trace")
	fmt.Println("  collect [-o archive.tar.gz]           Generate sanitized diag bundle")
	fmt.Println("  version | help                        Show version or this help")
}
