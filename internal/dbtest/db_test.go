package dbtest

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/pressly/goose/v3"

	"github.com/anton-dev-telecom/sim-registry/internal/auth"
	"github.com/anton-dev-telecom/sim-registry/internal/cards"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/imports"
)

// TestMigrationsAndTriggers проверяет версию Goose, запись аудита и назначений,
// а также запрет изменения audit_log.
func TestMigrationsAndTriggers(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	actor := testActor()
	svc := cards.Service{DB: db}

	if got := countRows(t, db, "SELECT max(version_id) FROM goose_db_version"); got != 5 {
		t.Fatalf("goose version = %d, want 5", got)
	}
	if got := countRows(t, db, "SELECT count(*) FROM goose_db_version WHERE is_applied AND version_id>0"); got != 5 {
		t.Fatalf("applied migrations = %d, want 5", got)
	}
	var setupCompleted string
	if err := db.QueryRowContext(ctx, "SELECT value FROM app_settings WHERE key='setup_completed'").Scan(&setupCompleted); err != nil {
		t.Fatalf("load setup_completed: %v", err)
	}
	if setupCompleted != "false" {
		t.Fatalf("setup_completed = %q, want %q", setupCompleted, "false")
	}

	row := testRow("9010000001", "89000000000000000001")
	if err := svc.Save(ctx, actor, cards.Card{V: row}, false); err != nil {
		t.Fatalf("Save create: %v", err)
	}
	created, ok := cardByPhone(t, db, row[1])
	if !ok {
		t.Fatal("created card not found")
	}

	var action, auditActor, auditIP, detail, dept string
	var numberID, version sql.NullInt64
	var previous, current []string
	var batch sql.NullString
	err := db.QueryRowContext(ctx, "SELECT action,actor,ip,detail,dept,number_id,version,previous,current_vals,batch FROM audit_log ORDER BY id LIMIT 1").
		Scan(&action, &auditActor, &auditIP, &detail, &dept, &numberID, &version, pq.Array(&previous), pq.Array(&current), &batch)
	if err != nil {
		t.Fatalf("load audit row: %v", err)
	}
	if action != "Добавление" || auditActor != actor.Login || auditIP != actor.IP || detail != row[1] || dept != row[11] {
		t.Fatalf("audit row = action=%q actor=%q ip=%q detail=%q dept=%q", action, auditActor, auditIP, detail, dept)
	}
	if !numberID.Valid || numberID.Int64 != created.ID || !version.Valid || version.Int64 != 1 {
		t.Fatalf("audit number/version = %v/%v, want %d/1", numberID, version, created.ID)
	}
	if previous != nil {
		t.Fatalf("audit previous = %v, want nil", previous)
	}
	if len(current) != 13 || current[1] != row[1] || current[2] != row[2] {
		t.Fatalf("audit current = %v", current)
	}
	if batch.Valid {
		t.Fatalf("audit batch = %q, want NULL", batch.String)
	}

	var assignPhone, assignICC, assignActor, assignDept string
	var released sql.NullTime
	if err := db.QueryRowContext(ctx, "SELECT phone,icc,actor,dept,released FROM sim_assignments WHERE number_id=$1", created.ID).
		Scan(&assignPhone, &assignICC, &assignActor, &assignDept, &released); err != nil {
		t.Fatalf("load assignment: %v", err)
	}
	if assignPhone != row[1] || assignICC != row[2] || assignActor != actor.Login || assignDept != row[11] || released.Valid {
		t.Fatalf("assignment = phone=%q icc=%q actor=%q dept=%q released=%v", assignPhone, assignICC, assignActor, assignDept, released)
	}

	updated := created
	updated.V[2] = "89000000000000000002"
	updated.V[8] = "Изменение"
	if err := svc.Save(ctx, actor, updated, true); err != nil {
		t.Fatalf("Save update: %v", err)
	}
	if got := countRows(t, db, "SELECT count(*) FROM sim_assignments WHERE number_id=$1", created.ID); got != 2 {
		t.Fatalf("assignments = %d, want 2", got)
	}
	if got := countRows(t, db, "SELECT count(*) FROM sim_assignments WHERE number_id=$1 AND released IS NOT NULL AND icc=$2", created.ID, row[2]); got != 1 {
		t.Fatalf("released old assignments = %d, want 1", got)
	}
	if got := countRows(t, db, "SELECT count(*) FROM sim_assignments WHERE number_id=$1 AND released IS NULL AND icc=$2", created.ID, updated.V[2]); got != 1 {
		t.Fatalf("active new assignments = %d, want 1", got)
	}
	if got := countRows(t, db, "SELECT count(*) FROM audit_log WHERE action='Изменение' AND number_id=$1 AND version=2", created.ID); got != 1 {
		t.Fatalf("update audit rows = %d, want 1", got)
	}

	immutable := []struct {
		name  string
		query string
	}{
		{name: "update", query: "UPDATE audit_log SET detail='changed' WHERE id=(SELECT min(id) FROM audit_log)"},
		{name: "delete", query: "DELETE FROM audit_log WHERE id=(SELECT min(id) FROM audit_log)"},
		{name: "truncate", query: "TRUNCATE audit_log"},
	}
	for _, tc := range immutable {
		t.Run(tc.name, func(t *testing.T) {
			_, err := db.ExecContext(ctx, tc.query)
			if err == nil || !strings.Contains(err.Error(), "immutable audit") {
				t.Fatalf("Exec(%s) error = %v, want immutable audit", tc.name, err)
			}
		})
	}
	if got := countRows(t, db, "SELECT count(*) FROM audit_log"); got != 2 {
		t.Fatalf("audit rows after forbidden writes = %d, want 2", got)
	}
}

// TestMigrationAppSettingsExistingStaff проверяет, что миграция 004 задаёт
// setup_completed = 'true', если таблица staff уже содержит сотрудника,
// и удаляет app_settings при откате.
func TestMigrationAppSettingsExistingStaff(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS(filepath.Join("..", "..", "migrations")))
	if err != nil {
		t.Fatalf("goose provider: %v", err)
	}
	if _, err := provider.DownTo(ctx, 3); err != nil {
		t.Fatalf("goose down to 3: %v", err)
	}
	if got := countRows(t, db, "SELECT count(*) FROM pg_tables WHERE schemaname=current_schema() AND tablename='app_settings'"); got != 0 {
		t.Fatalf("app_settings tables after down to 3 = %d, want 0", got)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO staff (login, pass, role) VALUES ($1, $2, $3)", "existing-admin", "hash", "Администратор"); err != nil {
		t.Fatalf("insert staff: %v", err)
	}
	if _, err := provider.UpTo(ctx, 4); err != nil {
		t.Fatalf("goose up to 4: %v", err)
	}
	var setupCompleted string
	if err := db.QueryRowContext(ctx, "SELECT value FROM app_settings WHERE key='setup_completed'").Scan(&setupCompleted); err != nil {
		t.Fatalf("load setup_completed: %v", err)
	}
	if setupCompleted != "true" {
		t.Fatalf("setup_completed = %q, want %q", setupCompleted, "true")
	}
}

// TestCards проверяет создание, изменение, конфликт версии, массовую правку и
// полный откат массовой правки при ошибке одной строки.
func TestCards(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	actor := testActor()
	svc := cards.Service{DB: db}

	row1 := testRow("9011111111", "89000000000000111111")
	if err := svc.Save(ctx, actor, cards.Card{V: row1}, false); err != nil {
		t.Fatalf("Save create first: %v", err)
	}
	first, ok := cardByPhone(t, db, row1[1])
	if !ok || first.Version != 1 {
		t.Fatalf("first card = %#v, found=%t", first, ok)
	}
	page, err := svc.Query(ctx, actor, cards.Search{})
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != first.ID {
		t.Fatalf("Query page = %#v", page)
	}

	modified := first
	modified.V[2] = "89000000000000222222"
	modified.V[8] = "Обновлено"
	if err := svc.Save(ctx, actor, modified, true); err != nil {
		t.Fatalf("Save update: %v", err)
	}
	afterUpdate, ok := cardByPhone(t, db, row1[1])
	if !ok || afterUpdate.Version != 2 || afterUpdate.V[2] != modified.V[2] || afterUpdate.V[8] != "Обновлено" {
		t.Fatalf("updated card = %#v, found=%t", afterUpdate, ok)
	}

	stale := cards.Card{ID: first.ID, Version: 1, V: afterUpdate.V}
	stale.V[8] = "Конфликт"
	err = svc.Save(ctx, actor, stale, true)
	requireProblem(t, err, 409, "Карточка изменилась или недоступна. Обновите список.")
	still, ok := cardByPhone(t, db, row1[1])
	if !ok || still.Version != 2 || still.V[8] != "Обновлено" {
		t.Fatalf("card after version conflict = %#v, found=%t", still, ok)
	}

	row2 := testRow("9022222222", "89000000000000333333")
	if err := svc.Save(ctx, actor, cards.Card{V: row2}, false); err != nil {
		t.Fatalf("Save create second: %v", err)
	}
	second, ok := cardByPhone(t, db, row2[1])
	if !ok || second.Version != 1 {
		t.Fatalf("second card = %#v, found=%t", second, ok)
	}

	bulkInput := cards.BulkInput{
		Cards: []cards.Card{
			{ID: afterUpdate.ID, Version: afterUpdate.Version},
			{ID: second.ID, Version: second.Version},
		},
		Field: 8,
		Value: "Массово",
	}
	if err := svc.Bulk(ctx, actor, bulkInput); err != nil {
		t.Fatalf("Bulk: %v", err)
	}
	bulkFirst, ok := cardByPhone(t, db, row1[1])
	if !ok || bulkFirst.Version != 3 || bulkFirst.V[8] != "Массово" {
		t.Fatalf("bulk first = %#v, found=%t", bulkFirst, ok)
	}
	bulkSecond, ok := cardByPhone(t, db, row2[1])
	if !ok || bulkSecond.Version != 2 || bulkSecond.V[8] != "Массово" {
		t.Fatalf("bulk second = %#v, found=%t", bulkSecond, ok)
	}
	if got := countRows(t, db, "SELECT count(*) FROM audit_log WHERE action='Массовое изменение' AND batch IS NULL"); got != 2 {
		t.Fatalf("bulk audit rows = %d, want 2", got)
	}
	auditBefore := countRows(t, db, "SELECT count(*) FROM audit_log")

	err = svc.Bulk(ctx, actor, cards.BulkInput{
		Cards: []cards.Card{
			{ID: bulkFirst.ID, Version: bulkFirst.Version},
			{ID: bulkSecond.ID, Version: bulkSecond.Version + 10},
		},
		Field: 10,
		Value: "Блокировка",
	})
	requireProblem(t, err, 409, "Карточка изменилась или недоступна. Обновите список.")
	rolledFirst, ok := cardByPhone(t, db, row1[1])
	if !ok || rolledFirst.Version != bulkFirst.Version || rolledFirst.V[10] != "Активна" {
		t.Fatalf("first card after stale bulk = %#v, found=%t", rolledFirst, ok)
	}
	rolledSecond, ok := cardByPhone(t, db, row2[1])
	if !ok || rolledSecond.Version != bulkSecond.Version || rolledSecond.V[10] != "Активна" {
		t.Fatalf("second card after stale bulk = %#v, found=%t", rolledSecond, ok)
	}
	if got := countRows(t, db, "SELECT count(*) FROM audit_log"); got != auditBefore {
		t.Fatalf("audit rows after stale bulk = %d, want %d", got, auditBefore)
	}

	// Дубликат ID проходит проверки до записи, но UPDATE затрагивает меньше
	// строк, чем элементов списка. Ошибка 409 должна откатить уже выполненные
	// изменения и записи аудита.
	err = svc.Bulk(ctx, actor, cards.BulkInput{
		Cards: []cards.Card{
			{ID: bulkFirst.ID, Version: bulkFirst.Version},
			{ID: bulkFirst.ID, Version: bulkFirst.Version},
		},
		Field: 8,
		Value: "Дубликат",
	})
	requireProblem(t, err, 409, "Карточки изменились. Обновите список, изменения не сохранены.")
	rolledFirst, ok = cardByPhone(t, db, row1[1])
	if !ok || rolledFirst.Version != bulkFirst.Version || rolledFirst.V[8] != "Массово" {
		t.Fatalf("first card after failed bulk = %#v, found=%t", rolledFirst, ok)
	}
	if got := countRows(t, db, "SELECT count(*) FROM audit_log"); got != auditBefore {
		t.Fatalf("audit rows after failed bulk = %d, want %d", got, auditBefore)
	}
}

// TestImports проверяет Preview, Apply без резервной копии, Undo, запись
// import_sessions, связь аудита через batch, отказ отката после правки и
// повторный Apply.
func TestImports(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	backupDir := t.TempDir()
	t.Setenv("PRE_IMPORT_BACKUP", "0")
	t.Setenv("BACKUP_DIR", backupDir)
	actor := testActor()
	token := auth.HashToken("import-session")
	svc := imports.Service{DB: db}

	row := testRow("9030000001", "89000000000000555555")
	data := buildXLSX(t, [][]string{cards.Fields, append([]string(nil), row[:]...)})
	preview, err := svc.Preview(ctx, actor, token, imports.PreviewInput{
		FileName: "list.xlsx",
		FileSize: int64(len(data)),
		FileData: data,
		Mapping:  allColumnsMapping,
		Mode:     "add",
	})
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if preview.ID == "" || preview.Added != 1 || preview.Changed != 0 || preview.Errors != 0 || preview.Duplicates != 0 || len(preview.Sample) != 1 {
		t.Fatalf("Preview result = %#v", preview)
	}
	if got := countRows(t, db, "SELECT count(*) FROM previews WHERE id=$1 AND owner_hash=$2", preview.ID, token); got != 1 {
		t.Fatalf("stored previews = %d, want 1", got)
	}
	if got := countRows(t, db, "SELECT count(*) FROM audit_log WHERE action='Проверка импорта' AND detail=$1", "list.xlsx"); got != 1 {
		t.Fatalf("preview audit rows = %d, want 1", got)
	}

	if err := svc.Apply(ctx, actor, token, imports.ApplyInput{ID: preview.ID}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	created, ok := cardByPhone(t, db, row[1])
	if !ok || created.Version != 1 || created.V[2] != row[2] || created.V[11] != row[11] {
		t.Fatalf("imported card = %#v, found=%t", created, ok)
	}
	if got := countRows(t, db, "SELECT count(*) FROM previews WHERE id=$1", preview.ID); got != 0 {
		t.Fatalf("previews after Apply = %d, want 0", got)
	}
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		t.Fatalf("ReadDir backup dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("backup files = %d, want 0", len(entries))
	}

	var batchActor, batchDept, filename, mode string
	var added, changed, skipped, fixed int
	var undone sql.NullTime
	err = db.QueryRowContext(ctx, "SELECT actor,dept,filename,mode,added,changed,skipped,fixed,undone FROM import_sessions WHERE id=$1", preview.ID).
		Scan(&batchActor, &batchDept, &filename, &mode, &added, &changed, &skipped, &fixed, &undone)
	if err != nil {
		t.Fatalf("load import_sessions: %v", err)
	}
	if batchActor != actor.Login || batchDept != actor.Dept || filename != "list.xlsx" || mode != "add" || added != 1 || changed != 0 || skipped != 0 || fixed != 0 || undone.Valid {
		t.Fatalf("import_sessions = actor=%q dept=%q file=%q mode=%q added=%d changed=%d skipped=%d fixed=%d undone=%v", batchActor, batchDept, filename, mode, added, changed, skipped, fixed, undone)
	}
	if got := countRows(t, db, "SELECT count(*) FROM audit_log WHERE batch=$1 AND action='Импорт' AND number_id=$2", preview.ID, created.ID); got != 1 {
		t.Fatalf("import audit rows for batch = %d, want 1", got)
	}

	err = svc.Apply(ctx, actor, token, imports.ApplyInput{ID: preview.ID})
	requireProblem(t, err, 400, "Проверьте файл заново. Предпросмотр устарел")
	if got := countRows(t, db, "SELECT count(*) FROM phone_numbers WHERE NOT removed"); got != 1 {
		t.Fatalf("active cards after repeat Apply = %d, want 1", got)
	}
	if got := countRows(t, db, "SELECT count(*) FROM import_sessions"); got != 1 {
		t.Fatalf("import_sessions after repeat Apply = %d, want 1", got)
	}
	if got := countRows(t, db, "SELECT count(*) FROM audit_log WHERE action='Импорт'"); got != 1 {
		t.Fatalf("import audit rows after repeat Apply = %d, want 1", got)
	}

	if err := svc.Undo(ctx, actor, imports.UndoInput{ID: preview.ID}); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if _, ok := cardByPhone(t, db, row[1]); ok {
		t.Fatal("card still active after Undo")
	}
	var removed bool
	var version int64
	if err := db.QueryRowContext(ctx, "SELECT removed,version FROM phone_numbers WHERE id=$1", created.ID).Scan(&removed, &version); err != nil {
		t.Fatalf("load card after Undo: %v", err)
	}
	if !removed || version != 2 {
		t.Fatalf("card after Undo = removed=%t version=%d, want true/2", removed, version)
	}
	if got := countRows(t, db, "SELECT count(*) FROM import_sessions WHERE id=$1 AND undone IS NOT NULL", preview.ID); got != 1 {
		t.Fatalf("undone import_sessions = %d, want 1", got)
	}
	if got := countRows(t, db, "SELECT count(*) FROM audit_log WHERE action='Отмена загрузки' AND detail=$1", preview.ID); got != 1 {
		t.Fatalf("undo audit rows = %d, want 1", got)
	}

	row2 := testRow("9040000002", "89000000000000666666")
	data2 := buildXLSX(t, [][]string{cards.Fields, append([]string(nil), row2[:]...)})
	preview2, err := svc.Preview(ctx, actor, token, imports.PreviewInput{
		FileName: "second.xlsx",
		FileSize: int64(len(data2)),
		FileData: data2,
		Mapping:  allColumnsMapping,
		Mode:     "add",
	})
	if err != nil {
		t.Fatalf("Preview second: %v", err)
	}
	if err := svc.Apply(ctx, actor, token, imports.ApplyInput{ID: preview2.ID}); err != nil {
		t.Fatalf("Apply second: %v", err)
	}
	imported2, ok := cardByPhone(t, db, row2[1])
	if !ok {
		t.Fatal("second imported card not found")
	}
	edited := imported2
	edited.V[8] = "Правка после импорта"
	if err := (cards.Service{DB: db}).Save(ctx, actor, edited, true); err != nil {
		t.Fatalf("edit imported card: %v", err)
	}
	err = svc.Undo(ctx, actor, imports.UndoInput{ID: preview2.ID})
	requireProblem(t, err, 400, "После импорта записи менялись. Откат отменён полностью")
	stillCard, ok := cardByPhone(t, db, row2[1])
	if !ok || stillCard.Version != 2 || stillCard.V[8] != "Правка после импорта" {
		t.Fatalf("card after rejected Undo = %#v, found=%t", stillCard, ok)
	}
	if got := countRows(t, db, "SELECT count(*) FROM import_sessions WHERE id=$1 AND undone IS NULL", preview2.ID); got != 1 {
		t.Fatalf("import_sessions undone after rejected Undo = %d, want 1", got)
	}
	if got := countRows(t, db, "SELECT count(*) FROM audit_log WHERE action='Отмена загрузки' AND detail=$1", preview2.ID); got != 0 {
		t.Fatalf("undo audit rows after rejected Undo = %d, want 0", got)
	}
}

// TestAuthentication проверяет создание первого администратора, вход, отзыв и
// выход сеанса, а также запрет повторного использования TOTP-кода.
func TestAuthentication(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	oldDB := core.DB
	core.DB = db
	t.Cleanup(func() { core.DB = oldDB })
	t.Setenv("PASS_MIN", "12")

	svc := auth.Service{DB: db}
	if err := svc.CreateInitialAdmin(ctx, auth.SetupInput{Login: "admin", Password: "TestPassword123!", IP: "127.0.0.1"}); err != nil {
		t.Fatalf("CreateInitialAdmin: %v", err)
	}
	if got := countRows(t, db, "SELECT count(*) FROM staff WHERE login='admin' AND role='Администратор' AND enabled"); got != 1 {
		t.Fatalf("admin rows = %d, want 1", got)
	}
	var setupCompleted string
	if err := db.QueryRowContext(ctx, "SELECT value FROM app_settings WHERE key='setup_completed'").Scan(&setupCompleted); err != nil {
		t.Fatalf("load setup_completed: %v", err)
	}
	if setupCompleted != "true" {
		t.Fatalf("setup_completed = %q, want %q", setupCompleted, "true")
	}

	login, err := svc.Login(ctx, auth.LoginInput{Login: "admin", Password: "TestPassword123!", IP: "127.0.0.1"})
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if login.Challenge || login.Token == "" {
		t.Fatalf("Login result = %#v", login)
	}
	tokenHash := auth.HashToken(login.Token)
	if got := countRows(t, db, "SELECT count(*) FROM sessions WHERE token=$1 AND login='admin'", tokenHash); got != 1 {
		t.Fatalf("stored hashed session = %d, want 1", got)
	}
	if got := countRows(t, db, "SELECT count(*) FROM sessions WHERE token=$1", login.Token); got != 0 {
		t.Fatalf("raw session token rows = %d, want 0", got)
	}
	if got := countRows(t, db, "SELECT count(*) FROM audit_log WHERE action='Вход' AND actor='admin'"); got != 1 {
		t.Fatalf("login audit rows = %d, want 1", got)
	}
	actor, err := auth.LoadActorWithDB(ctx, db, tokenHash)
	if err != nil {
		t.Fatalf("LoadActorWithDB: %v", err)
	}
	if actor.Login != "admin" || actor.Role != "Администратор" || len(actor.Rights) == 0 {
		t.Fatalf("loaded actor = %#v", actor)
	}
	actor.IP = "127.0.0.1"

	secret := newTOTPSecret(t)
	code := totpCode(t, secret, time.Now().Unix()/30)
	if err := svc.UpdateOTP(ctx, actor, tokenHash, auth.OTPInput{Code: code, Secret: secret, Password: "TestPassword123!"}); err != nil {
		t.Fatalf("UpdateOTP: %v", err)
	}
	challenge, err := svc.Login(ctx, auth.LoginInput{Login: "admin", Password: "TestPassword123!", IP: "127.0.0.1"})
	if err != nil {
		t.Fatalf("Login challenge: %v", err)
	}
	if !challenge.Challenge || challenge.Token != "" {
		t.Fatalf("Login challenge result = %#v", challenge)
	}
	otpLogin, err := svc.Login(ctx, auth.LoginInput{Login: "admin", Password: "TestPassword123!", Code: code, IP: "127.0.0.1"})
	if err != nil {
		t.Fatalf("Login with TOTP: %v", err)
	}
	if otpLogin.Challenge || otpLogin.Token == "" {
		t.Fatalf("Login with TOTP result = %#v", otpLogin)
	}
	otpTokenHash := auth.HashToken(otpLogin.Token)
	if got := countRows(t, db, "SELECT count(*) FROM sessions WHERE login='admin'"); got != 2 {
		t.Fatalf("sessions after TOTP login = %d, want 2", got)
	}

	_, err = svc.Login(ctx, auth.LoginInput{Login: "admin", Password: "TestPassword123!", Code: code, IP: "127.0.0.1"})
	requireProblem(t, err, 401, "Проверьте логин, пароль и одноразовый код")
	if got := countRows(t, db, "SELECT count(*) FROM sessions WHERE login='admin'"); got != 2 {
		t.Fatalf("sessions after TOTP replay = %d, want 2", got)
	}
	if got := countRows(t, db, "SELECT count(*) FROM audit_log WHERE action='Вход отклонён' AND actor='admin'"); got != 1 {
		t.Fatalf("rejected login audit rows = %d, want 1", got)
	}

	if err := svc.RevokeSession(ctx, actor, otpTokenHash[:20]); err != nil {
		t.Fatalf("RevokeSession: %v", err)
	}
	if got := countRows(t, db, "SELECT count(*) FROM sessions WHERE token=$1", otpTokenHash); got != 0 {
		t.Fatalf("revoked session rows = %d, want 0", got)
	}
	if got := countRows(t, db, "SELECT count(*) FROM audit_log WHERE action='Завершение сеанса' AND detail='admin'"); got != 1 {
		t.Fatalf("revoke audit rows = %d, want 1", got)
	}
	_, err = auth.LoadActorWithDB(ctx, db, otpTokenHash)
	requireProblem(t, err, 401, "Сеанс завершён")
	err = svc.RevokeSession(ctx, actor, otpTokenHash[:20])
	requireProblem(t, err, 400, "Сеанс не найден")

	if err := svc.Logout(ctx, actor, tokenHash); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if got := countRows(t, db, "SELECT count(*) FROM sessions WHERE login='admin'"); got != 0 {
		t.Fatalf("sessions after Logout = %d, want 0", got)
	}
	if got := countRows(t, db, "SELECT count(*) FROM audit_log WHERE action='Выход' AND actor='admin'"); got != 1 {
		t.Fatalf("logout audit rows = %d, want 1", got)
	}
	_, err = auth.LoadActorWithDB(ctx, db, tokenHash)
	requireProblem(t, err, 401, "Сеанс завершён")
}
