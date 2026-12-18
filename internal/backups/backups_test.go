package backups

import (
	"context"
	"os"
	"testing"

	"registry3/internal/core"
)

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

func TestScheduleStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	Schedule(ctx)
}
