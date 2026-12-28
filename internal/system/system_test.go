package system

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"log"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anton-dev-telecom/sim-registry/internal/auth"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/version"
)

// requireSystemProblem проверяет, что err является core.Problem с ожидаемыми
// кодом и сообщением.
func requireSystemProblem(t *testing.T, err error, code int, msg string) {
	t.Helper()
	var p core.Problem
	if !errors.As(err, &p) {
		t.Fatalf("err = %v (%T), want core.Problem", err, err)
	}
	if p.Code != code || p.Msg != msg {
		t.Fatalf("Problem = %#v, want code=%d msg=%q", p, code, msg)
	}
}

// TestRequireAdmin проверяет проверку прав администратора (Dept == "" и
// глобальное право "*") через RequireAdmin; прочие права доступ не дают.
func TestRequireAdmin(t *testing.T) {
	allowed := []core.Actor{
		{Login: "admin", Rights: []string{"*"}},
	}
	for _, actor := range allowed {
		if err := RequireAdmin(actor); err != nil {
			t.Errorf("RequireAdmin(%#v) = %v, want nil", actor, err)
		}
	}
	denied := []core.Actor{
		{Login: "guest"},
		{Login: "guest", Rights: []string{"backup"}},
		{Login: "guest", Rights: []string{"users", "backup"}},
		{Login: "guest", Rights: []string{"users"}},
		{Login: "scoped", Dept: "Отдел", Rights: []string{"*"}},
	}
	for _, actor := range denied {
		requireSystemProblem(t, RequireAdmin(actor), 403, "Нет доступа к этой операции")
	}
}

// TestServiceGuardsWithoutDB проверяет, что Service.System отклоняет актора
// без прав администратора ошибкой 403 до обращения к БД.
func TestServiceGuardsWithoutDB(t *testing.T) {
	ctx := context.Background()
	var svc Service
	for _, actor := range []core.Actor{
		{Login: "guest"},
		{Login: "scoped", Dept: "Отдел", Rights: []string{"*"}},
		{Login: "backup-only", Rights: []string{"backup"}},
	} {
		_, err := svc.System(ctx, actor)
		requireSystemProblem(t, err, 403, "Нет доступа к этой операции")
	}
}

// TestScheduleStopsOnCancel verifies that Schedule returns promptly for a
// cancelled context.
func TestScheduleStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	Schedule(ctx)
}

// scheduleStubDriver — минимальный драйвер БД для тестов планировщика и статуса.
type scheduleStubDriver struct {
	mu          sync.Mutex
	queries     []string
	deadline    time.Time
	hasDeadline bool
	execErr     error
	queryErr    error
}

// Open возвращает тестовое соединение для драйвера.
func (d *scheduleStubDriver) Open(string) (driver.Conn, error) {
	return &scheduleStubConn{drv: d}, nil
}

// recordedQueries возвращает копию записанных запросов ExecContext.
func (d *scheduleStubDriver) recordedQueries() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.queries...)
}

// recordedDeadline возвращает последний deadline контекста ExecContext.
func (d *scheduleStubDriver) recordedDeadline() (time.Time, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.deadline, d.hasDeadline
}

// scheduleConnector создаёт соединения с общим тестовым драйвером через sql.OpenDB.
type scheduleConnector struct {
	drv *scheduleStubDriver
}

// Connect возвращает новое тестовое соединение.
func (c scheduleConnector) Connect(context.Context) (driver.Conn, error) {
	return &scheduleStubConn{drv: c.drv}, nil
}

// Driver возвращает тестовый драйвер.
func (c scheduleConnector) Driver() driver.Driver { return c.drv }

// scheduleStubConn — тестовое соединение, записывающее контекст и запросы.
type scheduleStubConn struct {
	drv *scheduleStubDriver
}

// Prepare не поддерживается тестовым соединением.
func (c *scheduleStubConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare not supported")
}

// Close закрывает тестовое соединение.
func (c *scheduleStubConn) Close() error { return nil }

// Begin не поддерживается тестовым соединением.
func (c *scheduleStubConn) Begin() (driver.Tx, error) {
	return nil, errors.New("transactions not supported")
}

// ExecContext записывает запрос и deadline контекста, затем возвращает
// настроенную ошибку либо одну затронутую строку.
func (c *scheduleStubConn) ExecContext(ctx context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	c.drv.mu.Lock()
	defer c.drv.mu.Unlock()
	c.drv.queries = append(c.drv.queries, query)
	if deadline, ok := ctx.Deadline(); ok {
		c.drv.deadline, c.drv.hasDeadline = deadline, true
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.drv.execErr != nil {
		return nil, c.drv.execErr
	}
	return driver.RowsAffected(1), nil
}

// QueryContext возвращает строку с версией PostgreSQL и размером БД для
// Service.System либо настроенную ошибку queryErr.
func (c *scheduleStubConn) QueryContext(ctx context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.drv.queryErr != nil {
		return nil, c.drv.queryErr
	}
	return &statusStubRows{}, nil
}

// statusStubRows — однострочный driver.Rows для запроса системного статуса.
type statusStubRows struct{ done bool }

func (r *statusStubRows) Columns() []string { return []string{"server_version", "pg_database_size"} }
func (r *statusStubRows) Close() error      { return nil }

func (r *statusStubRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0], dest[1] = "16.4", int64(4096)
	return nil
}

// TestSystemStatus проверяет, что Service.System заполняет версию приложения,
// версию PostgreSQL, размер БД, счётчики, аптайм и пул без полей копий и времени
// планировщика и без обращения к файловой системе.
func TestSystemStatus(t *testing.T) {
	typ := reflect.TypeOf(SystemStatus{})
	for _, removed := range []string{"Copies", "Time"} {
		if _, ok := typ.FieldByName(removed); ok {
			t.Fatalf("SystemStatus still has removed field %s", removed)
		}
	}

	prevVersion := version.Version
	version.Version = "0.1.0-test"
	t.Cleanup(func() { version.Version = prevVersion })

	prevCalls, prevFailures, prevOpened := core.Calls.Load(), core.Failures.Load(), core.Opened
	core.Calls.Store(17)
	core.Failures.Store(3)
	core.Opened = time.Now().Add(-90 * time.Second)
	t.Cleanup(func() {
		core.Calls.Store(prevCalls)
		core.Failures.Store(prevFailures)
		core.Opened = prevOpened
	})

	workDir := t.TempDir()
	t.Chdir(workDir)

	db := sql.OpenDB(scheduleConnector{drv: &scheduleStubDriver{}})
	defer db.Close()
	global := core.Actor{Login: "admin", Rights: []string{"*"}}
	status, err := (Service{DB: db}).System(context.Background(), global)
	if err != nil {
		t.Fatalf("System: %v", err)
	}
	if status.AppVersion != "0.1.0-test" || status.Version != "16.4" || status.Size != 4096 {
		t.Fatalf("status versions/size = %#v", status)
	}
	if status.Requests != 17 || status.Errors != 3 {
		t.Fatalf("status counters = %d/%d, want 17/3", status.Requests, status.Errors)
	}
	uptime, err := time.ParseDuration(status.Uptime)
	if err != nil || uptime < 90*time.Second || uptime > 95*time.Second {
		t.Fatalf("status uptime = %q (%v, %v), want ~90s", status.Uptime, uptime, err)
	}
	if status.Pool != db.Stats().OpenConnections || status.Pool < 1 {
		t.Fatalf("status pool = %d, open connections = %d", status.Pool, db.Stats().OpenConnections)
	}
	entries, err := os.ReadDir(workDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("System touched working directory: entries=%v err=%v", entries, err)
	}
}

// TestSystemDatabaseError проверяет, что ошибка запроса БД нормализуется в 500
// без раскрытия внутренних деталей.
func TestSystemDatabaseError(t *testing.T) {
	silenceSystemLogs(t)
	db := sql.OpenDB(scheduleConnector{drv: &scheduleStubDriver{queryErr: errors.New("secret database failure")}})
	defer db.Close()
	_, err := (Service{DB: db}).System(context.Background(), core.Actor{Login: "admin", Rights: []string{"*"}})
	requireSystemProblem(t, err, 500, core.ErrMsgInternal)
}

// useScheduleDB подменяет core.DB тестовым пулом до конца теста.
func useScheduleDB(t *testing.T, drv *scheduleStubDriver) {
	t.Helper()
	db := sql.OpenDB(scheduleConnector{drv: drv})
	prev := core.DB
	core.DB = db
	t.Cleanup(func() {
		core.DB = prev
		_ = db.Close()
	})
}

// captureScheduleLog перехватывает вывод log до конца теста.
func captureScheduleLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	return &buf
}

// silenceSystemLogs направляет вывод log в буфер до конца теста.
func silenceSystemLogs(t *testing.T) {
	t.Helper()
	_ = captureScheduleLog(t)
}

// TestScheduleCleanupSQL проверяет, что SQL очистки удаляет неживые сеансы
// и предпросмотры старше 30 минут.
func TestScheduleCleanupSQL(t *testing.T) {
	want := "DELETE FROM sessions WHERE NOT (" + auth.Live + "); DELETE FROM previews WHERE created<now()-interval '30 min'"
	if scheduleCleanupSQL != want {
		t.Fatalf("scheduleCleanupSQL = %q, want %q", scheduleCleanupSQL, want)
	}
}

// TestScheduleTickCleanup проверяет, что тик выполняет только очистку в одном
// запросе с дочерним контекстом с таймаутом тика и без ошибок в журнале.
func TestScheduleTickCleanup(t *testing.T) {
	drv := &scheduleStubDriver{}
	useScheduleDB(t, drv)
	logged := captureScheduleLog(t)
	runScheduleTick(context.Background())

	queries := drv.recordedQueries()
	if len(queries) != 1 || queries[0] != scheduleCleanupSQL {
		t.Fatalf("queries = %v, want single cleanup query", queries)
	}
	deadline, ok := drv.recordedDeadline()
	if !ok {
		t.Fatal("cleanup context has no deadline")
	}
	remaining := time.Until(deadline)
	if remaining <= 0 || remaining > scheduleTickTimeout {
		t.Fatalf("cleanup deadline in %v, want within %v", remaining, scheduleTickTimeout)
	}
	if logged.Len() != 0 {
		t.Fatalf("unexpected log output: %q", logged.String())
	}
}

// TestScheduleTickCanceledContext проверяет, что отменённый контекст тика
// приводит к записанной ошибке очистки без паники.
func TestScheduleTickCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	drv := &scheduleStubDriver{}
	useScheduleDB(t, drv)
	logged := captureScheduleLog(t)
	runScheduleTick(ctx)
	if !strings.Contains(logged.String(), "scheduled cleanup failed") || !strings.Contains(logged.String(), context.Canceled.Error()) {
		t.Fatalf("log = %q, want cleanup cancellation error", logged.String())
	}
}

// TestScheduleTickCleanupErrorContinues проверяет, что ошибка очистки
// логируется без паники, а следующий тик снова выполняет очистку.
func TestScheduleTickCleanupErrorContinues(t *testing.T) {
	drv := &scheduleStubDriver{execErr: errors.New("cleanup failed")}
	useScheduleDB(t, drv)
	logged := captureScheduleLog(t)
	runScheduleTick(context.Background())
	runScheduleTick(context.Background())

	if queries := drv.recordedQueries(); len(queries) != 2 || queries[0] != scheduleCleanupSQL || queries[1] != scheduleCleanupSQL {
		t.Fatalf("queries = %v, want two cleanup queries", queries)
	}
	text := logged.String()
	if strings.Count(text, "scheduled cleanup failed: cleanup failed") != 2 {
		t.Fatalf("log = %q, want two cleanup error entries", text)
	}
}
