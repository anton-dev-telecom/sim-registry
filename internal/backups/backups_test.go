package backups

import (
	"context"
	"os"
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

// TestScheduleStopsOnCancel verifies that Schedule returns promptly for a
// cancelled context.
func TestScheduleStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	Schedule(ctx)
}
