package auth

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/anton-dev-telecom/sim-registry/internal/core"
)

// assertProblem проверяет, что err содержит core.Problem с ожидаемыми кодом и сообщением.
func assertProblem(t *testing.T, err error, wantCode int, wantMsg string) {
	t.Helper()
	var p core.Problem
	if !errors.As(err, &p) {
		t.Fatalf("error type = %T (%v), want core.Problem", err, err)
	}
	if p.Code != wantCode || p.Msg != wantMsg {
		t.Fatalf("problem = (%d, %q), want (%d, %q)", p.Code, p.Msg, wantCode, wantMsg)
	}
}

// TestCanAndRequireGlobal проверяет проверку прав актора, включая шаблон "*"
// и запрет для сотрудников, ограниченных подразделением.
func TestCanAndRequireGlobal(t *testing.T) {
	cases := []struct {
		name   string
		actor  core.Actor
		right  string
		can    bool
		global bool
	}{
		{name: "wildcard grants any right", actor: core.Actor{Rights: []string{"*"}}, right: "users", can: true, global: true},
		{name: "explicit right granted", actor: core.Actor{Rights: []string{"create", "users"}}, right: "users", can: true, global: true},
		{name: "missing right denied", actor: core.Actor{Rights: []string{"create"}}, right: "users", can: false, global: false},
		{name: "empty rights denied", actor: core.Actor{}, right: "users", can: false, global: false},
		{name: "department scoped admin denied global", actor: core.Actor{Dept: "Отдел", Rights: []string{"*"}}, right: "users", can: true, global: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Can(tc.actor, tc.right); got != tc.can {
				t.Fatalf("Can = %t, want %t", got, tc.can)
			}
			err := RequireGlobal(tc.actor, tc.right)
			if tc.global {
				if err != nil {
					t.Fatalf("RequireGlobal error = %v, want nil", err)
				}
			} else {
				assertProblem(t, err, 403, "Нет доступа к этой операции")
			}
		})
	}
}

// TestServiceThrottleReturnsProblem проверяет, что превышение LOGIN_LIMIT в
// Login, ChangePassword и UpdateOTP возвращает 429 Problem до обращения к БД.
func TestServiceThrottleReturnsProblem(t *testing.T) {
	t.Setenv("LOGIN_LIMIT", "1")
	limiter.Lock()
	attempts = map[string]attempt{}
	limiter.Unlock()
	t.Cleanup(func() {
		limiter.Lock()
		attempts = map[string]attempt{}
		limiter.Unlock()
	})
	prevDB := core.DB
	core.DB = nil
	t.Cleanup(func() { core.DB = prevDB })

	actor := core.Actor{Login: "operator", IP: "127.0.0.1"}
	for _, key := range []string{actor.IP + "|" + actor.Login, "pass:" + actor.Login, "otp:" + actor.Login} {
		if err := throttle(key, false); err != nil {
			t.Fatalf("prefill throttle(%q) = %v", key, err)
		}
	}

	svc := Service{}
	ctx := context.Background()
	_, err := svc.Login(ctx, LoginInput{Login: actor.Login, Password: "secret", IP: actor.IP})
	assertProblem(t, err, 429, "Слишком много попыток. Повторите через 10 минут.")
	assertProblem(t, svc.ChangePassword(ctx, actor, "token", PasswordInput{}), 429, "Слишком много попыток. Повторите через 10 минут.")
	assertProblem(t, svc.UpdateOTP(ctx, actor, "token", OTPInput{}), 429, "Слишком много попыток. Повторите через 10 минут.")
}

// TestLoginInputValidation проверяет отклонение слишком длинных логина и пароля
// до обращения к БД и счётчику попыток.
func TestLoginInputValidation(t *testing.T) {
	svc := Service{}
	_, err := svc.Login(context.Background(), LoginInput{Login: strings.Repeat("a", 121), Password: "secret"})
	assertProblem(t, err, 400, "Проверьте длину данных")

	_, err = svc.Login(context.Background(), LoginInput{Login: "user", Password: strings.Repeat("p", 513)})
	assertProblem(t, err, 400, "Проверьте длину данных")
}

// TestAdminServicePermissionGuards проверяет, что все административные операции
// отклоняют акторов без глобального права "users" до обращения к БД.
func TestAdminServicePermissionGuards(t *testing.T) {
	prevDB := core.DB
	core.DB = nil
	t.Cleanup(func() { core.DB = prevDB })

	svc := Service{}
	actors := []core.Actor{
		{Login: "viewer", Role: "Наблюдатель", Rights: []string{}},
		{Login: "editor", Role: "Инженер", Rights: []string{"create", "edit"}},
		{Login: "scoped", Role: "Администратор", Dept: "Отдел", Rights: []string{"*"}},
	}
	for _, actor := range actors {
		_, err := svc.AdminOverview(context.Background(), actor, "token")
		assertProblem(t, err, 403, "Нет доступа к этой операции")
		assertProblem(t, svc.SaveRole(context.Background(), actor, RoleInput{Name: "Роль"}), 403, "Нет доступа к этой операции")
		assertProblem(t, svc.SaveUser(context.Background(), actor, UserInput{Login: "user"}), 403, "Нет доступа к этой операции")
		assertProblem(t, svc.RevokeSession(context.Background(), actor, "session-id"), 403, "Нет доступа к этой операции")
	}
}

// TestSaveRoleValidation проверяет защищаемые роли и валидацию списка прав.
func TestSaveRoleValidation(t *testing.T) {
	svc := Service{}
	actor := core.Actor{Login: "root", Role: "Суперроль", Rights: []string{"users"}}
	ctx := context.Background()

	for _, name := range []string{"", "   ", "Администратор", "Суперроль"} {
		err := svc.SaveRole(ctx, actor, RoleInput{Name: name, Rights: []string{"create"}})
		assertProblem(t, err, 403, "Нет доступа к этой операции")
	}

	for _, rights := range [][]string{{"unknown"}, {""}, {"create edit"}, {"create", "users"}, {"backup"}} {
		err := svc.SaveRole(ctx, actor, RoleInput{Name: "Роль", Rights: rights})
		assertProblem(t, err, 400, "Неизвестное право")
	}
}

// TestSaveUserValidation проверяет логин, настройку LDAPS и запрет назначения
// «Администратора» на конкретное подразделение.
func TestSaveUserValidation(t *testing.T) {
	svc := Service{}
	actor := core.Actor{Login: "root", Role: "Администратор", Rights: []string{"*"}}
	ctx := context.Background()

	for _, login := range []string{"", "   ", strings.Repeat("a", 121), " ROOT "} {
		err := svc.SaveUser(ctx, actor, UserInput{Login: login, Role: "Инженер"})
		assertProblem(t, err, 403, "Нет доступа к этой операции")
	}

	t.Setenv("LDAP_URL", "")
	err := svc.SaveUser(ctx, actor, UserInput{Login: "domain", Role: "Инженер", Directory: true})
	assertProblem(t, err, 400, "LDAPS не настроен")

	err = svc.SaveUser(ctx, actor, UserInput{Login: "admin2", Role: "Администратор", Dept: "Отдел"})
	assertProblem(t, err, 400, "Администратору нужен доступ ко всем подразделениям")
}
