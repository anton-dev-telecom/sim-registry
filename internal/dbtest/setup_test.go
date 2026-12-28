package dbtest

import (
	"context"
	"errors"
	"testing"

	"github.com/anton-dev-telecom/sim-registry/internal/auth"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
)

// TestInitialSetup проверяет полный сценарий первичной настройки на новой базе:
// SetupRequired, создание произвольного логина, запрет повтора, флаг в app_settings
// и вход созданного администратора через Service.Login.
func TestInitialSetup(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	t.Setenv("PASS_MIN", "12")
	svc := auth.Service{DB: db}

	required, err := svc.SetupRequired(ctx)
	if err != nil || !required {
		t.Fatalf("SetupRequired on fresh schema = (%t, %v), want (true, nil)", required, err)
	}

	const (
		login    = "root"
		password = "InitialPassword123!"
		ip       = "127.0.0.2"
	)
	if err := svc.CreateInitialAdmin(ctx, auth.SetupInput{Login: login, Password: password, IP: ip}); err != nil {
		t.Fatalf("CreateInitialAdmin: %v", err)
	}

	var role, dept string
	var enabled, directory bool
	if err := db.QueryRowContext(ctx, "SELECT role,dept,enabled,directory FROM staff WHERE login=$1", login).Scan(&role, &dept, &enabled, &directory); err != nil {
		t.Fatalf("load created admin: %v", err)
	}
	if role != "Администратор" || dept != "" || !enabled || directory {
		t.Fatalf("created admin = role=%q dept=%q enabled=%t directory=%t", role, dept, enabled, directory)
	}

	var setupCompleted string
	if err := db.QueryRowContext(ctx, "SELECT value FROM app_settings WHERE key='setup_completed'").Scan(&setupCompleted); err != nil {
		t.Fatalf("load setup_completed: %v", err)
	}
	if setupCompleted != "true" {
		t.Fatalf("setup_completed = %q, want %q", setupCompleted, "true")
	}
	if required, err := svc.SetupRequired(ctx); err != nil || required {
		t.Fatalf("SetupRequired after setup = (%t, %v), want (false, nil)", required, err)
	}
	if got := countRows(t, db, "SELECT count(*) FROM audit_log WHERE action='Первичная настройка' AND actor=$1 AND ip=$2 AND detail=$1", login, ip); got != 1 {
		t.Fatalf("setup audit rows = %d, want 1", got)
	}

	err = svc.CreateInitialAdmin(ctx, auth.SetupInput{Login: "second", Password: password, IP: ip})
	requireProblem(t, err, 409, "Первичная настройка уже выполнена")
	if got := countRows(t, db, "SELECT count(*) FROM staff"); got != 1 {
		t.Fatalf("staff rows after repeat setup = %d, want 1", got)
	}
	if got := countRows(t, db, "SELECT count(*) FROM audit_log WHERE action='Первичная настройка'"); got != 1 {
		t.Fatalf("setup audit rows after repeat = %d, want 1", got)
	}

	res, err := svc.Login(ctx, auth.LoginInput{Login: login, Password: password, IP: ip})
	if err != nil {
		t.Fatalf("Login with initial admin: %v", err)
	}
	if res.Challenge || res.Token == "" {
		t.Fatalf("Login result = %#v, want token without challenge", res)
	}
	actor, err := auth.LoadActorWithDB(ctx, db, auth.HashToken(res.Token))
	if err != nil {
		t.Fatalf("LoadActorWithDB: %v", err)
	}
	if actor.Login != login || actor.Role != "Администратор" || !auth.Can(actor, "*") {
		t.Fatalf("loaded actor = %#v, want root Администратор with '*' right", actor)
	}
}

// TestInitialSetupNormalizationAndPasswordPolicy проверяет нормализацию логина
// и политику пароля CreateInitialAdmin на реальной БД.
func TestInitialSetupNormalizationAndPasswordPolicy(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	t.Setenv("PASS_MIN", "12")
	svc := auth.Service{DB: db}

	err := svc.CreateInitialAdmin(ctx, auth.SetupInput{Login: "  Root  ", Password: "short", IP: "127.0.0.3"})
	requireProblem(t, err, 400, "Пароль от 12 символов до 256 байт")
	if got := countRows(t, db, "SELECT count(*) FROM staff"); got != 0 {
		t.Fatalf("staff rows after invalid password = %d, want 0", got)
	}
	if required, err := svc.SetupRequired(ctx); err != nil || !required {
		t.Fatalf("SetupRequired after invalid password = (%t, %v), want (true, nil)", required, err)
	}

	err = svc.CreateInitialAdmin(ctx, auth.SetupInput{Login: "   ", Password: "InitialPassword123!", IP: "127.0.0.3"})
	if err == nil {
		t.Fatal("blank login accepted")
	}
	var p core.Problem
	if !errors.As(err, &p) || p.Code != 400 {
		t.Fatalf("blank login error = %v, want core.Problem 400", err)
	}

	if err := svc.CreateInitialAdmin(ctx, auth.SetupInput{Login: "  Root  ", Password: "InitialPassword123!", IP: "127.0.0.3"}); err != nil {
		t.Fatalf("CreateInitialAdmin with padded login: %v", err)
	}
	res, err := svc.Login(ctx, auth.LoginInput{Login: "ROOT", Password: "InitialPassword123!", IP: "127.0.0.3"})
	if err != nil || res.Token == "" {
		t.Fatalf("Login with normalized login = (%#v, %v)", res, err)
	}
}

// TestSetupRequiredWhenStaffExists проверяет, что непустая таблица staff сама
// по себе закрывает первичную настройку, даже если setup_completed ещё 'false'.
func TestSetupRequiredWhenStaffExists(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	t.Setenv("PASS_MIN", "12")
	svc := auth.Service{DB: db}

	if _, err := db.ExecContext(ctx, "INSERT INTO staff(login,pass,role) VALUES('existing-user',$1,'Инженер')", "hash"); err != nil {
		t.Fatalf("insert existing staff: %v", err)
	}
	if required, err := svc.SetupRequired(ctx); err != nil || required {
		t.Fatalf("SetupRequired with non-empty staff = (%t, %v), want (false, nil)", required, err)
	}

	err := svc.CreateInitialAdmin(ctx, auth.SetupInput{Login: "root", Password: "InitialPassword123!", IP: "127.0.0.4"})
	requireProblem(t, err, 409, "Первичная настройка уже выполнена")

	if got := countRows(t, db, "SELECT count(*) FROM staff"); got != 1 {
		t.Fatalf("staff rows = %d, want 1", got)
	}
	var setupCompleted string
	if err := db.QueryRowContext(ctx, "SELECT value FROM app_settings WHERE key='setup_completed'").Scan(&setupCompleted); err != nil {
		t.Fatalf("load setup_completed: %v", err)
	}
	if setupCompleted != "false" {
		t.Fatalf("setup_completed changed to %q on rejected setup", setupCompleted)
	}
}

// TestInitialSetupConcurrent проверяет, что advisory-блокировка 319127 сериализует
// параллельные вызовы CreateInitialAdmin: ровно один создаёт администратора.
func TestInitialSetupConcurrent(t *testing.T) {
	db := openTestDB(t)
	t.Setenv("PASS_MIN", "12")
	svc := auth.Service{DB: db}

	errs := make(chan error, 2)
	for _, login := range []string{"root-one", "root-two"} {
		go func(login string) {
			errs <- svc.CreateInitialAdmin(context.Background(), auth.SetupInput{
				Login: login, Password: "InitialPassword123!", IP: "127.0.0.5",
			})
		}(login)
	}

	var succeeded, conflicted int
	for range 2 {
		err := <-errs
		switch {
		case err == nil:
			succeeded++
		default:
			var p core.Problem
			if !errors.As(err, &p) || p.Code != 409 || p.Msg != "Первичная настройка уже выполнена" {
				t.Fatalf("unexpected concurrent error: %v", err)
			}
			conflicted++
		}
	}
	if succeeded != 1 || conflicted != 1 {
		t.Fatalf("concurrent results = succeeded:%d conflicted:%d, want 1/1", succeeded, conflicted)
	}
	if got := countRows(t, db, "SELECT count(*) FROM staff WHERE role='Администратор'"); got != 1 {
		t.Fatalf("admin staff rows = %d, want 1", got)
	}
	if got := countRows(t, db, "SELECT count(*) FROM app_settings WHERE key='setup_completed' AND value='true'"); got != 1 {
		t.Fatalf("setup_completed=true rows = %d, want 1", got)
	}
}
