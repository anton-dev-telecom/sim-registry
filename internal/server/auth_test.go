package server

import (
	"context"
	"database/sql/driver"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/lib/pq"
	"golang.org/x/crypto/bcrypt"

	"registry3/internal/auth"
	"registry3/internal/core"
	"registry3/internal/httpapi"
)

// testSessionProblem возвращает ошибку 401 «Сеанс завершён», которую возвращает auth.LoadActor.
func testSessionProblem() core.Problem {
	return core.Problem{Code: http.StatusUnauthorized, Msg: "Сеанс завершён"}
}

// TestActorContextHelpers проверяет сохранение и извлечение core.Actor из контекста запроса.
func TestActorContextHelpers(t *testing.T) {
	t.Run("missing actor", func(t *testing.T) {
		actor, ok := actorFromContext(context.Background())
		if ok || !reflect.DeepEqual(actor, core.Actor{}) {
			t.Fatalf("actor = %#v, ok = %t, want zero and false", actor, ok)
		}
	})

	t.Run("stored actor roundtrip", func(t *testing.T) {
		want := core.Actor{
			Login:  "ivanov",
			Role:   "Инженер",
			Dept:   "Отдел",
			IP:     "192.0.2.10",
			Rights: []string{"edit"},
			OTP:    true,
			Min:    12,
		}
		ctx := contextWithActor(context.Background(), want)
		got, ok := actorFromContext(ctx)
		if !ok || !reflect.DeepEqual(got, want) {
			t.Fatalf("actorFromContext = (%#v, %t), want (%#v, true)", got, ok, want)
		}
	})
}

// TestRequireAuthMiddleware проверяет middleware аутентификации с тестовой
// заглушкой загрузчика: успешную аутентификацию, отсутствие cookie, неизвестный
// сеанс и ошибки БД в прежнем формате text/plain.
func TestRequireAuthMiddleware(t *testing.T) {
	t.Run("success stores actor with client ip in context", func(t *testing.T) {
		t.Setenv("PUBLIC_URL", "https://reg.example")
		t.Setenv("TRUST_PROXY", "1")
		var gotToken string
		loader := func(_ context.Context, token string) (core.Actor, error) {
			gotToken = token
			return core.Actor{
				Login:  "operator",
				Role:   "Оператор",
				Dept:   "Отдел",
				Rights: []string{"create"},
				OTP:    true,
				Min:    14,
			}, nil
		}
		var ctxActor core.Actor
		var ctxOK bool
		var reqActor core.Actor
		next := adaptLegacy(func(q *core.Req) {
			reqActor = q.Actor
			q.Send(core.M{"ok": true})
		})
		h := withClientIP(requireAuth(loader)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctxActor, ctxOK = actorFromContext(r.Context())
			next.ServeHTTP(w, r)
		})))

		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.RemoteAddr = "10.0.0.2:1234"
		req.Header.Set("X-Real-IP", "198.51.100.7")
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "raw-secret"})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK || rec.Body.String() != "{\"ok\":true}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if gotToken != auth.HashToken("raw-secret") {
			t.Fatalf("loader token = %q, want %q", gotToken, auth.HashToken("raw-secret"))
		}
		want := core.Actor{
			Login:  "operator",
			Role:   "Оператор",
			Dept:   "Отдел",
			IP:     "198.51.100.7",
			Rights: []string{"create"},
			OTP:    true,
			Min:    14,
		}
		if !ctxOK || !reflect.DeepEqual(ctxActor, want) {
			t.Fatalf("context actor = (%#v, %t), want %#v", ctxActor, ctxOK, want)
		}
		if !reflect.DeepEqual(reqActor, want) {
			t.Fatalf("legacy req actor = %#v, want %#v", reqActor, want)
		}
	})

	t.Run("missing cookie returns 401", func(t *testing.T) {
		called := false
		var gotToken string
		loader := func(_ context.Context, token string) (core.Actor, error) {
			gotToken = token
			return core.Actor{}, testSessionProblem()
		}
		h := requireAuth(loader)(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			called = true
		}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/me", nil))

		if called {
			t.Fatal("next handler must not run without session")
		}
		if gotToken != "" {
			t.Fatalf("loader token = %q, want empty", gotToken)
		}
		assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
	})

	t.Run("unknown session returns 401", func(t *testing.T) {
		called := false
		var gotToken string
		loader := func(_ context.Context, token string) (core.Actor, error) {
			gotToken = token
			return core.Actor{}, testSessionProblem()
		}
		h := requireAuth(loader)(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			called = true
		}))
		req := httptest.NewRequest(http.MethodGet, "/api/summary", nil)
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "expired-token"})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if called {
			t.Fatal("next handler must not run for unknown session")
		}
		if gotToken != auth.HashToken("expired-token") {
			t.Fatalf("loader token = %q, want hashed expired-token", gotToken)
		}
		assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
	})

	t.Run("database errors mapped without leaking details", func(t *testing.T) {
		silenceLogs(t)
		cases := []struct {
			name       string
			err        error
			wantStatus int
			wantBody   string
		}{
			{
				name:       "plain db error",
				err:        errors.New("secret connection failure"),
				wantStatus: http.StatusInternalServerError,
				wantBody:   core.ErrMsgInternal + "\n",
			},
			{
				name:       "postgres internal error",
				err:        &pq.Error{Code: "XX000", Message: "secret sql failure"},
				wantStatus: http.StatusInternalServerError,
				wantBody:   core.ErrMsgInternal + "\n",
			},
			{
				name:       "postgres serialization conflict",
				err:        &pq.Error{Code: "40001", Message: "secret serialization"},
				wantStatus: http.StatusConflict,
				wantBody:   core.ErrMsgConflict + "\n",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				called := false
				loader := func(_ context.Context, _ string) (core.Actor, error) {
					return core.Actor{}, tc.err
				}
				h := requireAuth(loader)(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
					called = true
				}))
				req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
				req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "token"})
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)

				if called {
					t.Fatal("next handler must not run on loader error")
				}
				assertPlainError(t, rec, tc.wantStatus, tc.wantBody)
				if strings.Contains(rec.Body.String(), "secret") {
					t.Fatalf("internal details leaked: %q", rec.Body.String())
				}
			})
		}
	})
}

// TestSessionToken проверяет чтение cookie sim3 из HTTP-запроса и хеширование
// её значения через auth.HashToken.
func TestSessionToken(t *testing.T) {
	cases := []struct {
		name    string
		cookies []*http.Cookie
		nilReq  bool
		want    string
	}{
		{name: "nil request", nilReq: true, want: ""},
		{name: "no cookies", want: ""},
		{name: "unrelated cookie", cookies: []*http.Cookie{{Name: "other", Value: "secret"}}, want: ""},
		{name: "sim3 cookie", cookies: []*http.Cookie{{Name: auth.CookieName, Value: "secret"}}, want: auth.HashToken("secret")},
		{
			name:    "sim3 among other cookies",
			cookies: []*http.Cookie{{Name: "other", Value: "x"}, {Name: auth.CookieName, Value: "raw-token"}},
			want:    auth.HashToken("raw-token"),
		},
		{name: "empty sim3 value keeps legacy hash", cookies: []*http.Cookie{{Name: auth.CookieName, Value: ""}}, want: auth.HashToken("")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var req *http.Request
			if !tc.nilReq {
				req = httptest.NewRequest(http.MethodGet, "/api/me", nil)
				for _, c := range tc.cookies {
					req.AddCookie(c)
				}
			}
			if got := sessionToken(req); got != tc.want {
				t.Fatalf("sessionToken = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestLoadActorWithStubDB проверяет, что auth.LoadActor использует общий запрос
// сеанса, продлевает активный сеанс и корректно работает с тестовой БД-заглушкой.
func TestLoadActorWithStubDB(t *testing.T) {
	cfg := &stubDBConfig{
		queryRows: [][]driver.Value{{"operator", "Оператор", "Отдел", "{create}", true}},
	}
	useStubDB(t, cfg)
	t.Setenv("PASS_MIN", "13")

	actor, err := auth.LoadActor(context.Background(), auth.HashToken("raw-token"))
	if err != nil {
		t.Fatalf("LoadActor error: %v", err)
	}
	if actor.Login != "operator" || actor.Role != "Оператор" || actor.Dept != "Отдел" ||
		!reflect.DeepEqual(actor.Rights, []string{"create"}) || !actor.OTP || actor.Min != 13 || actor.IP != "" {
		t.Fatalf("actor = %#v", actor)
	}

	queries := cfg.recordedQueries()
	if len(queries) != 1 {
		t.Fatalf("queries count = %d, want 1", len(queries))
	}
	if !strings.Contains(queries[0].query, "UPDATE sessions SET seen=now()") ||
		len(queries[0].args) != 1 || queries[0].args[0] != auth.HashToken("raw-token") {
		t.Fatalf("unexpected session query call: %+v", queries[0])
	}
}

// TestHandlerAuthIntegration проверяет сквозной поток через Handler: неизвестный
// сеанс и ошибку БД на защищённом маршруте, а также публичный POST /api/login
// без cookie сеанса.
func TestHandlerAuthIntegration(t *testing.T) {
	t.Run("unknown session through handler", func(t *testing.T) {
		useStubDB(t, &stubDBConfig{})
		failuresBefore := core.Failures.Load()
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "stale"})
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, req)

		assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
		assertSecurityHeaders(t, rec.Header())
		if core.Failures.Load() != failuresBefore+1 {
			t.Fatalf("Failures = %d, want %d", core.Failures.Load(), failuresBefore+1)
		}
	})

	t.Run("database error through handler", func(t *testing.T) {
		silenceLogs(t)
		useStubDB(t, &stubDBConfig{queryErr: &pq.Error{Code: "XX000", Message: "secret db detail"}})
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "token"})
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, req)

		assertPlainError(t, rec, http.StatusInternalServerError, core.ErrMsgInternal+"\n")
		assertSecurityHeaders(t, rec.Header())
		if strings.Contains(rec.Body.String(), "secret") {
			t.Fatalf("internal details leaked: %q", rec.Body.String())
		}
	})

	t.Run("public login succeeds without session cookie", func(t *testing.T) {
		hash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
		if err != nil {
			t.Fatalf("bcrypt: %v", err)
		}
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"SELECT pass,otp,directory": {{string(hash), "", false}},
				"FOR UPDATE":                {{"admin"}},
			},
		}
		useStubDB(t, cfg)
		req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"login":"admin","password":"secret"}`))
		req.RemoteAddr = "203.0.113.77:4567"
		req.Header.Set("X-Registry", "3")
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, req)

		if rec.Code != http.StatusOK || rec.Body.String() != "{\"success\":true}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		cookies := rec.Result().Cookies()
		if len(cookies) != 1 || cookies[0].Name != auth.CookieName || cookies[0].Value == "" ||
			!cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Path != "/" {
			t.Fatalf("unexpected session cookies: %+v", cookies)
		}
		if cfg.commits.Load() != 1 {
			t.Fatalf("commits = %d, want 1", cfg.commits.Load())
		}
		var inserted bool
		for _, call := range cfg.recordedExecs() {
			if strings.Contains(call.query, "INSERT INTO sessions") {
				inserted = true
				if len(call.args) != 3 || call.args[0] != auth.HashToken(cookies[0].Value) {
					t.Fatalf("session insert args = %v, want hashed cookie token", call.args)
				}
			}
		}
		if !inserted {
			t.Fatal("session insert was not executed")
		}
	})
}

// assertPlainError проверяет статус, тело и Content-Type text/plain ошибочного ответа.
func assertPlainError(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantBody string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body=%q)", rec.Code, wantStatus, rec.Body.String())
	}
	if rec.Body.String() != wantBody {
		t.Fatalf("body = %q, want %q", rec.Body.String(), wantBody)
	}
	if ct := rec.Header().Get("Content-Type"); ct != httpapi.ContentTypeText {
		t.Fatalf("Content-Type = %q, want %q", ct, httpapi.ContentTypeText)
	}
}
