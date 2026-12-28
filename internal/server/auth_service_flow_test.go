package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"database/sql/driver"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"

	"github.com/anton-dev-telecom/sim-registry/internal/auth"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
)

// testTOTPCode вычисляет 6-значный TOTP-код для base32-секрета на текущем 30-секундном шаге.
func testTOTPCode(secret string) string {
	k, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	b := make([]byte, 8)
	binary.BigEndian.PutUint64(b, uint64(time.Now().Unix()/30))
	h := hmac.New(sha1.New, k)
	h.Write(b)
	mac := h.Sum(nil)
	n := binary.BigEndian.Uint32(mac[mac[19]&15:]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1000000)
}

// newAuthTestRequest создаёт запрос к API с заголовком X-Registry: sim и cookie сеанса.
func newAuthTestRequest(method, path, body, rawToken string) *http.Request {
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, path, nil)
	} else {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
	}
	r.Header.Set("X-Registry", "sim")
	if rawToken != "" {
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: rawToken})
	}
	return r
}

// TestAuthRoutesWithStubService проверяет сквозную маршрутизацию auth-маршрутов:
// requireAuth загружает актора из БД-заглушки, а новые HTTP-обработчики вызывают
// подменённый AuthService с актором и клиентским IP из контекста.
func TestAuthRoutesWithStubService(t *testing.T) {
	t.Setenv("PUBLIC_URL", "https://reg.example")
	t.Setenv("TRUST_PROXY", "1")

	sessionRow := [][]driver.Value{{"operator", "Оператор", "", "{*}", true}}
	useStubDB(t, &stubDBConfig{queryRows: sessionRow})

	var gotLogin auth.LoginInput
	var gotPasswordActor core.Actor
	var gotPasswordToken string
	var gotRevokeID string
	svc := stubAuthService{
		loginFn: func(_ context.Context, in auth.LoginInput) (auth.LoginResult, error) {
			gotLogin = in
			return auth.LoginResult{Token: "issued-token"}, nil
		},
		changePasswordFn: func(_ context.Context, actor core.Actor, token string, _ auth.PasswordInput) error {
			gotPasswordActor = actor
			gotPasswordToken = token
			return nil
		},
		revokeSessionFn: func(_ context.Context, _ core.Actor, id string) error {
			gotRevokeID = id
			return nil
		},
	}
	h := httpapi.Chain(newMux(testAssets(), apiRoutesWithAuth(svc)),
		httpapi.SecurityHeaders,
		httpapi.RecoverPanicsWith(httpapi.WithErrorMapper(core.MapError)),
	)

	t.Run("public login resolves proxy ip", func(t *testing.T) {
		req := newAuthTestRequest(http.MethodPost, "/api/login", `{"login":"operator","password":"pw"}`, "")
		req.RemoteAddr = "10.0.0.2:1234"
		req.Header.Set("X-Real-IP", "198.51.100.42")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "{\"success\":true}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if gotLogin.IP != "198.51.100.42" || gotLogin.Login != "operator" {
			t.Fatalf("LoginInput = %#v", gotLogin)
		}
	})

	t.Run("protected password receives context actor and hashed cookie", func(t *testing.T) {
		req := newAuthTestRequest(http.MethodPost, "/api/password", `{"current":"a","password":"b"}`, "session-raw")
		req.RemoteAddr = "10.0.0.2:1234"
		req.Header.Set("X-Real-IP", "198.51.100.42")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if gotPasswordActor.Login != "operator" || gotPasswordActor.IP != "198.51.100.42" || gotPasswordActor.Min != 12 {
			t.Fatalf("actor = %#v", gotPasswordActor)
		}
		if gotPasswordToken != auth.HashToken("session-raw") {
			t.Fatalf("token = %q", gotPasswordToken)
		}
	})

	t.Run("protected revoke session dispatches", func(t *testing.T) {
		req := newAuthTestRequest(http.MethodDelete, "/api/sessions", `{"id":"abcdef0123456789abcd"}`, "session-raw")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" || gotRevokeID != "abcdef0123456789abcd" {
			t.Fatalf("status=%d body=%q id=%q", rec.Code, rec.Body.String(), gotRevokeID)
		}
	})

	t.Run("invalid session rejected before stub service", func(t *testing.T) {
		useStubDB(t, &stubDBConfig{})
		req := newAuthTestRequest(http.MethodPost, "/api/password", `{}`, "stale")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
	})
}

// TestAuthServiceLoginFlows проверяет реальный auth.Service через HTTP-стек:
// challenge без создания сеанса, отклонённые входы с аудитом, защиту от повтора
// TOTP с откатом транзакции и апгрейд bcrypt-хеша.
func TestAuthServiceLoginFlows(t *testing.T) {
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))

	t.Run("otp challenge skips session creation", func(t *testing.T) {
		hash := passwordForTest(t, "secret-pass")
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"SELECT pass,otp,directory": {{hash, secret, false}},
			},
		}
		useStubDB(t, cfg)
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPost, "/api/login", `{"login":"admin","password":"secret-pass"}`, ""))

		if rec.Code != http.StatusOK || rec.Body.String() != "{\"challenge\":true}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if len(rec.Header().Values("Set-Cookie")) != 0 || cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 0 {
			t.Fatalf("unexpected side effects: cookies=%v commits=%d rollbacks=%d", rec.Header().Values("Set-Cookie"), cfg.commits.Load(), cfg.rollbacks.Load())
		}
	})

	t.Run("totp replay rolls back and audits rejection outside tx", func(t *testing.T) {
		hash := passwordForTest(t, "secret-pass")
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"SELECT pass,otp,directory": {{hash, secret, false}},
				"FOR UPDATE":                {{"admin"}},
			},
			execRowsByMatch: map[string]int64{"UPDATE staff SET last_otp": 0},
		}
		useStubDB(t, cfg)
		body := fmt.Sprintf(`{"login":"admin","password":"secret-pass","code":%q}`, testTOTPCode(secret))
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPost, "/api/login", body, ""))

		assertPlainError(t, rec, http.StatusUnauthorized, "Проверьте логин, пароль и одноразовый код\n")
		if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
			t.Fatalf("commits=%d rollbacks=%d, want 0 and 1", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		assertAuditAction(t, cfg.recordedExecs(), "Вход отклонён", "admin")
	})

	t.Run("concurrent staff change rejects login", func(t *testing.T) {
		hash := passwordForTest(t, "secret-pass")
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"SELECT pass,otp,directory": {{hash, "", false}},
			},
		}
		useStubDB(t, cfg)
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPost, "/api/login", `{"login":"admin","password":"secret-pass"}`, ""))

		assertPlainError(t, rec, http.StatusUnauthorized, "Проверьте логин, пароль и одноразовый код\n")
		if cfg.rollbacks.Load() != 1 {
			t.Fatalf("rollbacks = %d, want 1", cfg.rollbacks.Load())
		}
		assertAuditAction(t, cfg.recordedExecs(), "Вход отклонён", "admin")
	})

	t.Run("unknown user audits rejection", func(t *testing.T) {
		cfg := &stubDBConfig{}
		useStubDB(t, cfg)
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPost, "/api/login", `{"login":"nobody","password":"secret-pass"}`, ""))

		assertPlainError(t, rec, http.StatusUnauthorized, "Проверьте логин, пароль и одноразовый код\n")
		if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 0 {
			t.Fatalf("unexpected transaction: commits=%d rollbacks=%d", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		assertAuditAction(t, cfg.recordedExecs(), "Вход отклонён", "nobody")
	})

	t.Run("bcrypt hash upgraded on login", func(t *testing.T) {
		bc, err := bcrypt.GenerateFromPassword([]byte("secret-pass"), bcrypt.MinCost)
		if err != nil {
			t.Fatalf("bcrypt: %v", err)
		}
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"SELECT pass,otp,directory": {{string(bc), "", false}},
				"FOR UPDATE":                {{"admin"}},
			},
		}
		useStubDB(t, cfg)
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPost, "/api/login", `{"login":"admin","password":"secret-pass"}`, ""))

		if rec.Code != http.StatusOK || rec.Body.String() != "{\"success\":true}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if cfg.commits.Load() != 1 || cfg.rollbacks.Load() != 0 {
			t.Fatalf("commits=%d rollbacks=%d, want 1 and 0", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		var upgraded bool
		for _, call := range cfg.recordedExecs() {
			if strings.Contains(call.query, "UPDATE staff SET pass=$1 WHERE login=$2") {
				upgraded = true
				if len(call.args) != 2 || !strings.HasPrefix(call.args[0].(string), "a2$") {
					t.Fatalf("upgrade args = %v", call.args)
				}
			}
		}
		if !upgraded {
			t.Fatal("bcrypt upgrade query was not executed")
		}
	})
}

// TestAuthServiceAccountFlows проверяет реальные операции смены пароля, настройки
// 2FA и администрирования через HTTP-стек с БД-заглушкой, включая откаты транзакций.
func TestAuthServiceAccountFlows(t *testing.T) {
	sessionRow := [][]driver.Value{{"admin", "Администратор", "", "{*}", false}}

	t.Run("change password optimistic conflict returns 403", func(t *testing.T) {
		hash := passwordForTest(t, "old-password")
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"UPDATE sessions SET seen=now()": sessionRow,
				"SELECT pass,otp FROM staff":     {{hash, ""}},
			},
			execRowsByMatch: map[string]int64{"UPDATE staff SET pass=$1 WHERE login=$2 AND pass=$3": 0},
		}
		useStubDB(t, cfg)
		req := newAuthTestRequest(http.MethodPost, "/api/password", `{"current":"old-password","password":"new-password"}`, "tok")
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, req)

		assertPlainError(t, rec, http.StatusForbidden, "Нет доступа к этой операции\n")
		if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
			t.Fatalf("commits=%d rollbacks=%d, want 0 and 1", cfg.commits.Load(), cfg.rollbacks.Load())
		}
	})

	t.Run("enable otp revokes other sessions and commits", func(t *testing.T) {
		hash := passwordForTest(t, "my-password")
		secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"UPDATE sessions SET seen=now()": sessionRow,
				"SELECT pass,otp,directory":      {{hash, "", false}},
			},
		}
		useStubDB(t, cfg)
		body := fmt.Sprintf(`{"password":"my-password","secret":%q,"code":%q}`, secret, testTOTPCode(secret))
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPost, "/api/otp", body, "tok"))

		if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if cfg.commits.Load() != 1 || cfg.rollbacks.Load() != 0 {
			t.Fatalf("commits=%d rollbacks=%d, want 1 and 0", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		assertAuditAction(t, cfg.recordedExecs(), "Настройка 2FA", "admin")
	})

	t.Run("duplicate user login returns 409", func(t *testing.T) {
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"UPDATE sessions SET seen=now()":       sessionRow,
				"FROM staff WHERE login=$1 FOR UPDATE": {{"Инженер /  / true", "a2$x$y"}},
			},
		}
		useStubDB(t, cfg)
		req := newAuthTestRequest(http.MethodPut, "/api/users", `{"login":"ivanov","password":"new-password","role":"Инженер"}`, "tok")
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, req)

		assertPlainError(t, rec, http.StatusConflict, "Логин уже занят. Для изменения выберите учётную запись в списке.\n")
		if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
			t.Fatalf("commits=%d rollbacks=%d, want 0 and 1", cfg.commits.Load(), cfg.rollbacks.Load())
		}
	})

	t.Run("removing last admin rolls back with 400", func(t *testing.T) {
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"UPDATE sessions SET seen=now()":                sessionRow,
				"FROM staff WHERE login=$1 FOR UPDATE":          {{"Администратор /  / true", "a2$x$y"}},
				"SELECT EXISTS(SELECT FROM staff WHERE enabled": {{false}},
			},
		}
		useStubDB(t, cfg)
		req := newAuthTestRequest(http.MethodPut, "/api/users", `{"login":"admin2","role":"Наблюдатель","enabled":false,"existing":true}`, "tok")
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, req)

		assertPlainError(t, rec, http.StatusBadRequest, "Нужен активный администратор\n")
		if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
			t.Fatalf("commits=%d rollbacks=%d, want 0 and 1", cfg.commits.Load(), cfg.rollbacks.Load())
		}
	})

	t.Run("short new password returns 400 and rolls back", func(t *testing.T) {
		t.Setenv("PASS_MIN", "12")
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"UPDATE sessions SET seen=now()":       sessionRow,
				"FROM staff WHERE login=$1 FOR UPDATE": {{"Инженер /  / true", "a2$x$y"}},
			},
		}
		useStubDB(t, cfg)
		req := newAuthTestRequest(http.MethodPut, "/api/users", `{"login":"ivanov","password":"short","role":"Инженер","existing":true}`, "tok")
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, req)

		assertPlainError(t, rec, http.StatusBadRequest, "Пароль от 12 символов до 256 байт\n")
		if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
			t.Fatalf("commits=%d rollbacks=%d, want 0 and 1", cfg.commits.Load(), cfg.rollbacks.Load())
		}
	})

	t.Run("duplicate role insert maps to 409", func(t *testing.T) {
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"UPDATE sessions SET seen=now()": sessionRow,
			},
			execErrByMatch: map[string]error{
				"INSERT INTO roles": &stubPGError{code: "23505", msg: "duplicate role"},
			},
		}
		useStubDB(t, cfg)
		silenceLogs(t)
		req := newAuthTestRequest(http.MethodPut, "/api/roles", `{"name":"Менеджер","rights":["create"]}`, "tok")
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, req)

		assertPlainError(t, rec, http.StatusConflict, core.ErrMsgConflict+"\n")
		if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
			t.Fatalf("commits=%d rollbacks=%d, want 0 and 1", cfg.commits.Load(), cfg.rollbacks.Load())
		}
	})

	t.Run("revoke unknown session rolls back with 400", func(t *testing.T) {
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"UPDATE sessions SET seen=now()": sessionRow,
			},
		}
		useStubDB(t, cfg)
		req := newAuthTestRequest(http.MethodDelete, "/api/sessions", `{"id":"missing"}`, "tok")
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, req)

		assertPlainError(t, rec, http.StatusBadRequest, "Сеанс не найден\n")
		if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
			t.Fatalf("commits=%d rollbacks=%d, want 0 and 1", cfg.commits.Load(), cfg.rollbacks.Load())
		}
	})

	t.Run("revoke session database error returns 500 and rolls back", func(t *testing.T) {
		silenceLogs(t)
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"UPDATE sessions SET seen=now()": sessionRow,
			},
			queryErrByMatch: map[string]error{
				"DELETE FROM sessions WHERE left(token,20)=$1": &fakeSQLError{state: "08006"},
			},
		}
		useStubDB(t, cfg)
		req := newAuthTestRequest(http.MethodDelete, "/api/sessions", `{"id":"abcdef0123456789abcd"}`, "tok")
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, req)

		assertPlainError(t, rec, http.StatusInternalServerError, core.ErrMsgInternal+"\n")
		if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
			t.Fatalf("commits=%d rollbacks=%d, want 0 and 1", cfg.commits.Load(), cfg.rollbacks.Load())
		}
	})
}

// TestAuthServiceLogoutFlow проверяет реальный auth.Service.Logout через
// HTTP-стек: удаление сеанса и аудит фиксируются одной транзакцией, а ошибка
// аудита откатывает удаление сеанса.
func TestAuthServiceLogoutFlow(t *testing.T) {
	sessionRow := [][]driver.Value{{"admin", "Администратор", "", "{*}", false}}
	token := auth.HashToken("session-raw")

	t.Run("logout deletes session and audits in one transaction", func(t *testing.T) {
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"UPDATE sessions SET seen=now()": sessionRow,
			},
		}
		useStubDB(t, cfg)
		req := newAuthTestRequest(http.MethodPost, "/api/logout", "", "session-raw")
		req.RemoteAddr = "203.0.113.9:1234"
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, req)

		if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if cfg.commits.Load() != 1 || cfg.rollbacks.Load() != 0 {
			t.Fatalf("commits=%d rollbacks=%d, want 1 and 0", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		execs := cfg.recordedExecs()
		del := assertExecQuery(t, execs, "DELETE FROM sessions WHERE token=$1")
		if len(del.args) != 1 || del.args[0] != token {
			t.Fatalf("delete args = %v, want [%s]", del.args, token)
		}
		assertAuditAction(t, execs, "Выход", "admin")
	})

	t.Run("audit error rolls back logout", func(t *testing.T) {
		silenceLogs(t)
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"UPDATE sessions SET seen=now()": sessionRow,
			},
			execErrByMatch: map[string]error{
				"INSERT INTO audit_log": &fakeSQLError{state: "08006"},
			},
		}
		useStubDB(t, cfg)
		req := newAuthTestRequest(http.MethodPost, "/api/logout", "", "session-raw")
		req.RemoteAddr = "203.0.113.9:1234"
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, req)

		assertPlainError(t, rec, http.StatusInternalServerError, core.ErrMsgInternal+"\n")
		if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
			t.Fatalf("commits=%d rollbacks=%d, want 0 and 1", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		execs := cfg.recordedExecs()
		assertExecQuery(t, execs, "DELETE FROM sessions WHERE token=$1")
		assertExecQuery(t, execs, "INSERT INTO audit_log")
	})
}

// stubPGError — тестовая ошибка PostgreSQL с кодом SQLSTATE для проверки маппинга.
type stubPGError struct {
	code string
	msg  string
}

// Error возвращает сообщение тестовой ошибки PostgreSQL.
func (e *stubPGError) Error() string { return e.msg }

// SQLState возвращает код SQLSTATE тестовой ошибки PostgreSQL.
func (e *stubPGError) SQLState() string { return e.code }

// passwordForTest возвращает Argon2id-хеш пароля в формате auth ("a2$<salt>$<base64>").
func passwordForTest(t *testing.T, pass string) string {
	t.Helper()
	const salt = "testsalt"
	return "a2$" + salt + "$" + base64.RawStdEncoding.EncodeToString(argon2.IDKey([]byte(pass), []byte(salt), 3, 64*1024, 2, 32))
}

// assertExecQuery проверяет наличие ExecContext-запроса с указанным фрагментом.
func assertExecQuery(t *testing.T, execs []stubCall, fragment string) stubCall {
	t.Helper()
	for _, call := range execs {
		if strings.Contains(call.query, fragment) {
			return call
		}
	}
	t.Fatalf("query %q not found in execs: %+v", fragment, execs)
	return stubCall{}
}

// assertAuditAction проверяет наличие INSERT в audit_log с указанным действием и актором.
func assertAuditAction(t *testing.T, execs []stubCall, action, actor string) {
	t.Helper()
	for _, call := range execs {
		if strings.Contains(call.query, "INSERT INTO audit_log") {
			if len(call.args) == 5 && call.args[0] == actor && call.args[2] == action {
				return
			}
		}
	}
	t.Fatalf("audit entry (actor=%q, action=%q) not found in execs: %+v", actor, action, execs)
}
