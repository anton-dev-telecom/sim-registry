package backups

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/version"
)

// unsetEnv removes key from the environment and restores its previous value
// (or absence) during test cleanup.
func unsetEnv(t *testing.T, key string) {
	t.Helper()
	old, ok := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if ok {
			_ = os.Setenv(key, old)
		} else {
			_ = os.Unsetenv(key)
		}
	})
}

// requireBackupProblem проверяет, что err является core.Problem с ожидаемыми
// кодом и сообщением.
func requireBackupProblem(t *testing.T, err error, code int, msg string) {
	t.Helper()
	var p core.Problem
	if !errors.As(err, &p) {
		t.Fatalf("err = %v (%T), want core.Problem", err, err)
	}
	if p.Code != code || p.Msg != msg {
		t.Fatalf("Problem = %#v, want code=%d msg=%q", p, code, msg)
	}
}

// TestBackupDir checks the default and BACKUP_DIR override.
func TestBackupDir(t *testing.T) {
	unsetEnv(t, "BACKUP_DIR")
	if got := backupDir(); got != "backups" {
		t.Fatalf("default backupDir = %q", got)
	}
	t.Setenv("BACKUP_DIR", "/tmp/custom-backups")
	if got := backupDir(); got != "/tmp/custom-backups" {
		t.Fatalf("env backupDir = %q", got)
	}
}

// TestMakeBackupAlreadyRunning verifies a 400 Problem when the backup lock is held.
func TestMakeBackupAlreadyRunning(t *testing.T) {
	backupLock.Lock()
	defer backupLock.Unlock()
	var p core.Problem
	func() {
		defer func() { p, _ = recover().(core.Problem) }()
		MakeBackup("tester", "127.0.0.1")
	}()
	if p.Code != 400 || p.Msg == "" {
		t.Fatalf("locked MakeBackup panic = %#v", p)
	}
}

// TestBackupLockedReturnsError проверяет, что CreateBackup и Service.Backup
// возвращают 400 Problem о занятой блокировке без обращения к БД.
func TestBackupLockedReturnsError(t *testing.T) {
	backupLock.Lock()
	defer backupLock.Unlock()

	_, err := CreateBackup(context.Background(), "tester", "127.0.0.1")
	requireBackupProblem(t, err, 400, "Уже создаётся копия. Повторите позже")

	global := core.Actor{Login: "admin", Rights: []string{"*"}}
	_, err = (Service{}).Backup(context.Background(), global)
	requireBackupProblem(t, err, 400, "Уже создаётся копия. Повторите позже")
}

// TestMakeBackupFailure verifies the user-facing 400 Problem when pg_dump fails.
func TestMakeBackupFailure(t *testing.T) {
	t.Setenv("BACKUP_DIR", t.TempDir())
	t.Setenv("PG_DUMP", "false")
	var p core.Problem
	func() {
		defer func() { p, _ = recover().(core.Problem) }()
		MakeBackup("tester", "127.0.0.1")
	}()
	if p.Code != 400 || p.Msg != "Копия не создана. Проверьте pg_dump, доступ к БД и каталогу." {
		t.Fatalf("failed MakeBackup panic = %#v", p)
	}
}

// TestServiceBackupPgDumpFailure проверяет, что Service.Backup возвращает
// ошибку 400 с пользовательским сообщением при сбое pg_dump без обращения к БД.
func TestServiceBackupPgDumpFailure(t *testing.T) {
	t.Setenv("BACKUP_DIR", t.TempDir())
	t.Setenv("PG_DUMP", "false")
	global := core.Actor{Login: "admin", IP: "127.0.0.1", Rights: []string{"*"}}
	_, err := (Service{}).Backup(context.Background(), global)
	requireBackupProblem(t, err, 400, "Копия не создана. Проверьте pg_dump, доступ к БД и каталогу.")
}

// TestServiceBackupFilesystemError проверяет, что ошибка файловой системы
// (BACKUP_DIR указывает на обычный файл) нормализуется в 500 без деталей.
func TestServiceBackupFilesystemError(t *testing.T) {
	dir := t.TempDir()
	notDir := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(notDir, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BACKUP_DIR", notDir)
	global := core.Actor{Login: "admin", IP: "127.0.0.1", Rights: []string{"*"}}
	_, err := (Service{}).Backup(context.Background(), global)
	requireBackupProblem(t, err, 500, core.ErrMsgInternal)
}

// TestRequireAdmin проверяет проверку прав администратора (Dept == "" и
// глобальное право "*") через RequireAdmin; право "backup" доступ не даёт.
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
		requireBackupProblem(t, RequireAdmin(actor), 403, "Нет доступа к этой операции")
	}
}

// TestServiceGuardsWithoutDB проверяет, что Service.Backup и Service.System
// отклоняют актора без прав администратора (в том числе с правом "backup")
// ошибкой 403 до обращения к БД и файловой системе.
func TestServiceGuardsWithoutDB(t *testing.T) {
	ctx := context.Background()
	var svc Service
	for _, actor := range []core.Actor{
		{Login: "guest", Dept: "Отдел", Rights: []string{"*"}},
		{Login: "backup-only", Rights: []string{"backup"}},
	} {
		_, err := svc.Backup(ctx, actor)
		requireBackupProblem(t, err, 403, "Нет доступа к этой операции")

		_, err = svc.System(ctx, actor)
		requireBackupProblem(t, err, 403, "Нет доступа к этой операции")
	}
}

// TestScheduleStopsOnCancel verifies that Schedule returns promptly for a
// cancelled context.
func TestScheduleStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	Schedule(ctx)
}

// scheduleStubDriver — минимальный драйвер БД для тестов планировщика.
type scheduleStubDriver struct {
	mu          sync.Mutex
	queries     []string
	deadline    time.Time
	hasDeadline bool
	execErr     error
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
// Service.System.
func (c *scheduleStubConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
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

// TestSystemReturnsAppVersion проверяет, что Service.System заполняет AppVersion
// из version.Version вместе с версией PostgreSQL.
func TestSystemReturnsAppVersion(t *testing.T) {
	prev := version.Version
	version.Version = "0.1.0-test"
	t.Cleanup(func() { version.Version = prev })
	t.Setenv("BACKUP_DIR", t.TempDir())
	db := sql.OpenDB(scheduleConnector{drv: &scheduleStubDriver{}})
	defer db.Close()
	global := core.Actor{Login: "admin", Rights: []string{"*"}}
	status, err := (Service{DB: db}).System(context.Background(), global)
	if err != nil {
		t.Fatalf("System: %v", err)
	}
	if status.AppVersion != "0.1.0-test" || status.Version != "16.4" || status.Size != 4096 {
		t.Fatalf("status = %#v", status)
	}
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

// TestScheduleTickCanceledContext проверяет, что отменённый контекст тика
// приводит к записанной ошибке очистки без паники и без запуска копии.
func TestScheduleTickCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	drv := &scheduleStubDriver{}
	useScheduleDB(t, drv)
	t.Setenv("BACKUP_TIME", "00:00")
	logged := captureScheduleLog(t)
	last := "keep"
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.Local)
	runScheduleTick(ctx, now, &last)
	if last != "keep" {
		t.Fatalf("last = %q, want unchanged", last)
	}
	if !strings.Contains(logged.String(), "scheduled cleanup failed") || !strings.Contains(logged.String(), context.Canceled.Error()) {
		t.Fatalf("log = %q, want cleanup cancellation error", logged.String())
	}
}

// TestScheduleTickPgDumpFailureDoesNotPanic проверяет, что сбой pg_dump
// логируется без паники, а очистка получает контекст с таймаутом тика.
func TestScheduleTickPgDumpFailureDoesNotPanic(t *testing.T) {
	t.Setenv("BACKUP_DIR", t.TempDir())
	t.Setenv("PG_DUMP", "false")
	t.Setenv("BACKUP_TIME", "02:00")
	drv := &scheduleStubDriver{}
	useScheduleDB(t, drv)
	logged := captureScheduleLog(t)
	last := ""
	now := time.Date(2026, 12, 18, 2, 0, 0, 0, time.Local)
	runScheduleTick(context.Background(), now, &last)
	if last != "20261218" {
		t.Fatalf("last = %q, want 20261218", last)
	}
	queries := drv.recordedQueries()
	if len(queries) != 1 || !strings.HasPrefix(queries[0], "DELETE FROM sessions") {
		t.Fatalf("queries = %v, want cleanup", queries)
	}
	deadline, ok := drv.recordedDeadline()
	if !ok {
		t.Fatal("cleanup context has no deadline")
	}
	remaining := time.Until(deadline)
	if remaining <= 0 || remaining > scheduleTickTimeout {
		t.Fatalf("cleanup deadline in %v, want within %v", remaining, scheduleTickTimeout)
	}
	if !strings.Contains(logged.String(), "scheduled backup failed") {
		t.Fatalf("log = %q, want backup error", logged.String())
	}
}

// TestScheduleTickCleanupErrorContinues проверяет, что ошибка очистки
// логируется, а планировщик всё равно пытается создать копию.
func TestScheduleTickCleanupErrorContinues(t *testing.T) {
	t.Setenv("BACKUP_DIR", t.TempDir())
	t.Setenv("PG_DUMP", "false")
	t.Setenv("BACKUP_TIME", "02:00")
	drv := &scheduleStubDriver{execErr: errors.New("cleanup failed")}
	useScheduleDB(t, drv)
	logged := captureScheduleLog(t)
	last := ""
	now := time.Date(2026, 12, 18, 2, 0, 0, 0, time.Local)
	runScheduleTick(context.Background(), now, &last)
	if last != "20261218" {
		t.Fatalf("last = %q, want 20261218", last)
	}
	text := logged.String()
	if !strings.Contains(text, "scheduled cleanup failed") || !strings.Contains(text, "cleanup failed") {
		t.Fatalf("log = %q, want cleanup error", text)
	}
	if !strings.Contains(text, "scheduled backup failed") {
		t.Fatalf("log = %q, want backup error", text)
	}
}
