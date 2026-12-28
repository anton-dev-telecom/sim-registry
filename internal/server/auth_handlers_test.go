package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/anton-dev-telecom/sim-registry/internal/auth"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
)

// stubAuthService — тестовая реализация AuthService без обращения к БД.
// Каждый метод делегирует вызов соответствующей функции или возвращает нулевой результат.
type stubAuthService struct {
	loginFn          func(ctx context.Context, in auth.LoginInput) (auth.LoginResult, error)
	logoutFn         func(ctx context.Context, actor core.Actor, token string) error
	changePasswordFn func(ctx context.Context, actor core.Actor, token string, in auth.PasswordInput) error
	updateOTPFn      func(ctx context.Context, actor core.Actor, token string, in auth.OTPInput) error
	adminOverviewFn  func(ctx context.Context, actor core.Actor, token string) (auth.AdminOverview, error)
	saveRoleFn       func(ctx context.Context, actor core.Actor, in auth.RoleInput) error
	saveUserFn       func(ctx context.Context, actor core.Actor, in auth.UserInput) error
	revokeSessionFn  func(ctx context.Context, actor core.Actor, sessionID string) error
}

// Login вызывает loginFn заглушки.
func (s stubAuthService) Login(ctx context.Context, in auth.LoginInput) (auth.LoginResult, error) {
	if s.loginFn == nil {
		return auth.LoginResult{}, nil
	}
	return s.loginFn(ctx, in)
}

// Logout вызывает logoutFn заглушки.
func (s stubAuthService) Logout(ctx context.Context, actor core.Actor, token string) error {
	if s.logoutFn == nil {
		return nil
	}
	return s.logoutFn(ctx, actor, token)
}

// ChangePassword вызывает changePasswordFn заглушки.
func (s stubAuthService) ChangePassword(ctx context.Context, actor core.Actor, token string, in auth.PasswordInput) error {
	if s.changePasswordFn == nil {
		return nil
	}
	return s.changePasswordFn(ctx, actor, token, in)
}

// UpdateOTP вызывает updateOTPFn заглушки.
func (s stubAuthService) UpdateOTP(ctx context.Context, actor core.Actor, token string, in auth.OTPInput) error {
	if s.updateOTPFn == nil {
		return nil
	}
	return s.updateOTPFn(ctx, actor, token, in)
}

// AdminOverview вызывает adminOverviewFn заглушки.
func (s stubAuthService) AdminOverview(ctx context.Context, actor core.Actor, token string) (auth.AdminOverview, error) {
	if s.adminOverviewFn == nil {
		return auth.AdminOverview{}, nil
	}
	return s.adminOverviewFn(ctx, actor, token)
}

// SaveRole вызывает saveRoleFn заглушки.
func (s stubAuthService) SaveRole(ctx context.Context, actor core.Actor, in auth.RoleInput) error {
	if s.saveRoleFn == nil {
		return nil
	}
	return s.saveRoleFn(ctx, actor, in)
}

// SaveUser вызывает saveUserFn заглушки.
func (s stubAuthService) SaveUser(ctx context.Context, actor core.Actor, in auth.UserInput) error {
	if s.saveUserFn == nil {
		return nil
	}
	return s.saveUserFn(ctx, actor, in)
}

// RevokeSession вызывает revokeSessionFn заглушки.
func (s stubAuthService) RevokeSession(ctx context.Context, actor core.Actor, sessionID string) error {
	if s.revokeSessionFn == nil {
		return nil
	}
	return s.revokeSessionFn(ctx, actor, sessionID)
}

// serveAuthHandler выполняет HTTP-запрос через httpapi.Adapter с маппером
// core.MapError и, при не-nil actor, помещает актора в контекст запроса.
func serveAuthHandler(actor *core.Actor, h httpapi.HandlerFunc, req *http.Request) *httptest.ResponseRecorder {
	handler := httpapi.Adapter(h, httpapi.WithErrorMapper(core.MapError))
	if actor != nil {
		a := *actor
		next := handler
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(contextWithActor(r.Context(), a)))
		})
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// TestAuthLoginHandler проверяет POST /api/login: успешный вход, challenge,
// разбор JSON, атрибуты cookie sim_session и маппинг ошибок сервиса.
func TestAuthLoginHandler(t *testing.T) {
	t.Run("success sets session cookie", func(t *testing.T) {
		var got auth.LoginInput
		svc := stubAuthService{
			loginFn: func(_ context.Context, in auth.LoginInput) (auth.LoginResult, error) {
				got = in
				return auth.LoginResult{Token: "raw-session-token"}, nil
			},
		}
		h := NewAuthHandlers(svc)
		req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"login":"Admin","password":"secret","code":"123456"}`))
		req.RemoteAddr = "203.0.113.5:1234"
		rec := serveAuthHandler(nil, h.Login, req)

		if rec.Code != http.StatusOK || rec.Body.String() != "{\"success\":true}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != httpapi.ContentTypeJSON {
			t.Fatalf("Content-Type = %q", ct)
		}
		wantIn := auth.LoginInput{Login: "Admin", Password: "secret", Code: "123456", IP: "203.0.113.5"}
		if !reflect.DeepEqual(got, wantIn) {
			t.Fatalf("LoginInput = %#v, want %#v", got, wantIn)
		}
		rawCookie := rec.Header().Get("Set-Cookie")
		if rawCookie != "sim_session=raw-session-token; Path=/; HttpOnly; SameSite=Strict" {
			t.Fatalf("Set-Cookie = %q", rawCookie)
		}
		cookies := rec.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatalf("cookies count = %d, want 1", len(cookies))
		}
		c := cookies[0]
		if c.Name != auth.CookieName || c.Value != "raw-session-token" || c.Path != "/" ||
			!c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.MaxAge != 0 || !c.Expires.IsZero() {
			t.Fatalf("unexpected cookie attributes: %+v", c)
		}
	})

	t.Run("challenge does not set cookie", func(t *testing.T) {
		svc := stubAuthService{
			loginFn: func(_ context.Context, in auth.LoginInput) (auth.LoginResult, error) {
				if in.Code != "" {
					t.Fatalf("unexpected code %q", in.Code)
				}
				return auth.LoginResult{Challenge: true}, nil
			},
		}
		h := NewAuthHandlers(svc)
		req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"login":"admin","password":"secret"}`))
		rec := serveAuthHandler(nil, h.Login, req)

		if rec.Code != http.StatusOK || rec.Body.String() != "{\"challenge\":true}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Values("Set-Cookie"); len(got) != 0 {
			t.Fatalf("challenge must not set cookies: %v", got)
		}
	})

	t.Run("invalid json rejected before service", func(t *testing.T) {
		cases := []struct {
			name     string
			body     string
			wantBody string
		}{
			{name: "syntax error", body: "{", wantBody: "Неверный формат запроса\n"},
			{name: "type mismatch", body: `{"login":123}`, wantBody: "Неверный формат запроса\n"},
			{name: "empty body", body: "", wantBody: httpapi.ErrMsgEmptyBody + "\n"},
			{name: "trailing object", body: `{"login":"a"} {"login":"b"}`, wantBody: httpapi.ErrMsgTrailingData + "\n"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				called := false
				svc := stubAuthService{
					loginFn: func(_ context.Context, _ auth.LoginInput) (auth.LoginResult, error) {
						called = true
						return auth.LoginResult{}, nil
					},
				}
				h := NewAuthHandlers(svc)
				req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(tc.body))
				rec := serveAuthHandler(nil, h.Login, req)
				if called {
					t.Fatal("service must not be called for invalid JSON")
				}
				assertPlainError(t, rec, http.StatusBadRequest, tc.wantBody)
			})
		}
	})

	t.Run("service errors mapped", func(t *testing.T) {
		silenceLogs(t)
		cases := []struct {
			name       string
			err        error
			wantStatus int
			wantBody   string
		}{
			{name: "bad request", err: core.Problem{Code: 400, Msg: "Проверьте длину данных"}, wantStatus: 400, wantBody: "Проверьте длину данных\n"},
			{name: "invalid credentials", err: core.Problem{Code: 401, Msg: "Проверьте логин, пароль и одноразовый код"}, wantStatus: 401, wantBody: "Проверьте логин, пароль и одноразовый код\n"},
			{name: "throttled", err: core.Problem{Code: 429, Msg: "Слишком много попыток. Повторите через 10 минут."}, wantStatus: 429, wantBody: "Слишком много попыток. Повторите через 10 минут.\n"},
			{name: "internal hidden", err: errors.New("secret db password"), wantStatus: 500, wantBody: core.ErrMsgInternal + "\n"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				svc := stubAuthService{
					loginFn: func(_ context.Context, _ auth.LoginInput) (auth.LoginResult, error) {
						return auth.LoginResult{}, tc.err
					},
				}
				h := NewAuthHandlers(svc)
				req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"login":"admin","password":"secret"}`))
				rec := serveAuthHandler(nil, h.Login, req)
				assertPlainError(t, rec, tc.wantStatus, tc.wantBody)
				if strings.Contains(rec.Body.String(), "secret") {
					t.Fatalf("internal details leaked: %q", rec.Body.String())
				}
			})
		}
	})
}

// TestAuthMeHandler проверяет GET /api/me: возврат JSON актора с прежними полями
// и отказ 401 при отсутствии актора в контексте.
func TestAuthMeHandler(t *testing.T) {
	h := NewAuthHandlers(stubAuthService{})
	actor := core.Actor{
		Login:  "ivanov",
		Role:   "Инженер",
		Dept:   "Отдел",
		Rights: []string{"edit"},
		OTP:    true,
		Min:    12,
	}
	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.RemoteAddr = "198.51.100.7:4321"
	rec := serveAuthHandler(&actor, h.Me, req)

	wantBody := "{\"Login\":\"ivanov\",\"Role\":\"Инженер\",\"Dept\":\"Отдел\",\"IP\":\"198.51.100.7\",\"Rights\":[\"edit\"],\"OTP\":true,\"Min\":12}\n"
	if rec.Code != http.StatusOK || rec.Body.String() != wantBody {
		t.Fatalf("status=%d body=%q, want %q", rec.Code, rec.Body.String(), wantBody)
	}

	t.Run("missing actor returns 401", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		rec := serveAuthHandler(nil, h.Me, req)
		assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
	})
}

// TestAuthLogoutHandler проверяет POST /api/logout: передачу хеша токена в сервис,
// очистку cookie sim_session с прежними атрибутами и отсутствие очистки при ошибке сервиса.
func TestAuthLogoutHandler(t *testing.T) {
	actor := core.Actor{Login: "admin", Role: "Администратор", Rights: []string{"*"}}
	h := NewAuthHandlers(stubAuthService{
		logoutFn: func(_ context.Context, gotActor core.Actor, token string) error {
			if gotActor.Login != "admin" || token != auth.HashToken("raw-token") {
				t.Fatalf("Logout args: actor=%#v token=%q", gotActor, token)
			}
			return nil
		},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/logout", nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "raw-token"})
	rec := serveAuthHandler(&actor, h.Logout, req)

	if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
		t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
	}
	if raw := rec.Header().Get("Set-Cookie"); raw != "sim_session=; Path=/; Max-Age=0; HttpOnly" {
		t.Fatalf("Set-Cookie = %q", raw)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies count = %d, want 1", len(cookies))
	}
	c := cookies[0]
	if c.Name != auth.CookieName || c.Value != "" || c.MaxAge != -1 || c.Path != "/" ||
		!c.HttpOnly || c.SameSite != 0 || !c.Expires.IsZero() {
		t.Fatalf("unexpected expired cookie: %#v", c)
	}

	t.Run("service error keeps cookie", func(t *testing.T) {
		failing := NewAuthHandlers(stubAuthService{
			logoutFn: func(_ context.Context, _ core.Actor, _ string) error {
				return core.Problem{Code: 500, Msg: core.ErrMsgInternal}
			},
		})
		rec := serveAuthHandler(&actor, failing.Logout, req)
		assertPlainError(t, rec, http.StatusInternalServerError, core.ErrMsgInternal+"\n")
		if got := rec.Header().Values("Set-Cookie"); len(got) != 0 {
			t.Fatalf("cookie must not be cleared on error: %v", got)
		}
	})
}

// TestAuthPasswordAndOTPHandlers проверяет POST /api/password и POST /api/otp:
// успешные вызовы, неверный JSON и ошибки сервиса.
func TestAuthPasswordAndOTPHandlers(t *testing.T) {
	actor := core.Actor{Login: "ivanov", Role: "Инженер", Rights: []string{"edit"}}
	token := auth.HashToken("session-cookie")

	t.Run("change password success", func(t *testing.T) {
		var got auth.PasswordInput
		h := NewAuthHandlers(stubAuthService{
			changePasswordFn: func(_ context.Context, a core.Actor, tok string, in auth.PasswordInput) error {
				if a.Login != "ivanov" || tok != token {
					t.Fatalf("actor=%#v token=%q", a, tok)
				}
				got = in
				return nil
			},
		})
		req := httptest.NewRequest(http.MethodPost, "/api/password", strings.NewReader(`{"current":"old-pass","password":"new-password","code":"123456"}`))
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "session-cookie"})
		rec := serveAuthHandler(&actor, h.ChangePassword, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		want := auth.PasswordInput{Current: "old-pass", Password: "new-password", Code: "123456"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("PasswordInput = %#v, want %#v", got, want)
		}
	})

	t.Run("update otp success", func(t *testing.T) {
		var got auth.OTPInput
		h := NewAuthHandlers(stubAuthService{
			updateOTPFn: func(_ context.Context, a core.Actor, tok string, in auth.OTPInput) error {
				if a.Login != "ivanov" || tok != token {
					t.Fatalf("actor=%#v token=%q", a, tok)
				}
				got = in
				return nil
			},
		})
		req := httptest.NewRequest(http.MethodPost, "/api/otp", strings.NewReader(`{"secret":"BASE32","password":"pw","code":"654321"}`))
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "session-cookie"})
		rec := serveAuthHandler(&actor, h.UpdateOTP, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		want := auth.OTPInput{Code: "654321", Secret: "BASE32", Password: "pw"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("OTPInput = %#v, want %#v", got, want)
		}
	})

	t.Run("invalid json and service errors", func(t *testing.T) {
		cases := []struct {
			name       string
			path       string
			body       string
			svcErr     error
			wantStatus int
			wantBody   string
		}{
			{name: "password invalid json", path: "/api/password", body: "{", wantStatus: 400, wantBody: "Неверный формат запроса\n"},
			{name: "otp invalid json", path: "/api/otp", body: `{"code":1}`, wantStatus: 400, wantBody: "Неверный формат запроса\n"},
			{name: "password wrong current", path: "/api/password", body: `{}`, svcErr: core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}, wantStatus: 403, wantBody: "Нет доступа к этой операции\n"},
			{name: "password domain account", path: "/api/password", body: `{}`, svcErr: core.Problem{Code: 400, Msg: "Доменный пароль меняется в каталоге организации"}, wantStatus: 400, wantBody: "Доменный пароль меняется в каталоге организации\n"},
			{name: "otp invalid code", path: "/api/otp", body: `{}`, svcErr: core.Problem{Code: 400, Msg: "Проверьте код приложения"}, wantStatus: 400, wantBody: "Проверьте код приложения\n"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				svc := stubAuthService{
					changePasswordFn: func(_ context.Context, _ core.Actor, _ string, _ auth.PasswordInput) error { return tc.svcErr },
					updateOTPFn:      func(_ context.Context, _ core.Actor, _ string, _ auth.OTPInput) error { return tc.svcErr },
				}
				h := NewAuthHandlers(svc)
				handler := h.UpdateOTP
				if tc.path == "/api/password" {
					handler = h.ChangePassword
				}
				req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
				rec := serveAuthHandler(&actor, handler, req)
				assertPlainError(t, rec, tc.wantStatus, tc.wantBody)
			})
		}
	})
}

// TestAuthAdminHandlers проверяет GET /api/admin, PUT /api/users, PUT /api/roles
// и DELETE /api/sessions: успешные ответы, разбор DTO, ошибки сервиса и права доступа.
func TestAuthAdminHandlers(t *testing.T) {
	admin := core.Actor{Login: "root", Role: "Администратор", Rights: []string{"*"}}

	t.Run("admin overview json contract", func(t *testing.T) {
		seen := time.Date(2026, 12, 18, 10, 20, 30, 0, time.UTC)
		svc := stubAuthService{
			adminOverviewFn: func(_ context.Context, a core.Actor, token string) (auth.AdminOverview, error) {
				if a.Login != "root" || token != auth.HashToken("admin-token") {
					t.Fatalf("actor=%#v token=%q", a, token)
				}
				return auth.AdminOverview{
					Users: []auth.AdminUser{{Login: "ivanov", Role: "Инженер", Dept: "Отдел", Enabled: true, Directory: false, OTP: true}},
					Roles: []auth.AdminRole{{Name: "Инженер", Rights: []string{"create", "edit"}}},
					Sessions: []auth.AdminSession{{
						ID: "01234567890123456789", Login: "root", IP: "127.0.0.1", Created: seen, Seen: seen, Self: true,
					}},
					LDAP: true,
				}, nil
			},
		}
		h := NewAuthHandlers(svc)
		req := httptest.NewRequest(http.MethodGet, "/api/admin", nil)
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "admin-token"})
		rec := serveAuthHandler(&admin, h.Admin, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if got["ldap"] != true {
			t.Fatalf("ldap = %v", got["ldap"])
		}
		users := got["users"].([]any)
		u := users[0].(map[string]any)
		if u["login"] != "ivanov" || u["role"] != "Инженер" || u["dept"] != "Отдел" || u["enabled"] != true || u["otp"] != true {
			t.Fatalf("unexpected user json: %v", u)
		}
		sessions := got["sessions"].([]any)
		s := sessions[0].(map[string]any)
		if s["id"] != "01234567890123456789" || s["self"] != true || s["seen"] != "2026-12-18T10:20:30Z" {
			t.Fatalf("unexpected session json: %v", s)
		}
	})

	t.Run("empty admin overview uses empty arrays", func(t *testing.T) {
		h := NewAuthHandlers(stubAuthService{
			adminOverviewFn: func(_ context.Context, _ core.Actor, _ string) (auth.AdminOverview, error) {
				return auth.AdminOverview{Users: []auth.AdminUser{}, Roles: []auth.AdminRole{}, Sessions: []auth.AdminSession{}}, nil
			},
		})
		req := httptest.NewRequest(http.MethodGet, "/api/admin", nil)
		rec := serveAuthHandler(&admin, h.Admin, req)
		want := "{\"users\":[],\"roles\":[],\"sessions\":[],\"ldap\":false}\n"
		if rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Fatalf("status=%d body=%q, want %q", rec.Code, rec.Body.String(), want)
		}
	})

	t.Run("mutations map dto and return empty object", func(t *testing.T) {
		var gotUser auth.UserInput
		var gotRole auth.RoleInput
		var gotSession string
		svc := stubAuthService{
			saveUserFn: func(_ context.Context, _ core.Actor, in auth.UserInput) error {
				gotUser = in
				return nil
			},
			saveRoleFn: func(_ context.Context, _ core.Actor, in auth.RoleInput) error {
				gotRole = in
				return nil
			},
			revokeSessionFn: func(_ context.Context, _ core.Actor, id string) error {
				gotSession = id
				return nil
			},
		}
		h := NewAuthHandlers(svc)

		req := httptest.NewRequest(http.MethodPut, "/api/users", strings.NewReader(`{"login":"Ivanov","password":"pw","role":"Инженер","dept":"Отдел","enabled":true,"directory":false,"reset":true,"existing":true}`))
		if rec := serveAuthHandler(&admin, h.SaveUser, req); rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
			t.Fatalf("SaveUser: status=%d body=%q", rec.Code, rec.Body.String())
		}
		wantUser := auth.UserInput{Login: "Ivanov", Password: "pw", Role: "Инженер", Dept: "Отдел", Enabled: true, Directory: false, Reset: true, Existing: true}
		if !reflect.DeepEqual(gotUser, wantUser) {
			t.Fatalf("UserInput = %#v, want %#v", gotUser, wantUser)
		}

		req = httptest.NewRequest(http.MethodPut, "/api/roles", strings.NewReader(`{"name":"Менеджер","rights":["create","export"],"existing":true}`))
		if rec := serveAuthHandler(&admin, h.SaveRole, req); rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
			t.Fatalf("SaveRole: status=%d body=%q", rec.Code, rec.Body.String())
		}
		wantRole := auth.RoleInput{Name: "Менеджер", Rights: []string{"create", "export"}, Existing: true}
		if !reflect.DeepEqual(gotRole, wantRole) {
			t.Fatalf("RoleInput = %#v, want %#v", gotRole, wantRole)
		}

		req = httptest.NewRequest(http.MethodDelete, "/api/sessions", strings.NewReader(`{"id":"01234567890123456789"}`))
		if rec := serveAuthHandler(&admin, h.RevokeSession, req); rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
			t.Fatalf("RevokeSession: status=%d body=%q", rec.Code, rec.Body.String())
		}
		if gotSession != "01234567890123456789" {
			t.Fatalf("sessionID = %q", gotSession)
		}
	})

	t.Run("permission checks before body decoding", func(t *testing.T) {
		endpoints := []struct {
			method string
			path   string
			pick   func(*AuthHandlers) httpapi.HandlerFunc
		}{
			{method: http.MethodGet, path: "/api/admin", pick: func(h *AuthHandlers) httpapi.HandlerFunc { return h.Admin }},
			{method: http.MethodPut, path: "/api/users", pick: func(h *AuthHandlers) httpapi.HandlerFunc { return h.SaveUser }},
			{method: http.MethodPut, path: "/api/roles", pick: func(h *AuthHandlers) httpapi.HandlerFunc { return h.SaveRole }},
			{method: http.MethodDelete, path: "/api/sessions", pick: func(h *AuthHandlers) httpapi.HandlerFunc { return h.RevokeSession }},
		}
		deniedActors := []struct {
			name  string
			actor *core.Actor
			code  int
			msg   string
		}{
			{name: "no actor", actor: nil, code: 401, msg: "Сеанс завершён\n"},
			{name: "missing users right", actor: &core.Actor{Login: "viewer", Role: "Наблюдатель", Rights: []string{}}, code: 403, msg: "Нет доступа к этой операции\n"},
			{name: "department scoped wildcard", actor: &core.Actor{Login: "scoped", Role: "Администратор", Dept: "Отдел", Rights: []string{"*"}}, code: 403, msg: "Нет доступа к этой операции\n"},
		}
		for _, ep := range endpoints {
			for _, tc := range deniedActors {
				t.Run(ep.method+" "+ep.path+"/"+tc.name, func(t *testing.T) {
					called := false
					svc := stubAuthService{
						adminOverviewFn: func(_ context.Context, _ core.Actor, _ string) (auth.AdminOverview, error) {
							called = true
							return auth.AdminOverview{}, nil
						},
						saveUserFn: func(_ context.Context, _ core.Actor, _ auth.UserInput) error { called = true; return nil },
						saveRoleFn: func(_ context.Context, _ core.Actor, _ auth.RoleInput) error { called = true; return nil },
						revokeSessionFn: func(_ context.Context, _ core.Actor, _ string) error {
							called = true
							return nil
						},
					}
					h := NewAuthHandlers(svc)
					req := httptest.NewRequest(ep.method, ep.path, strings.NewReader("{"))
					rec := serveAuthHandler(tc.actor, ep.pick(h), req)
					if called {
						t.Fatal("service must not be called when access is denied")
					}
					assertPlainError(t, rec, tc.code, tc.msg)
				})
			}
		}
	})

	t.Run("invalid json and service errors", func(t *testing.T) {
		silenceLogs(t)
		cases := []struct {
			name       string
			method     string
			path       string
			body       string
			svcErr     error
			wantStatus int
			wantBody   string
		}{
			{name: "users invalid json", method: http.MethodPut, path: "/api/users", body: "{", wantStatus: 400, wantBody: "Неверный формат запроса\n"},
			{name: "roles invalid json", method: http.MethodPut, path: "/api/roles", body: `{"rights":"create"}`, wantStatus: 400, wantBody: "Неверный формат запроса\n"},
			{name: "sessions invalid json", method: http.MethodDelete, path: "/api/sessions", body: "", wantStatus: 400, wantBody: httpapi.ErrMsgEmptyBody + "\n"},
			{name: "users conflict", method: http.MethodPut, path: "/api/users", body: `{}`, svcErr: core.Problem{Code: 409, Msg: "Логин уже занят. Для изменения выберите учётную запись в списке."}, wantStatus: 409, wantBody: "Логин уже занят. Для изменения выберите учётную запись в списке.\n"},
			{name: "roles conflict", method: http.MethodPut, path: "/api/roles", body: `{}`, svcErr: core.Problem{Code: 409, Msg: core.ErrMsgConflict}, wantStatus: 409, wantBody: core.ErrMsgConflict + "\n"},
			{name: "roles forbidden", method: http.MethodPut, path: "/api/roles", body: `{}`, svcErr: core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}, wantStatus: 403, wantBody: "Нет доступа к этой операции\n"},
			{name: "admin db failure", method: http.MethodGet, path: "/api/admin", svcErr: errors.New("secret sql"), wantStatus: 500, wantBody: core.ErrMsgInternal + "\n"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				svc := stubAuthService{
					adminOverviewFn: func(_ context.Context, _ core.Actor, _ string) (auth.AdminOverview, error) {
						return auth.AdminOverview{}, tc.svcErr
					},
					saveUserFn:      func(_ context.Context, _ core.Actor, _ auth.UserInput) error { return tc.svcErr },
					saveRoleFn:      func(_ context.Context, _ core.Actor, _ auth.RoleInput) error { return tc.svcErr },
					revokeSessionFn: func(_ context.Context, _ core.Actor, _ string) error { return tc.svcErr },
				}
				h := NewAuthHandlers(svc)
				var handler httpapi.HandlerFunc
				switch tc.path {
				case "/api/admin":
					handler = h.Admin
				case "/api/users":
					handler = h.SaveUser
				case "/api/roles":
					handler = h.SaveRole
				case "/api/sessions":
					handler = h.RevokeSession
				}
				req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
				rec := serveAuthHandler(&admin, handler, req)
				assertPlainError(t, rec, tc.wantStatus, tc.wantBody)
			})
		}
	})
}
