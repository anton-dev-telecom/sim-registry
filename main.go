package main

import (
	"context"
	"embed"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"registry3/internal/auth"
	"registry3/internal/backups"
	"registry3/internal/config"
	"registry3/internal/core"
	"registry3/internal/imports"
	"registry3/internal/server"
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

// main recovers fatal panics (logging and exiting with code 1), loads
// configuration, and dispatches either to the Windows service runner or to CLI
// subcommands (migrate, init, from-v2, backup, audit-restore). Without
// arguments it starts the HTTP server and blocks until SIGINT or SIGTERM
// triggers graceful shutdown.
func main() {
	defer func() {
		if e := recover(); e != nil {
			log.Print(e)
			os.Exit(1)
		}
	}()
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
		case "from-v2":
			server.Migrate(assets)
			imports.FromV2()
		case "backup":
			log.Println(backups.MakeBackup("console", "local"))
		case "audit-restore":
			_, e := core.DB.Exec("DELETE FROM sessions; DELETE FROM previews; INSERT INTO audit_log(actor,ip,action,detail) VALUES('console','local','Восстановление','База восстановлена администратором')")
			core.Check(e)
		default:
			core.Fail("init | migrate | from-v2 | backup | audit-restore")
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	core.Check(server.Serve(ctx, assets))
}
