package main

import (
	"context"
	"embed"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/anton-dev-telecom/sim-registry/internal/auth"
	"github.com/anton-dev-telecom/sim-registry/internal/backups"
	"github.com/anton-dev-telecom/sim-registry/internal/config"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/server"
	"github.com/anton-dev-telecom/sim-registry/internal/version"
)

//go:embed all:ui/dist migrations docs/openapi.yaml
var assets embed.FS

// loadConfig changes the working directory to the executable's directory and
// loads settings from sim.conf (or SIM_CONFIG) into the process environment.
// It terminates via core.Check or core.Fail if the directory or config is invalid.
func loadConfig() {
	if len(os.Args) > 0 {
		exe, e := os.Executable()
		core.Check(e)
		core.Check(os.Chdir(filepath.Dir(exe)))
	}
	if e := config.Load(); e != nil {
		core.Fail(e.Error())
	}
}

// main recovers fatal panics (logging and exiting with code 1), handles the
// version subcommand (version) without loading configuration, loads
// configuration, and dispatches either to the Windows service runner or to CLI
// subcommands (migrate, init, backup, audit-restore; only init runs
// Bootstrap). Without arguments it starts the HTTP server via server.Serve,
// which applies migrations automatically at startup without calling Bootstrap,
// and blocks until SIGINT or SIGTERM triggers graceful shutdown.
func main() {
	defer func() {
		if e := recover(); e != nil {
			log.Print(e)
			os.Exit(1)
		}
	}()
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println("SIM Register", version.Version)
		return
	}
	loadConfig()
	if service() {
		return
	}
	if len(os.Args) > 1 {
		server.Connect()
		defer core.DB.Close()
		switch os.Args[1] {
		case "migrate":
			server.Migrate(assets)
		case "init":
			server.Migrate(assets)
			auth.Bootstrap()
		case "backup":
			log.Println(backups.MakeBackup("console", "local"))
		case "audit-restore":
			_, e := core.DB.Exec("DELETE FROM sessions; DELETE FROM previews; INSERT INTO audit_log(actor,ip,action,detail) VALUES('console','local','Восстановление','База восстановлена администратором')")
			core.Check(e)
		default:
			core.Fail("init | migrate | backup | audit-restore | version")
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	core.Check(server.Serve(ctx, assets))
}
