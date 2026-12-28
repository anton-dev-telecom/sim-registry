package server

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anton-dev-telecom/sim-registry/internal/auth"
	"github.com/anton-dev-telecom/sim-registry/internal/backups"
	"github.com/anton-dev-telecom/sim-registry/internal/cards"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/imports"
	"github.com/anton-dev-telecom/sim-registry/internal/version"
)

// installFakePGDump устанавливает исполняемый скрипт PG_DUMP, который создаёт
// файл резервной копии по аргументу -f без обращения к PostgreSQL.
func installFakePGDump(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "pg_dump")
	body := "#!/bin/sh\nout=\"\"\nwhile [ $# -gt 0 ]; do\n" +
		"  if [ \"$1\" = \"-f\" ]; then\n    out=\"$2\"\n    shift 2\n  else\n    shift\n  fi\n" +
		"done\nprintf 'dump' > \"$out\"\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PG_DUMP", script)
}

// TestAuthServiceUsesInjectedDB проверяет auth.Service и LoadActorWithDB с
// явно переданным *sql.DB при core.DB == nil.
func TestAuthServiceUsesInjectedDB(t *testing.T) {
	withoutGlobalDB(t)
	ctx := context.Background()
	now := time.Now()
	cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
		"FROM staff ORDER BY login": {{"operator", "Оператор", "", true, false, false}},
		"FROM roles ORDER BY name":  {{"Оператор", "{create}"}},
		"FROM sessions WHERE":       {{"abcdef0123456789abcd", "operator", "127.0.0.1", now, now, true}},
	}}
	db := openStubDB(t, cfg)
	svc := auth.Service{DB: db}
	out, err := svc.AdminOverview(ctx, core.Actor{Login: "admin", Rights: []string{"users"}}, "tok")
	if err != nil {
		t.Fatalf("AdminOverview: %v", err)
	}
	if len(out.Users) != 1 || len(out.Roles) != 1 || len(out.Sessions) != 1 {
		t.Fatalf("AdminOverview = %#v", out)
	}
	if len(cfg.recordedQueries()) != 3 {
		t.Fatalf("queries = %d, want 3", len(cfg.recordedQueries()))
	}

	if err := svc.Logout(ctx, core.Actor{Login: "operator", IP: "127.0.0.1"}, "tok"); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if cfg.commits.Load() != 1 || cfg.rollbacks.Load() != 0 {
		t.Fatalf("commits=%d rollbacks=%d, want 1 and 0", cfg.commits.Load(), cfg.rollbacks.Load())
	}
	assertAuditAction(t, cfg.recordedExecs(), "Выход", "operator")

	actorCfg := &stubDBConfig{queryRows: [][]driver.Value{{"operator", "Оператор", "Запад", "{create,edit}", true}}}
	actorDB := openStubDB(t, actorCfg)
	actor, err := auth.LoadActorWithDB(ctx, actorDB, auth.HashToken("raw-token"))
	if err != nil {
		t.Fatalf("LoadActorWithDB: %v", err)
	}
	if actor.Login != "operator" || actor.Dept != "Запад" || len(actor.Rights) != 2 || !actor.OTP {
		t.Fatalf("actor = %#v", actor)
	}
	queries := actorCfg.recordedQueries()
	if len(queries) != 1 || len(queries[0].args) != 1 || queries[0].args[0] != auth.HashToken("raw-token") {
		t.Fatalf("LoadActorWithDB queries = %+v", queries)
	}
}

// TestCardsServiceUsesInjectedDB проверяет cards.Service с явно переданным
// *sql.DB при core.DB == nil для чтения и транзакционной записи.
func TestCardsServiceUsesInjectedDB(t *testing.T) {
	withoutGlobalDB(t)
	ctx := context.Background()
	vals := pgTextArray("Связь", "9011111111", "", "", "", "", "", "", "", "", "Активна", "Запад", "")
	cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
		"SELECT count(*) FROM phone_numbers":        {{int64(1)}},
		"SELECT id,version,vals FROM phone_numbers": {{int64(11), int64(4), vals}},
	}}
	db := openStubDB(t, cfg)
	svc := cards.Service{DB: db}
	page, err := svc.Query(ctx, core.Actor{Login: "viewer", Dept: "Запад"}, cards.Search{})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != 11 || page.Items[0].Version != 4 {
		t.Fatalf("page = %#v", page)
	}
	admin := core.Actor{Login: "admin", Rights: []string{"catalog"}}
	if err := svc.CatalogMutate(ctx, admin, "POST", cards.CatalogInput{Col: 4, Name: "МТС"}); err != nil {
		t.Fatalf("CatalogMutate: %v", err)
	}
	if cfg.commits.Load() != 1 || cfg.rollbacks.Load() != 0 {
		t.Fatalf("commits=%d rollbacks=%d, want 1 and 0", cfg.commits.Load(), cfg.rollbacks.Load())
	}
	execs := cfg.recordedExecs()
	assertExecQuery(t, execs, "INSERT INTO operators")
	assertAuditAction(t, execs, "Справочник", "admin")
}

// TestImportsServiceUsesInjectedDB проверяет imports.Service с явно переданным
// *sql.DB при core.DB == nil для чтения истории и применения импорта с копией.
func TestImportsServiceUsesInjectedDB(t *testing.T) {
	withoutGlobalDB(t)
	ctx := context.Background()
	actor := core.Actor{Login: "operator", Dept: "Запад", Rights: []string{"import"}}
	batchCfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
		"FROM import_sessions WHERE": {{"batch-1", "operator", "Запад", time.Now(), "list.xlsx", "add", int64(1), int64(0), int64(0), int64(0), nil}},
	}}
	batchDB := openStubDB(t, batchCfg)
	list, err := (imports.Service{DB: batchDB}).Batches(ctx, actor)
	if err != nil {
		t.Fatalf("Batches: %v", err)
	}
	if len(list) != 1 || list[0].ID != "batch-1" {
		t.Fatalf("batches = %#v", list)
	}
	if len(batchCfg.recordedQueries()) != 1 {
		t.Fatalf("queries = %d, want 1", len(batchCfg.recordedQueries()))
	}

	t.Setenv("BACKUP_DIR", t.TempDir())
	t.Setenv("PRE_IMPORT_BACKUP", "1")
	installFakePGDump(t)
	plan := imports.Plan{
		ID:      "preview-1",
		File:    "list.xlsx",
		Mode:    "add",
		Added:   1,
		Changes: []cards.Card{{ID: 0, Version: 0, V: writeTestRow("Запад")}},
	}
	payload, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	applyCfg := &stubDBConfig{
		queryRowsByMatch: map[string][][]driver.Value{
			"SELECT payload FROM previews": {{string(payload)}},
		},
		execRowsByMatch: map[string]int64{
			"UPDATE phone_numbers n SET": 0,
			"INSERT INTO phone_numbers(": 1,
		},
	}
	applyDB := openStubDB(t, applyCfg)
	if err := (imports.Service{DB: applyDB}).Apply(ctx, actor, "tok", imports.ApplyInput{ID: "preview-1"}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if applyCfg.commits.Load() != 1 || applyCfg.rollbacks.Load() != 0 {
		t.Fatalf("commits=%d rollbacks=%d, want 1 and 0", applyCfg.commits.Load(), applyCfg.rollbacks.Load())
	}
	execs := applyCfg.recordedExecs()
	audit := assertExecQuery(t, execs, "INSERT INTO audit_log(actor,ip,action,detail)")
	if len(audit.args) != 3 || audit.args[0] != "operator" || !strings.HasPrefix(audit.args[2].(string), "SIM-") {
		t.Fatalf("backup audit args = %v", audit.args)
	}
	assertExecQuery(t, execs, "INSERT INTO import_sessions")
}

// TestBackupsServiceUsesInjectedDB проверяет backups.Service с явно переданным
// *sql.DB при core.DB == nil для системного статуса и создания копии администратором
// и отказ 403 для актора только с правом "backup".
func TestBackupsServiceUsesInjectedDB(t *testing.T) {
	withoutGlobalDB(t)
	ctx := context.Background()
	t.Setenv("BACKUP_DIR", t.TempDir())
	installFakePGDump(t)
	actor := core.Actor{Login: "admin", IP: "127.0.0.1", Rights: []string{"*"}}
	cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
		"SELECT current_setting": {{"16.4", int64(4096)}},
	}}
	db := openStubDB(t, cfg)
	svc := backups.Service{DB: db}
	backupOnly := core.Actor{Login: "backup-only", IP: "127.0.0.1", Rights: []string{"backup"}}
	if _, err := svc.System(ctx, backupOnly); err == nil {
		t.Fatal("System allowed actor with only backup right")
	} else if p, ok := err.(core.Problem); !ok || p.Code != 403 {
		t.Fatalf("System error for backup-only actor = %v, want 403 Problem", err)
	}
	if _, err := svc.Backup(ctx, backupOnly); err == nil {
		t.Fatal("Backup allowed actor with only backup right")
	} else if p, ok := err.(core.Problem); !ok || p.Code != 403 {
		t.Fatalf("Backup error for backup-only actor = %v, want 403 Problem", err)
	}
	if len(cfg.recordedQueries()) != 0 || len(cfg.recordedExecs()) != 0 {
		t.Fatal("backup-only actor must not reach DB")
	}
	prevVersion := version.Version
	version.Version = "1.2.3-test"
	t.Cleanup(func() { version.Version = prevVersion })
	status, err := svc.System(ctx, actor)
	if err != nil {
		t.Fatalf("System: %v", err)
	}
	if status.Version != "16.4" || status.Size != 4096 || status.AppVersion != "1.2.3-test" {
		t.Fatalf("status = %#v", status)
	}
	if len(cfg.recordedQueries()) != 1 {
		t.Fatalf("queries = %d, want 1", len(cfg.recordedQueries()))
	}
	res, err := svc.Backup(ctx, actor)
	if err != nil {
		t.Fatalf("Backup: %v", err)
	}
	if !strings.HasPrefix(res.Name, "SIM-") || !strings.HasSuffix(res.Name, ".dump") {
		t.Fatalf("backup name = %q", res.Name)
	}
	audit := assertExecQuery(t, cfg.recordedExecs(), "INSERT INTO audit_log(actor,ip,action,detail)")
	if len(audit.args) != 3 || audit.args[0] != "admin" || audit.args[1] != "127.0.0.1" || audit.args[2] != res.Name {
		t.Fatalf("backup audit args = %v", audit.args)
	}
}

// TestServicesFallbackToGlobalDB проверяет прежний fallback сервисов на core.DB
// при пустом поле DB.
func TestServicesFallbackToGlobalDB(t *testing.T) {
	ctx := context.Background()
	t.Setenv("BACKUP_DIR", t.TempDir())
	t.Run("auth", func(t *testing.T) {
		cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
			"FROM staff ORDER BY login": {{"operator", "Оператор", "", true, false, false}},
			"FROM roles ORDER BY name":  {{"Оператор", "{create}"}},
			"FROM sessions WHERE":       {{"id", "operator", "127.0.0.1", time.Now(), time.Now(), true}},
		}}
		useStubDB(t, cfg)
		if _, err := (auth.Service{}).AdminOverview(ctx, core.Actor{Login: "admin", Rights: []string{"users"}}, "tok"); err != nil {
			t.Fatalf("fallback auth: %v", err)
		}
	})
	t.Run("cards", func(t *testing.T) {
		cfg := &stubDBConfig{queryRows: [][]driver.Value{}}
		useStubDB(t, cfg)
		if _, err := (cards.Service{}).Values(ctx, core.Actor{Login: "viewer"}, 0, ""); err != nil {
			t.Fatalf("fallback cards: %v", err)
		}
		if len(cfg.recordedQueries()) != 1 {
			t.Fatalf("fallback cards queries = %d", len(cfg.recordedQueries()))
		}
	})
	t.Run("imports", func(t *testing.T) {
		cfg := &stubDBConfig{}
		useStubDB(t, cfg)
		if _, err := (imports.Service{}).Batches(ctx, core.Actor{Login: "operator", Rights: []string{"import"}}); err != nil {
			t.Fatalf("fallback imports: %v", err)
		}
		if len(cfg.recordedQueries()) != 1 {
			t.Fatalf("fallback imports queries = %d", len(cfg.recordedQueries()))
		}
	})
	t.Run("backups", func(t *testing.T) {
		cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
			"SELECT current_setting": {{"16.4", int64(2048)}},
		}}
		useStubDB(t, cfg)
		if _, err := (backups.Service{}).System(ctx, core.Actor{Login: "admin", Rights: []string{"*"}}); err != nil {
			t.Fatalf("fallback backups: %v", err)
		}
	})
}
