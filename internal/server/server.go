package server

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/pressly/goose/v3"

	"github.com/anton-dev-telecom/sim-registry/internal/auth"
	"github.com/anton-dev-telecom/sim-registry/internal/backups"
	"github.com/anton-dev-telecom/sim-registry/internal/config"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
	"github.com/anton-dev-telecom/sim-registry/internal/version"
)

// Connect opens the PostgreSQL pool in core.DB using PG* environment
// variables with connect, statement, lock, and idle transaction timeouts,
// configures pool limits (DB_POOL, default 20; 10 idle; 30-minute connection
// lifetime; 10-minute idle time), and verifies connectivity and PostgreSQL >= 14.
// Panics on connection errors or older server versions.
func Connect() {
	var e error
	core.DB, e = sql.Open("postgres", "connect_timeout=8 statement_timeout=120000 lock_timeout=15000 application_name=sim-register idle_in_transaction_session_timeout=30000")
	core.Check(e)
	core.DB.SetMaxOpenConns(config.Num("DB_POOL", 20))
	core.DB.SetMaxIdleConns(10)
	core.DB.SetConnMaxLifetime(30 * time.Minute)
	core.DB.SetConnMaxIdleTime(10 * time.Minute)
	var version int
	core.Check(core.DB.QueryRow("SHOW server_version_num").Scan(&version))
	if version < 140000 {
		core.Fail("Нужен PostgreSQL 14 или новее")
	}
	log.Println("PostgreSQL", version)
}

// Migrate applies embedded goose migrations from the "migrations" directory
// using the postgres dialect. Panics via core.Check on failure.
func Migrate(assets fs.FS) {
	goose.SetBaseFS(assets)
	core.Check(goose.SetDialect("postgres"))
	core.Check(goose.Up(core.DB, "migrations"))
}

// Handler возвращает корневой HTTP-обработчик приложения: собирает
// http.ServeMux со служебными маршрутами, /api/ и статикой ui/dist из
// встроенной файловой системы и оборачивает его в глобальные middleware
// заголовков безопасности и восстановления после паник с маппингом core.
func Handler(assets fs.FS) http.Handler {
	return httpapi.Chain(newMux(assets, apiRoutes()),
		httpapi.SecurityHeaders,
		httpapi.RecoverPanicsWith(httpapi.WithErrorMapper(core.MapError)),
	)
}

// Serve connects to the database, optionally runs migrations and bootstrap
// (AUTO_MIGRATE=1), refuses to start without an enabled "Администратор", and
// serves HTTP on LISTEN (default "127.0.0.1:38764") alongside the backup
// scheduler until ctx is cancelled, allowing up to 25 seconds for graceful
// shutdown. Returns nil on clean shutdown or the listener error.
func Serve(ctx context.Context, assets fs.FS) error {
	Connect()
	defer core.DB.Close()
	if os.Getenv("AUTO_MIGRATE") == "1" {
		Migrate(assets)
		auth.Bootstrap()
	}
	var exists bool
	core.Check(core.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM staff WHERE enabled AND role='Администратор')").Scan(&exists))
	if !exists {
		core.Fail("Сначала выполните init")
	}
	addr := config.Env("LISTEN", "127.0.0.1:38764")
	srv := http.Server{Addr: addr, Handler: Handler(assets), ReadHeaderTimeout: 8 * time.Second, ReadTimeout: 2 * time.Minute, WriteTimeout: 6 * time.Minute, IdleTimeout: 60 * time.Second}
	schedCtx, stopScheduler := context.WithCancel(ctx)
	schedulerDone := make(chan struct{})
	go func() {
		defer close(schedulerDone)
		backups.Schedule(schedCtx)
	}()
	defer func() {
		stopScheduler()
		<-schedulerDone
	}()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()
	log.Println("SIM Register", version.Version, addr)
	e := srv.ListenAndServe()
	if errors.Is(e, http.ErrServerClosed) {
		<-stopped
		return nil
	}
	return e
}
