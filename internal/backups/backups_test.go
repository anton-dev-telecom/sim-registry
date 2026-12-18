package backups

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"registry3/internal/core"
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

	global := core.Actor{Login: "admin", Rights: []string{"backup"}}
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
	global := core.Actor{Login: "admin", IP: "127.0.0.1", Rights: []string{"backup"}}
	_, err := (Service{}).Backup(context.Background(), global)
	requireBackupProblem(t, err, 500, core.ErrMsgInternal)
}

// TestRequireBackupRight проверяет глобальную проверку права backup (Dept == ""
// и право "backup" либо "*") через RequireBackupRight.
func TestRequireBackupRight(t *testing.T) {
	allowed := []core.Actor{
		{Login: "admin", Rights: []string{"*"}},
		{Login: "admin", Rights: []string{"backup"}},
		{Login: "admin", Rights: []string{"users", "backup"}},
	}
	for _, actor := range allowed {
		if err := RequireBackupRight(actor); err != nil {
			t.Errorf("RequireBackupRight(%#v) = %v, want nil", actor, err)
		}
	}
	denied := []core.Actor{
		{Login: "guest"},
		{Login: "guest", Rights: []string{"users"}},
		{Login: "scoped", Dept: "Отдел", Rights: []string{"*"}},
		{Login: "scoped", Dept: "Отдел", Rights: []string{"backup"}},
	}
	for _, actor := range denied {
		requireBackupProblem(t, RequireBackupRight(actor), 403, "Нет доступа к этой операции")
	}
}

// TestServiceGuardsWithoutDB проверяет, что Service.Backup и Service.System
// отклоняют актора без глобального права backup ошибкой 403 до обращения к БД
// и файловой системе.
func TestServiceGuardsWithoutDB(t *testing.T) {
	ctx := context.Background()
	var svc Service
	actor := core.Actor{Login: "guest", Dept: "Отдел", Rights: []string{"*"}}

	_, err := svc.Backup(ctx, actor)
	requireBackupProblem(t, err, 403, "Нет доступа к этой операции")

	_, err = svc.System(ctx, actor)
	requireBackupProblem(t, err, 403, "Нет доступа к этой операции")
}

// TestScheduleStopsOnCancel verifies that Schedule returns promptly for a
// cancelled context.
func TestScheduleStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	Schedule(ctx)
}
