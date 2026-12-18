package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/lib/pq"
	"github.com/pressly/goose/v3"

	"registry3/internal/auth"
	"registry3/internal/backups"
	"registry3/internal/cards"
	"registry3/internal/config"
	"registry3/internal/core"
	"registry3/internal/imports"
)

// Connect opens the PostgreSQL pool in core.DB using PG* environment
// variables with connect, statement, and lock timeouts, configures pool limits
// (DB_POOL, default 20; 10 idle; 30-minute connection lifetime), and verifies
// connectivity and PostgreSQL >= 14. Panics on connection errors or older
// server versions.
func Connect() {
	var e error
	core.DB, e = sql.Open("postgres", "connect_timeout=8 statement_timeout=120000 lock_timeout=15000")
	core.Check(e)
	core.DB.SetMaxOpenConns(config.Num("DB_POOL", 20))
	core.DB.SetMaxIdleConns(10)
	core.DB.SetConnMaxLifetime(30 * time.Minute)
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

// Handler returns the root HTTP handler serving health, metrics, OpenAPI,
// static UI assets, and /api/ routes from the embedded assets filesystem.
func Handler(assets fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handle(assets, w, r)
	})
}

// handle sets security headers and dispatches requests: /healthz pings the DB,
// /metrics requires METRICS_TOKEN bearer auth, and /openapi.yaml plus ui/dist
// serve static content (non-root trailing slashes return 404). For /api/* it
// counts requests, recovers panics (rolling back any open transaction and
// mapping core.Problem and pq.Error codes to 400/409/500 text responses),
// resolves client IP (honoring X-Real-IP for loopback or TRUST_PROXY=1 with
// PUBLIC_URL), enforces X-Registry: 3 and same-origin Origin on non-GET
// requests, caps the body at 20 MiB, authenticates the session (except POST
// login), and invokes the matching domain handler.
func handle(assets fs.FS, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	if r.URL.Path == "/healthz" {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if core.DB.PingContext(ctx) != nil {
			http.Error(w, "Database unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = fmt.Fprint(w, "ok")
		return
	}
	if r.URL.Path == "/metrics" {
		if os.Getenv("METRICS_TOKEN") == "" || r.Header.Get("Authorization") != "Bearer "+os.Getenv("METRICS_TOKEN") {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		_, _ = fmt.Fprintf(w, "sim_requests_total %d\nsim_errors_total %d\nsim_db_busy %d\nsim_uptime_seconds %.0f\n", core.Calls.Load(), core.Failures.Load(), core.DB.Stats().InUse, time.Since(core.Opened).Seconds())
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		if r.URL.Path == "/openapi.yaml" {
			b, _ := fs.ReadFile(assets, "docs/openapi.yaml")
			w.Header().Set("Content-Type", "application/yaml")
			_, _ = w.Write(b)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/") && r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		root, _ := fs.Sub(assets, "ui/dist")
		http.FileServer(http.FS(root)).ServeHTTP(w, r)
		return
	}
	core.Calls.Add(1)
	q := &core.Req{R: r, W: w}
	defer func() {
		if q.Tx != nil {
			q.Tx.Rollback()
		}
		if x := recover(); x != nil {
			core.Failures.Add(1)
			p := core.Problem{Code: 500, Msg: "Ошибка операции. Проверьте журнал сервера."}
			switch v := x.(type) {
			case core.Problem:
				p = v
			case *pq.Error:
				log.Printf("DB %s %s %s", v.Code, v.Message, v.Constraint)
				switch string(v.Code) {
				case "23505", "40001", "40P01":
					p = core.Problem{Code: 409, Msg: "Конфликт данных. Проверьте уникальность и обновите список."}
				case "23503", "23514", "22P02":
					p = core.Problem{Code: 400, Msg: "Проверьте значения полей и связи со справочниками"}
				}
			default:
				log.Printf("%s: %v", r.URL.Path, x)
			}
			http.Error(w, p.Msg, p.Code)
		}
	}()
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	q.IP = host
	origin := "http://" + r.Host
	if config.Env("PUBLIC_URL", "") != "" {
		origin = strings.TrimSuffix(os.Getenv("PUBLIC_URL"), ":80")
		if net.ParseIP(host).IsLoopback() || os.Getenv("TRUST_PROXY") == "1" {
			if v := net.ParseIP(r.Header.Get("X-Real-IP")); v != nil {
				q.IP = v.String()
			}
		}
	}
	if r.Method != "GET" {
		core.Require(r.Header.Get("X-Registry") == "3" && (r.Header.Get("Origin") == "" || r.Header.Get("Origin") == origin))
	}
	r.Body = http.MaxBytesReader(w, r.Body, 20<<20)
	route := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/")
	if route == "POST login" {
		auth.Login(q)
		return
	}
	auth.Auth(q)
	switch route {
	case "GET me":
		q.Send(q.Actor)
	case "POST logout":
		auth.Logout(q)
	case "POST password":
		auth.ChangePassword(q)
	case "POST otp":
		auth.OTP(q)
	case "GET values":
		cards.Values(q)
	case "GET summary":
		cards.Summary(q)
	case "POST query":
		cards.List(q, false)
	case "POST export":
		cards.List(q, true)
	case "POST cards":
		cards.Save(q)
	case "PUT cards":
		cards.Save(q)
	case "POST bulk":
		cards.Bulk(q)
	case "GET history":
		cards.History(q)
	case "GET catalog", "POST catalog", "DELETE catalog":
		cards.Catalog(q)
	case "POST preview":
		imports.Preview(q)
	case "POST apply":
		imports.Apply(q)
	case "GET report":
		imports.Report(q)
	case "POST undo":
		imports.Undo(q)
	case "GET batches":
		imports.Batches(q)
	case "GET audit":
		cards.AuditList(q)
	case "GET admin", "PUT users", "PUT roles", "DELETE sessions":
		auth.Admin(q, route)
	case "GET system", "POST backup":
		backups.System(q, route)
	default:
		http.NotFound(w, r)
	}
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
	go backups.Schedule(ctx)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()
	log.Println("SIM Register 3.0", addr)
	e := srv.ListenAndServe()
	if errors.Is(e, http.ErrServerClosed) {
		<-stopped
		return nil
	}
	return e
}
