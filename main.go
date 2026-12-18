package main

import (
	"context"
	"crypto/tls"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/lib/pq"
	"github.com/pressly/goose/v3"
)

//go:embed web migrations docs/openapi.yaml
var assets embed.FS
var db *sql.DB

type M = map[string]any
type problem struct {
	code int
	msg  string
}

func fail(s string) { panic(problem{400, s}) }
func require(ok bool) {
	if !ok {
		panic(problem{403, "Нет доступа к этой операции"})
	}
}
func check(e error) {
	if e != nil {
		panic(e)
	}
}
func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
func num(k string, d int) int {
	i, e := strconv.Atoi(os.Getenv(k))
	if e != nil || i < 1 {
		return d
	}
	return i
}
func jsonStr(v any) string { b, e := json.Marshal(v); check(e); return string(b) }

var calls, failures atomic.Int64
var opened = time.Now()

type Req struct {
	w http.ResponseWriter
	r *http.Request
	Actor
	tx *sql.Tx
}

func (q *Req) body(v any) {
	if json.NewDecoder(q.r.Body).Decode(v) != nil {
		fail("Неверный формат запроса")
	}
}
func (q *Req) send(v any) {
	q.w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(q.w).Encode(v)
}
func (q *Req) begin() {
	ctx := context.Background()
	if q.r != nil {
		ctx = q.r.Context()
	}
	t, e := db.BeginTx(ctx, nil)
	check(e)
	q.tx = t
	_, e = t.Exec("SELECT set_config('app.actor',$1,true),set_config('app.ip',$2,true)", q.Login, q.IP)
	check(e)
}
func (q *Req) commit() { check(q.tx.Commit()); q.tx = nil }
func (q *Req) audit(action, detail string) {
	const stmt = "INSERT INTO audit_log(actor,ip,action,detail,dept) VALUES($1,$2,$3,$4,$5)"
	var x interface {
		Exec(string, ...any) (sql.Result, error)
	} = db
	if q.tx != nil {
		x = q.tx
	}
	_, e := x.Exec(stmt, q.Login, q.IP, action, detail, q.Dept)
	check(e)
}
func mapsFrom(rows *sql.Rows, e error) []M {
	check(e)
	defer rows.Close()
	list := []M{}
	for rows.Next() {
		var s []byte
		check(rows.Scan(&s))
		var v M
		check(json.Unmarshal(s, &v))
		list = append(list, v)
	}
	check(rows.Err())
	return list
}
func query(s string, args ...any) []M {
	return mapsFrom(db.Query("SELECT row_to_json(z) FROM ("+s+") z", args...))
}
func handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	if r.URL.Path == "/healthz" {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if db.PingContext(ctx) != nil {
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
		_, _ = fmt.Fprintf(w, "sim_requests_total %d\nsim_errors_total %d\nsim_db_busy %d\nsim_uptime_seconds %.0f\n", calls.Load(), failures.Load(), db.Stats().InUse, time.Since(opened).Seconds())
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		if r.URL.Path == "/openapi.yaml" {
			b, _ := assets.ReadFile("docs/openapi.yaml")
			w.Header().Set("Content-Type", "application/yaml")
			_, _ = w.Write(b)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/") && r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		root, _ := fs.Sub(assets, "web")
		http.FileServer(http.FS(root)).ServeHTTP(w, r)
		return
	}
	calls.Add(1)
	q := &Req{r: r, w: w}
	defer func() {
		if q.tx != nil {
			q.tx.Rollback()
		}
		if x := recover(); x != nil {
			failures.Add(1)
			p := problem{500, "Ошибка операции. Проверьте журнал сервера."}
			switch v := x.(type) {
			case problem:
				p = v
			case *pq.Error:
				log.Printf("DB %s %s %s", v.Code, v.Message, v.Constraint)
				switch string(v.Code) {
				case "23505", "40001", "40P01":
					p = problem{409, "Конфликт данных. Проверьте уникальность и обновите список."}
				case "23503", "23514", "22P02":
					p = problem{400, "Проверьте значения полей и связи со справочниками"}
				}
			default:
				log.Printf("%s: %v", r.URL.Path, x)
			}
			http.Error(w, p.msg, p.code)
		}
	}()
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	q.IP = host
	origin := "http://" + r.Host
	if r.TLS != nil {
		origin = "https://" + r.Host
	}
	if env("PUBLIC_URL", "") != "" {
		origin = strings.TrimSuffix(os.Getenv("PUBLIC_URL"), ":443")
		if net.ParseIP(host).IsLoopback() || os.Getenv("TRUST_PROXY") == "1" {
			if v := net.ParseIP(r.Header.Get("X-Real-IP")); v != nil {
				q.IP = v.String()
			}
		}
	}
	if r.Method != "GET" {
		require(r.Header.Get("X-Registry") == "3" && (r.Header.Get("Origin") == "" || r.Header.Get("Origin") == origin))
	}
	r.Body = http.MaxBytesReader(w, r.Body, 20<<20)
	route := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/")
	if route == "POST login" {
		q.login()
		return
	}
	q.auth()
	switch route {
	case "GET me":
		q.send(q.Actor)
	case "POST logout":
		q.logout()
	case "POST password":
		q.changePassword()
	case "POST otp":
		q.otp()
	case "GET values":
		q.values()
	case "GET summary":
		q.summary()
	case "POST query":
		q.list(false)
	case "POST export":
		q.list(true)
	case "POST cards":
		q.save()
	case "PUT cards":
		q.save()
	case "POST bulk":
		q.bulk()
	case "GET history":
		q.history()
	case "GET catalog", "POST catalog", "DELETE catalog":
		q.catalog()
	case "POST preview":
		q.preview()
	case "POST apply":
		q.apply()
	case "GET report":
		q.report()
	case "POST undo":
		q.undo()
	case "GET batches":
		q.batches()
	case "GET audit":
		q.auditList()
	case "GET admin", "PUT users", "PUT roles", "DELETE sessions":
		q.admin(route)
	case "GET system", "POST backup":
		q.system(route)
	default:
		http.NotFound(w, r)
	}
}
func config() {
	if len(os.Args) > 0 {
		exe, e := os.Executable()
		check(e)
		check(os.Chdir(filepath.Dir(exe)))
	}
	b, e := os.ReadFile(env("SIM_CONFIG", "sim.conf"))
	if os.IsNotExist(e) {
		return
	}
	check(e)
	for _, line := range strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			fail("Строка sim.conf без знака =")
		}
		if _, set := os.LookupEnv(k); !set {
			check(os.Setenv(k, v))
		}
	}
}
func connect() {
	var e error
	db, e = sql.Open("postgres", "connect_timeout=8 statement_timeout=120000 lock_timeout=15000")
	check(e)
	db.SetMaxOpenConns(num("DB_POOL", 20))
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(30 * time.Minute)
	var version int
	check(db.QueryRow("SHOW server_version_num").Scan(&version))
	if version < 140000 {
		fail("Нужен PostgreSQL 14 или новее")
	}
	log.Println("PostgreSQL", version)
}
func migrate() {
	goose.SetBaseFS(assets)
	check(goose.SetDialect("postgres"))
	check(goose.Up(db, "migrations"))
}
func serve(ctx context.Context) error {
	connect()
	defer db.Close()
	if os.Getenv("AUTO_MIGRATE") == "1" {
		migrate()
		bootstrap()
	}
	var exists bool
	check(db.QueryRow("SELECT EXISTS(SELECT 1 FROM staff WHERE enabled AND role='Администратор')").Scan(&exists))
	if !exists {
		fail("Сначала выполните init")
	}
	addr := env("LISTEN", "127.0.0.1:38764")
	host, _, e := net.SplitHostPort(addr)
	check(e)
	cert := os.Getenv("TLS_CERT")
	trustedHTTPSProxy := strings.HasPrefix(os.Getenv("PUBLIC_URL"), "https://") && os.Getenv("TRUST_PROXY") == "1"
	if cert == "" && !net.ParseIP(host).IsLoopback() && !trustedHTTPSProxy {
		fail("Настройте TLS для доступа из сети")
	}
	srv := http.Server{Addr: addr, Handler: http.HandlerFunc(handle), ReadHeaderTimeout: 8 * time.Second, ReadTimeout: 2 * time.Minute, WriteTimeout: 6 * time.Minute, IdleTimeout: 60 * time.Second, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	go schedule(ctx)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()
	log.Println("SIM Register 3.0", addr)
	if cert != "" {
		e = srv.ListenAndServeTLS(cert, os.Getenv("TLS_KEY"))
	} else {
		e = srv.ListenAndServe()
	}
	if errors.Is(e, http.ErrServerClosed) {
		<-stopped
		return nil
	}
	return e
}
func main() {
	defer func() {
		if e := recover(); e != nil {
			log.Print(e)
			os.Exit(1)
		}
	}()
	config()
	if service() {
		return
	}
	if len(os.Args) > 1 {
		connect()
		defer db.Close()
		switch os.Args[1] {
		case "migrate":
			migrate()
		case "init":
			migrate()
			bootstrap()
		case "from-v2":
			migrate()
			fromV2()
		case "backup":
			log.Println(makeBackup("console", "local"))
		case "audit-restore":
			_, e := db.Exec("DELETE FROM sessions; DELETE FROM previews; INSERT INTO audit_log(actor,ip,action,detail) VALUES('console','local','Восстановление','База восстановлена администратором')")
			check(e)
		default:
			fail("init | migrate | from-v2 | backup | audit-restore")
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	check(serve(ctx))
}
