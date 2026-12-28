package auth

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/anton-dev-telecom/sim-registry/internal/core"
)

// TestNormalizeLogin проверяет общую нормализацию и валидацию логина.
func TestNormalizeLogin(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
		ok    bool
	}{
		{name: "trim and lower", input: "  Admin  ", want: "admin", ok: true},
		{name: "tabs and newlines", input: "\tROOT\n", want: "root", ok: true},
		{name: "unicode lower", input: "ИВАНОВ", want: "иванов", ok: true},
		{name: "punctuation allowed", input: "ivanov.petrov-1", want: "ivanov.petrov-1", ok: true},
		{name: "max length 120", input: strings.Repeat("a", 120), want: strings.Repeat("a", 120), ok: true},
		{name: "empty", input: "", ok: false},
		{name: "spaces only", input: "    ", ok: false},
		{name: "control whitespace only", input: "\t\n", ok: false},
		{name: "too long 121", input: strings.Repeat("a", 121), ok: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := normalizeLogin(tc.input)
			if ok != tc.ok || (tc.ok && got != tc.want) {
				t.Fatalf("normalizeLogin(%q) = (%q, %t), want (%q, %t)", tc.input, got, ok, tc.want, tc.ok)
			}
		})
	}
}

// TestLoginSharedLoginValidation проверяет, что Login использует общую проверку
// логина (пустой логин тоже отклоняется с 400 до обращения к БД), а SaveUser
// сохраняет прежний код и сообщение 403.
func TestLoginSharedLoginValidation(t *testing.T) {
	prevDB := core.DB
	core.DB = nil
	t.Cleanup(func() { core.DB = prevDB })

	svc := Service{}
	ctx := context.Background()
	for _, login := range []string{"", "   ", "\t\n", strings.Repeat("a", 121)} {
		_, err := svc.Login(ctx, LoginInput{Login: login, Password: "secret"})
		assertProblem(t, err, 400, "Проверьте длину данных")
	}

	actor := core.Actor{Login: "admin", Role: "Администратор", Rights: []string{"*"}}
	for _, login := range []string{"", "   ", strings.Repeat("a", 121)} {
		assertProblem(t, svc.SaveUser(ctx, actor, UserInput{Login: login, Role: "Инженер"}), 403, "Нет доступа к этой операции")
	}
}

// TestCreateInitialAdminInputValidation проверяет валидацию логина и пароля
// в CreateInitialAdmin до обращения к БД.
func TestCreateInitialAdminInputValidation(t *testing.T) {
	prevDB := core.DB
	core.DB = nil
	t.Cleanup(func() { core.DB = prevDB })
	t.Setenv("PASS_MIN", "12")

	svc := Service{}
	ctx := context.Background()

	for _, login := range []string{"", "   ", "\t", strings.Repeat("a", 121)} {
		err := svc.CreateInitialAdmin(ctx, SetupInput{Login: login, Password: "InitialPassword123!"})
		assertProblem(t, err, 400, "Проверьте логин")
	}

	// Граничный логин длиной 120 проходит проверку логина и доходит до проверки пароля.
	err := svc.CreateInitialAdmin(ctx, SetupInput{Login: strings.Repeat("A", 120), Password: "short"})
	assertProblem(t, err, 400, "Пароль от 12 символов до 256 байт")

	for _, password := range []string{"", "short", strings.Repeat("p", 257), strings.Repeat("я", 129)} {
		err := svc.CreateInitialAdmin(ctx, SetupInput{Login: "root", Password: password})
		assertProblem(t, err, 400, "Пароль от 12 символов до 256 байт")
	}

	t.Setenv("PASS_MIN", "16")
	err = svc.CreateInitialAdmin(ctx, SetupInput{Login: "root", Password: strings.Repeat("p", 15)})
	assertProblem(t, err, 400, "Пароль от 16 символов до 256 байт")
}

// setupStubCall — одно событие тестового подключения БД (begin/exec/query/commit/rollback).
type setupStubCall struct {
	kind  string
	query string
	args  []any
}

// setupStubState — разделяемое состояние тестовой БД для проверки порядка запросов
// и результатов транзакции без реального PostgreSQL.
type setupStubState struct {
	setupRequired bool
	queryErr      error
	execErrOn     string
	execErr       error
	calls         []setupStubCall
}

// setupStubConnector — driver.Connector для sql.OpenDB без глобальной регистрации драйвера.
type setupStubConnector struct{ state *setupStubState }

func (c setupStubConnector) Connect(context.Context) (driver.Conn, error) {
	return &setupStubConn{state: c.state}, nil
}

func (c setupStubConnector) Driver() driver.Driver { return setupStubDriver{state: c.state} }

// setupStubDriver — минимальный driver.Driver для setupStubConnector.
type setupStubDriver struct{ state *setupStubState }

func (d setupStubDriver) Open(string) (driver.Conn, error) {
	return &setupStubConn{state: d.state}, nil
}

// setupStubConn — тестовое соединение database/sql с поддержкой транзакций и запросов.
type setupStubConn struct{ state *setupStubState }

func (c *setupStubConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare not supported")
}

func (c *setupStubConn) Close() error { return nil }

func (c *setupStubConn) Begin() (driver.Tx, error) {
	c.state.calls = append(c.state.calls, setupStubCall{kind: "begin"})
	return &setupStubTx{state: c.state}, nil
}

func (c *setupStubConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.state.calls = append(c.state.calls, setupStubCall{kind: "exec", query: query, args: positionalValues(args)})
	if c.state.execErr != nil && (c.state.execErrOn == "" || strings.Contains(query, c.state.execErrOn)) {
		return nil, c.state.execErr
	}
	return driver.RowsAffected(1), nil
}

func (c *setupStubConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.state.calls = append(c.state.calls, setupStubCall{kind: "query", query: query, args: positionalValues(args)})
	if c.state.queryErr != nil {
		return nil, c.state.queryErr
	}
	return &setupStubRows{value: c.state.setupRequired}, nil
}

// setupStubTx — тестовая транзакция, записывающая commit/rollback в общий журнал.
type setupStubTx struct{ state *setupStubState }

func (t *setupStubTx) Commit() error {
	t.state.calls = append(t.state.calls, setupStubCall{kind: "commit"})
	return nil
}

func (t *setupStubTx) Rollback() error {
	t.state.calls = append(t.state.calls, setupStubCall{kind: "rollback"})
	return nil
}

// setupStubRows — однострочный результат с одним булевым столбцом.
type setupStubRows struct {
	value bool
	done  bool
}

func (r *setupStubRows) Columns() []string { return []string{"setup_required"} }
func (r *setupStubRows) Close() error      { return nil }

func (r *setupStubRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0] = r.value
	return nil
}

func positionalValues(args []driver.NamedValue) []any {
	out := make([]any, len(args))
	for i, a := range args {
		out[i] = a.Value
	}
	return out
}

func openSetupStubDB(t *testing.T, state *setupStubState) *sql.DB {
	t.Helper()
	db := sql.OpenDB(setupStubConnector{state: state})
	t.Cleanup(func() { db.Close() })
	return db
}

// TestSetupRequiredUnit проверяет SetupRequired на тестовом соединении БД,
// включая нормализацию ошибки запроса.
func TestSetupRequiredUnit(t *testing.T) {
	ctx := context.Background()
	for _, want := range []bool{true, false} {
		state := &setupStubState{setupRequired: want}
		db := openSetupStubDB(t, state)
		got, err := (Service{DB: db}).SetupRequired(ctx)
		if err != nil || got != want {
			t.Fatalf("SetupRequired = (%t, %v), want (%t, nil)", got, err, want)
		}
		if len(state.calls) != 1 || state.calls[0].kind != "query" || !strings.Contains(state.calls[0].query, "app_settings") || !strings.Contains(state.calls[0].query, "staff") {
			t.Fatalf("unexpected SetupRequired calls: %+v", state.calls)
		}
	}

	cause := errors.New("secret connection failure")
	state := &setupStubState{queryErr: cause}
	db := openSetupStubDB(t, state)
	got, err := (Service{DB: db}).SetupRequired(ctx)
	assertProblem(t, err, 500, core.ErrMsgInternal)
	if got || !errors.Is(err, cause) {
		t.Fatalf("SetupRequired error = got=%t err=%v, want got=false and wrapped cause", got, err)
	}
}

// TestCreateInitialAdminRepeatRejected проверяет откат транзакции и ошибку 409
// при повторной настройке (setupRequired == false внутри транзакции).
func TestCreateInitialAdminRepeatRejected(t *testing.T) {
	t.Setenv("PASS_MIN", "12")
	state := &setupStubState{setupRequired: false}
	db := openSetupStubDB(t, state)

	err := (Service{DB: db}).CreateInitialAdmin(context.Background(), SetupInput{
		Login: "root", Password: "InitialPassword123!", IP: "192.0.2.10",
	})
	assertProblem(t, err, 409, "Первичная настройка уже выполнена")

	var kinds []string
	for _, c := range state.calls {
		kinds = append(kinds, c.kind)
		if strings.Contains(c.query, "INSERT INTO staff") || (strings.Contains(c.query, "app_settings") && c.kind == "exec") || strings.Contains(c.query, "audit_log") {
			t.Fatalf("unexpected write on rejected setup: %q", c.query)
		}
	}
	wantKinds := []string{"begin", "exec", "exec", "query", "rollback"}
	if strings.Join(kinds, ",") != strings.Join(wantKinds, ",") {
		t.Fatalf("call order = %v, want %v", kinds, wantKinds)
	}
	if !strings.Contains(state.calls[2].query, "pg_advisory_xact_lock(319127)") {
		t.Fatalf("advisory lock must precede state check: %+v", state.calls)
	}
}

// TestCreateInitialAdminSuccessUnit проверяет успешный сценарий транзакции:
// актор, блокировку, порядок записей, поля staff и аргументы аудита.
func TestCreateInitialAdminSuccessUnit(t *testing.T) {
	t.Setenv("PASS_MIN", "12")
	state := &setupStubState{setupRequired: true}
	db := openSetupStubDB(t, state)

	const password = "InitialPassword123!"
	err := (Service{DB: db}).CreateInitialAdmin(context.Background(), SetupInput{
		Login: "  Root  ", Password: password, IP: "192.0.2.55",
	})
	if err != nil {
		t.Fatalf("CreateInitialAdmin: %v", err)
	}

	var kinds []string
	for _, c := range state.calls {
		kinds = append(kinds, c.kind)
	}
	wantKinds := []string{"begin", "exec", "exec", "query", "exec", "exec", "exec", "commit"}
	if strings.Join(kinds, ",") != strings.Join(wantKinds, ",") {
		t.Fatalf("call order = %v, want %v", kinds, wantKinds)
	}

	setActor := state.calls[1]
	if !strings.Contains(setActor.query, "set_config('app.actor'") || len(setActor.args) != 2 || setActor.args[0] != "root" || setActor.args[1] != "192.0.2.55" {
		t.Fatalf("set_config call = %+v", setActor)
	}
	if !strings.Contains(state.calls[2].query, "pg_advisory_xact_lock(319127)") {
		t.Fatalf("advisory lock call = %+v", state.calls[2])
	}
	if !strings.Contains(state.calls[3].query, "app_settings") || !strings.Contains(state.calls[3].query, "staff") {
		t.Fatalf("setup state check query = %q", state.calls[3].query)
	}

	insertStaff := state.calls[4]
	if !strings.Contains(insertStaff.query, "INSERT INTO staff(login,pass,role,dept,enabled,directory)") || len(insertStaff.args) != 6 {
		t.Fatalf("insert staff call = %+v", insertStaff)
	}
	hash, okHash := insertStaff.args[1].(string)
	if insertStaff.args[0] != "root" || !okHash || !strings.HasPrefix(hash, "a2$") || !verify(password, hash) ||
		insertStaff.args[2] != "Администратор" || insertStaff.args[3] != "" || insertStaff.args[4] != true || insertStaff.args[5] != false {
		t.Fatalf("insert staff args = %#v", insertStaff.args)
	}

	settings := state.calls[5]
	if !strings.Contains(settings.query, "app_settings") || !strings.Contains(settings.query, "'setup_completed'") || !strings.Contains(settings.query, "'true'") {
		t.Fatalf("app_settings update call = %+v", settings)
	}

	audit := state.calls[6]
	if !strings.Contains(audit.query, "INSERT INTO audit_log") || len(audit.args) != 5 {
		t.Fatalf("audit call = %+v", audit)
	}
	if audit.args[0] != "root" || audit.args[1] != "192.0.2.55" || audit.args[2] != "Первичная настройка" || audit.args[3] != "root" || audit.args[4] != "" {
		t.Fatalf("audit args = %#v", audit.args)
	}
}

// TestCreateInitialAdminInsertErrorRollsBack проверяет откат при ошибке вставки staff.
func TestCreateInitialAdminInsertErrorRollsBack(t *testing.T) {
	t.Setenv("PASS_MIN", "12")
	cause := errors.New("disk full")
	state := &setupStubState{setupRequired: true, execErrOn: "INSERT INTO staff", execErr: cause}
	db := openSetupStubDB(t, state)

	err := (Service{DB: db}).CreateInitialAdmin(context.Background(), SetupInput{
		Login: "root", Password: "InitialPassword123!", IP: "192.0.2.55",
	})
	assertProblem(t, err, 500, core.ErrMsgInternal)
	if !errors.Is(err, cause) {
		t.Fatalf("original cause lost: %v", err)
	}
	last := state.calls[len(state.calls)-1]
	if last.kind != "rollback" {
		t.Fatalf("last call = %q, want rollback", last.kind)
	}
}
