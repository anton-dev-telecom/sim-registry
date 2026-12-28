package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/anton-dev-telecom/sim-registry/internal/auth"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
)

// stubSetupService — тестовая реализация SetupService без обращения к БД.
type stubSetupService struct {
	setupRequiredFn      func(ctx context.Context) (bool, error)
	createInitialAdminFn func(ctx context.Context, in auth.SetupInput) error
}

// SetupRequired вызывает setupRequiredFn заглушки или возвращает true.
func (s stubSetupService) SetupRequired(ctx context.Context) (bool, error) {
	if s.setupRequiredFn == nil {
		return true, nil
	}
	return s.setupRequiredFn(ctx)
}

// CreateInitialAdmin вызывает createInitialAdminFn заглушки или возвращает nil.
func (s stubSetupService) CreateInitialAdmin(ctx context.Context, in auth.SetupInput) error {
	if s.createInitialAdminFn == nil {
		return nil
	}
	return s.createInitialAdminFn(ctx, in)
}

// setupHTTPRequest создаёт HTTP-запрос с фиксированным RemoteAddr и заданными заголовками.
func setupHTTPRequest(method, path, body string, headers map[string]string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = "203.0.113.40:5678"
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return req
}

func doSetupRequest(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestSetupStatusContract проверяет контракт GET /api/setup в обычном и режиме настройки.
func TestSetupStatusContract(t *testing.T) {
	t.Run("normal mode returns exactly required false without auth or DB", func(t *testing.T) {
		cfg := &stubDBConfig{}
		useStubDB(t, cfg)
		t.Setenv("PASS_MIN", "15")
		h := Handler(testAssets())

		req := setupHTTPRequest(http.MethodGet, "/api/setup", "", nil)
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "not-a-session"})
		rec := doSetupRequest(h, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "{\"required\":false}\n" {
			t.Fatalf("status=%d body=%q, want 200 {\"required\":false}", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != httpapi.ContentTypeJSON {
			t.Fatalf("Content-Type = %q", ct)
		}
		assertSecurityHeaders(t, rec.Header())
		if got := len(cfg.recordedQueries()) + len(cfg.recordedExecs()); got != 0 {
			t.Fatalf("normal GET /api/setup made %d DB calls, want 0", got)
		}
	})

	t.Run("setup mode includes password_min from PASS_MIN", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			passMin string
			wantN   int
		}{
			{name: "default when unset", passMin: "", wantN: 12},
			{name: "configured value", passMin: "16", wantN: 16},
			{name: "default when invalid", passMin: "0", wantN: 12},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Setenv("PASS_MIN", tc.passMin)
				var calls int
				svc := stubSetupService{
					setupRequiredFn: func(context.Context) (bool, error) {
						calls++
						return true, nil
					},
				}
				h := SetupHandler(testAssets(), svc)
				rec := doSetupRequest(h, setupHTTPRequest(http.MethodGet, "/api/setup", "", nil))
				wantBody := fmt.Sprintf("{\"required\":true,\"password_min\":%d}\n", tc.wantN)
				if rec.Code != http.StatusOK || rec.Body.String() != wantBody {
					t.Fatalf("status=%d body=%q, want 200 %q", rec.Code, rec.Body.String(), wantBody)
				}
				if ct := rec.Header().Get("Content-Type"); ct != httpapi.ContentTypeJSON {
					t.Fatalf("Content-Type = %q", ct)
				}
				assertSecurityHeaders(t, rec.Header())
				if calls != 1 {
					t.Fatalf("SetupRequired calls = %d, want 1", calls)
				}
			})
		}
	})

	t.Run("status handler returns false without password_min when service says false", func(t *testing.T) {
		svc := stubSetupService{setupRequiredFn: func(context.Context) (bool, error) { return false, nil }}
		h := NewSetupHandlers(svc)
		req := setupHTTPRequest(http.MethodGet, "/api/setup", "", nil)
		rec := serveCardsHandler(nil, h.Status, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "{\"required\":false}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
	})

	t.Run("status handler maps service error", func(t *testing.T) {
		silenceLogs(t)
		svc := stubSetupService{setupRequiredFn: func(context.Context) (bool, error) {
			return false, errors.New("secret database failure")
		}}
		h := NewSetupHandlers(svc)
		req := setupHTTPRequest(http.MethodGet, "/api/setup", "", nil)
		rec := serveCardsHandler(nil, h.Status, req)
		assertPlainError(t, rec, http.StatusInternalServerError, core.ErrMsgInternal+"\n")
	})
}

// TestSetupCreateHandler проверяет успешный POST /api/setup, передаваемые в сервис
// поля и IP, отсутствие вызова сервиса при неверном JSON и лимит тела.
func TestSetupCreateHandler(t *testing.T) {
	t.Run("success passes login password and client IP", func(t *testing.T) {
		t.Setenv("PUBLIC_URL", "")
		var got auth.SetupInput
		var calls int
		svc := stubSetupService{
			createInitialAdminFn: func(_ context.Context, in auth.SetupInput) error {
				calls++
				got = in
				return nil
			},
		}
		h := NewSetupHandler(testAssets(), svc)
		req := setupHTTPRequest(http.MethodPost, "/api/setup", `{"login":"Root.Admin","password":"secret-pass-123"}`, map[string]string{
			"X-Registry": "sim",
			"Origin":     "http://registry.example",
		})
		req.Host = "registry.example"
		req.RemoteAddr = "198.51.100.23:4321"
		rec := doSetupRequest(h, req)

		if rec.Code != http.StatusOK || rec.Body.String() != "{\"success\":true}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != httpapi.ContentTypeJSON {
			t.Fatalf("Content-Type = %q", ct)
		}
		assertSecurityHeaders(t, rec.Header())
		if gotCookie := rec.Header().Get("Set-Cookie"); gotCookie != "" {
			t.Fatalf("setup must not set session cookie: %q", gotCookie)
		}
		wantIn := auth.SetupInput{Login: "Root.Admin", Password: "secret-pass-123", IP: "198.51.100.23"}
		if calls != 1 || !reflect.DeepEqual(got, wantIn) {
			t.Fatalf("calls=%d SetupInput=%#v, want %#v", calls, got, wantIn)
		}
	})

	t.Run("client IP respects withClientIP trusted proxy rules", func(t *testing.T) {
		t.Setenv("PUBLIC_URL", "https://reg.example")
		var got auth.SetupInput
		svc := stubSetupService{
			createInitialAdminFn: func(_ context.Context, in auth.SetupInput) error {
				got = in
				return nil
			},
		}
		h := SetupHandler(testAssets(), svc)
		req := setupHTTPRequest(http.MethodPost, "/api/setup", `{"login":"root","password":"password-12345"}`, map[string]string{
			"X-Registry": "sim",
			"Origin":     "https://reg.example",
			"X-Real-IP":  "203.0.113.200",
		})
		req.RemoteAddr = "127.0.0.1:1234"
		rec := doSetupRequest(h, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if got.IP != "203.0.113.200" {
			t.Fatalf("SetupInput.IP = %q, want 203.0.113.200", got.IP)
		}
	})

	t.Run("invalid JSON rejected before service", func(t *testing.T) {
		cases := []struct {
			name     string
			body     string
			wantBody string
		}{
			{name: "syntax error", body: "{", wantBody: httpapi.ErrMsgInvalidJSON + "\n"},
			{name: "empty body", body: "", wantBody: httpapi.ErrMsgEmptyBody + "\n"},
			{name: "type mismatch", body: `{"login":123}`, wantBody: httpapi.ErrMsgInvalidJSON + "\n"},
			{name: "trailing data", body: `{"login":"a"} {"login":"b"}`, wantBody: httpapi.ErrMsgTrailingData + "\n"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var calls, switched atomic.Int32
				svc := stubSetupService{
					createInitialAdminFn: func(context.Context, auth.SetupInput) error {
						calls.Add(1)
						return nil
					},
				}
				h := SetupHandler(testAssets(), svc, func() { switched.Add(1) })
				req := setupHTTPRequest(http.MethodPost, "/api/setup", tc.body, map[string]string{"X-Registry": "sim"})
				rec := doSetupRequest(h, req)
				assertPlainError(t, rec, http.StatusBadRequest, tc.wantBody)
				if calls.Load() != 0 || switched.Load() != 0 {
					t.Fatalf("calls=%d switched=%d, want 0", calls.Load(), switched.Load())
				}
			})
		}
	})

	t.Run("body limit from apiMiddleware applies", func(t *testing.T) {
		var calls atomic.Int32
		svc := stubSetupService{
			createInitialAdminFn: func(context.Context, auth.SetupInput) error {
				calls.Add(1)
				return nil
			},
		}
		h := SetupHandler(testAssets(), svc)
		req := setupHTTPRequest(http.MethodPost, "/api/setup", `{}`, map[string]string{"X-Registry": "sim"})
		req.ContentLength = httpapi.DefaultMaxBodySize + 1
		beforeCalls, beforeFailures := core.Calls.Load(), core.Failures.Load()
		rec := doSetupRequest(h, req)
		assertPlainError(t, rec, http.StatusRequestEntityTooLarge, httpapi.ErrMsgBodyTooLarge+"\n")
		if calls.Load() != 0 {
			t.Fatalf("service calls = %d, want 0", calls.Load())
		}
		if core.Calls.Load() != beforeCalls+1 || core.Failures.Load() != beforeFailures+1 {
			t.Fatalf("counters: calls %d -> %d, failures %d -> %d", beforeCalls, core.Calls.Load(), beforeFailures, core.Failures.Load())
		}
	})
}

// TestSetupCreateRegistryAndOrigin проверяет проверку X-Registry и Origin для POST /api/setup.
func TestSetupCreateRegistryAndOrigin(t *testing.T) {
	cases := []struct {
		name        string
		publicURL   string
		host        string
		registry    string
		origin      string
		wantStatus  int
		wantBody    string
		wantService bool
	}{
		{name: "missing registry header", host: "example.test", wantStatus: http.StatusForbidden, wantBody: "Нет доступа к этой операции\n"},
		{name: "wrong registry header", host: "example.test", registry: "2", wantStatus: http.StatusForbidden, wantBody: "Нет доступа к этой операции\n"},
		{name: "empty origin allowed", host: "example.test", registry: "sim", wantStatus: http.StatusOK, wantBody: "{\"success\":true}\n", wantService: true},
		{name: "matching http origin allowed", host: "example.test", registry: "sim", origin: "http://example.test", wantStatus: http.StatusOK, wantBody: "{\"success\":true}\n", wantService: true},
		{name: "evil origin forbidden", host: "example.test", registry: "sim", origin: "https://evil.example", wantStatus: http.StatusForbidden, wantBody: "Нет доступа к этой операции\n"},
		{name: "https origin without public url forbidden", host: "example.test", registry: "sim", origin: "https://example.test", wantStatus: http.StatusForbidden, wantBody: "Нет доступа к этой операции\n"},
		{name: "public url origin allowed", publicURL: "https://reg.example:80", host: "internal:38764", registry: "sim", origin: "https://reg.example", wantStatus: http.StatusOK, wantBody: "{\"success\":true}\n", wantService: true},
		{name: "public url origin mismatch forbidden", publicURL: "https://reg.example", host: "reg.example", registry: "sim", origin: "https://reg.example:443", wantStatus: http.StatusForbidden, wantBody: "Нет доступа к этой операции\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PUBLIC_URL", tc.publicURL)
			var calls, switched atomic.Int32
			svc := stubSetupService{
				createInitialAdminFn: func(context.Context, auth.SetupInput) error {
					calls.Add(1)
					return nil
				},
			}
			h := SetupHandler(testAssets(), svc, func() { switched.Add(1) })
			headers := map[string]string{}
			if tc.registry != "" {
				headers["X-Registry"] = tc.registry
			}
			if tc.origin != "" {
				headers["Origin"] = tc.origin
			}
			req := setupHTTPRequest(http.MethodPost, "/api/setup", `{"login":"root","password":"password-12345"}`, headers)
			req.Host = tc.host
			rec := doSetupRequest(h, req)

			if tc.wantStatus == http.StatusOK {
				if rec.Code != http.StatusOK || rec.Body.String() != tc.wantBody {
					t.Fatalf("status=%d body=%q, want 200 %q", rec.Code, rec.Body.String(), tc.wantBody)
				}
			} else {
				assertPlainError(t, rec, tc.wantStatus, tc.wantBody)
			}
			assertSecurityHeaders(t, rec.Header())
			wantCalls := int32(0)
			if tc.wantService {
				wantCalls = 1
			}
			if calls.Load() != wantCalls || switched.Load() != wantCalls {
				t.Fatalf("service calls=%d switched=%d, want %d", calls.Load(), switched.Load(), wantCalls)
			}
		})
	}
}

// TestSetupCreateProblemErrors проверяет маппинг 400/409 core.Problem и отсутствие переключения при ошибках.
func TestSetupCreateProblemErrors(t *testing.T) {
	silenceLogs(t)
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantBody   string
	}{
		{
			name:       "400 invalid login",
			err:        core.Problem{Code: http.StatusBadRequest, Msg: "Проверьте логин"},
			wantStatus: http.StatusBadRequest,
			wantBody:   "Проверьте логин\n",
		},
		{
			name:       "400 short password",
			err:        core.Problem{Code: http.StatusBadRequest, Msg: "Пароль от 12 символов до 256 байт"},
			wantStatus: http.StatusBadRequest,
			wantBody:   "Пароль от 12 символов до 256 байт\n",
		},
		{
			name:       "409 already completed",
			err:        core.Problem{Code: http.StatusConflict, Msg: "Первичная настройка уже выполнена"},
			wantStatus: http.StatusConflict,
			wantBody:   "Первичная настройка уже выполнена\n",
		},
		{
			name:       "409 from SQL state via core mapper",
			err:        &fakeSQLError{state: "23505"},
			wantStatus: http.StatusConflict,
			wantBody:   core.ErrMsgConflict + "\n",
		},
		{
			name:       "unknown error hidden as 500",
			err:        errors.New("secret connection string"),
			wantStatus: http.StatusInternalServerError,
			wantBody:   core.ErrMsgInternal + "\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var switched atomic.Int32
			svc := stubSetupService{
				createInitialAdminFn: func(context.Context, auth.SetupInput) error { return tc.err },
			}
			h := SetupHandler(testAssets(), svc, func() { switched.Add(1) })
			req := setupHTTPRequest(http.MethodPost, "/api/setup", `{"login":"root","password":"password-12345"}`, map[string]string{
				"X-Registry": "sim",
			})
			rec := doSetupRequest(h, req)
			assertPlainError(t, rec, tc.wantStatus, tc.wantBody)
			assertSecurityHeaders(t, rec.Header())
			if switched.Load() != 0 {
				t.Fatalf("switch callback called %d times on error", switched.Load())
			}
		})
	}
}

// TestNormalModeSetupRouteIsolation проверяет отсутствие POST /api/setup в обычном режиме.
func TestNormalModeSetupRouteIsolation(t *testing.T) {
	cfg := &stubDBConfig{}
	useStubDB(t, cfg)
	h := Handler(testAssets())

	for _, tc := range []struct {
		method string
		allow  string
	}{
		{method: http.MethodPost, allow: "GET, HEAD"},
		{method: http.MethodPut, allow: "GET, HEAD"},
		{method: http.MethodDelete, allow: "GET, HEAD"},
	} {
		for _, withRegistry := range []bool{false, true} {
			headers := map[string]string{}
			if withRegistry {
				headers["X-Registry"] = "sim"
			}
			req := setupHTTPRequest(tc.method, "/api/setup", `{"login":"root","password":"password-12345"}`, headers)
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "session"})
			rec := doSetupRequest(h, req)
			assertPlainError(t, rec, http.StatusMethodNotAllowed, "Method Not Allowed\n")
			if got := rec.Header().Get("Allow"); got != tc.allow {
				t.Errorf("%s (registry=%v): Allow = %q, want %q", tc.method, withRegistry, got, tc.allow)
			}
			assertSecurityHeaders(t, rec.Header())
		}
	}
	if got := len(cfg.recordedQueries()) + len(cfg.recordedExecs()); got != 0 {
		t.Fatalf("normal POST /api/setup made %d DB calls, want 0", got)
	}
}

// TestSetupModeRouteIsolation проверяет изоляцию маршрутов в режиме первичной настройки.
func TestSetupModeRouteIsolation(t *testing.T) {
	t.Setenv("PASS_MIN", "12")
	t.Setenv("METRICS_TOKEN", "secret")
	t.Setenv("PUBLIC_URL", "")
	var createCalls atomic.Int32
	svc := stubSetupService{
		createInitialAdminFn: func(context.Context, auth.SetupInput) error {
			createCalls.Add(1)
			return nil
		},
	}
	h := SetupHandler(testAssets(), svc)

	t.Run("static and setup status available", func(t *testing.T) {
		for _, tc := range []struct {
			method   string
			path     string
			status   int
			bodyPart string
		}{
			{method: http.MethodGet, path: "/", status: http.StatusOK, bodyPart: "<html>ok</html>"},
			{method: http.MethodGet, path: "/app.js", status: http.StatusOK, bodyPart: "console.log('ok')"},
			{method: http.MethodGet, path: "/sub/data.txt", status: http.StatusOK, bodyPart: "nested"},
			{method: http.MethodHead, path: "/app.js", status: http.StatusOK},
			{method: http.MethodGet, path: "/api/setup", status: http.StatusOK, bodyPart: "{\"required\":true,\"password_min\":12}"},
		} {
			rec := doSetupRequest(h, setupHTTPRequest(tc.method, tc.path, "", nil))
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.bodyPart) {
				t.Errorf("%s %s: status=%d body=%q, want %d containing %q", tc.method, tc.path, rec.Code, rec.Body.String(), tc.status, tc.bodyPart)
			}
			assertSecurityHeaders(t, rec.Header())
		}

		rec := doSetupRequest(h, setupHTTPRequest(http.MethodGet, "/index.html", "", nil))
		if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "./" {
			t.Errorf("/index.html: status=%d location=%q", rec.Code, rec.Header().Get("Location"))
		}
		assertSecurityHeaders(t, rec.Header())
	})

	t.Run("other API metrics openapi healthz and trailing slash unavailable", func(t *testing.T) {
		notFound := []struct{ method, path string }{
			{http.MethodGet, "/api/me"},
			{http.MethodGet, "/api/login"},
			{http.MethodPost, "/api/login"},
			{http.MethodPost, "/api/logout"},
			{http.MethodGet, "/api/values"},
			{http.MethodGet, "/api/admin"},
			{http.MethodGet, "/api/cards"},
			{http.MethodGet, "/api/unknown"},
			{http.MethodGet, "/api"},
			{http.MethodGet, "/api/"},
			{http.MethodGet, "/api/setup/"},
			{http.MethodPost, "/api/setup/"},
			{http.MethodGet, "/metrics"},
			{http.MethodPost, "/metrics"},
			{http.MethodGet, "/openapi.yaml"},
			{http.MethodPost, "/openapi.yaml"},
			{http.MethodGet, "/healthz"},
			{http.MethodGet, "/app.js/"},
		}
		for _, tc := range notFound {
			headers := map[string]string{"Authorization": "Bearer secret", "X-Registry": "sim"}
			req := setupHTTPRequest(tc.method, tc.path, `{"login":"root","password":"password-12345"}`, headers)
			rec := doSetupRequest(h, req)
			if rec.Code != http.StatusNotFound {
				t.Errorf("%s %s: status = %d, want 404 (body=%q)", tc.method, tc.path, rec.Code, rec.Body.String())
			}
			assertSecurityHeaders(t, rec.Header())
		}
	})

	t.Run("unsupported method on /api/setup returns 405", func(t *testing.T) {
		for _, method := range []string{http.MethodPut, http.MethodDelete, http.MethodPatch} {
			req := setupHTTPRequest(method, "/api/setup", `{}`, map[string]string{"X-Registry": "sim"})
			rec := doSetupRequest(h, req)
			assertPlainError(t, rec, http.StatusMethodNotAllowed, "Method Not Allowed\n")
			if got := rec.Header().Get("Allow"); got != "GET, HEAD, POST" {
				t.Errorf("%s Allow = %q, want %q", method, got, "GET, HEAD, POST")
			}
			assertSecurityHeaders(t, rec.Header())
		}
	})

	if createCalls.Load() != 0 {
		t.Fatalf("CreateInitialAdmin called %d times outside POST /api/setup", createCalls.Load())
	}
}

// TestSetupModeSwitchToNormal проверяет переключение на обычный Handler только после успешного создания.
func TestSetupModeSwitchToNormal(t *testing.T) {
	t.Setenv("PASS_MIN", "12")
	t.Setenv("PUBLIC_URL", "")
	useStubDB(t, &stubDBConfig{})

	attempt := 0
	svc := stubSetupService{
		// Всегда true: если переключения не произошло, GET /api/setup продолжит возвращать true.
		setupRequiredFn: func(context.Context) (bool, error) { return true, nil },
		createInitialAdminFn: func(_ context.Context, _ auth.SetupInput) error {
			attempt++
			switch attempt {
			case 1:
				return core.Problem{Code: http.StatusBadRequest, Msg: "Пароль от 12 символов до 256 байт"}
			case 2:
				return core.Problem{Code: http.StatusConflict, Msg: "Первичная настройка уже выполнена"}
			default:
				return nil
			}
		},
	}

	normal := Handler(testAssets())
	switcher := NewSwitchingHandler(nil)
	var switches atomic.Int32
	switcher.Set(NewSetupHandler(testAssets(), svc, func() {
		switches.Add(1)
		switcher.Set(normal)
	}))

	post := func() *httptest.ResponseRecorder {
		req := setupHTTPRequest(http.MethodPost, "/api/setup", `{"login":"root","password":"password-12345"}`, map[string]string{"X-Registry": "sim"})
		return doSetupRequest(switcher, req)
	}
	getSetupStatus := func() *httptest.ResponseRecorder {
		return doSetupRequest(switcher, setupHTTPRequest(http.MethodGet, "/api/setup", "", nil))
	}

	// Ошибки 400 и 409 не переключают режим.
	for _, tc := range []struct {
		status int
		body   string
	}{
		{status: http.StatusBadRequest, body: "Пароль от 12 символов до 256 байт\n"},
		{status: http.StatusConflict, body: "Первичная настройка уже выполнена\n"},
	} {
		rec := post()
		assertPlainError(t, rec, tc.status, tc.body)
		if switches.Load() != 0 {
			t.Fatalf("switch callback called after status %d", tc.status)
		}
		st := getSetupStatus()
		if st.Code != http.StatusOK || st.Body.String() != "{\"required\":true,\"password_min\":12}\n" {
			t.Fatalf("still expected setup mode, got status=%d body=%q", st.Code, st.Body.String())
		}
		if rec := doSetupRequest(switcher, setupHTTPRequest(http.MethodGet, "/api/me", "", nil)); rec.Code != http.StatusNotFound {
			t.Fatalf("setup isolation after error: GET /api/me status = %d, want 404", rec.Code)
		}
	}

	// Успешное создание переключает корневой обработчик на обычный режим.
	rec := post()
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"success\":true}\n" {
		t.Fatalf("successful POST: status=%d body=%q", rec.Code, rec.Body.String())
	}
	if switches.Load() != 1 {
		t.Fatalf("switches = %d, want 1", switches.Load())
	}

	st := getSetupStatus()
	if st.Code != http.StatusOK || st.Body.String() != "{\"required\":false}\n" {
		t.Fatalf("after switch GET /api/setup: status=%d body=%q, want {\"required\":false}", st.Code, st.Body.String())
	}

	// Обычные маршруты снова доступны по правилам обычного Handler.
	if rec := doSetupRequest(switcher, setupHTTPRequest(http.MethodGet, "/openapi.yaml", "", nil)); rec.Code != http.StatusOK || rec.Body.String() != "openapi: 3.0.0\n" {
		t.Errorf("after switch GET /openapi.yaml: status=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec := doSetupRequest(switcher, setupHTTPRequest(http.MethodGet, "/api/login", "", nil)); rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "POST" {
		t.Errorf("after switch GET /api/login: status=%d allow=%q, want 405 POST", rec.Code, rec.Header().Get("Allow"))
	}
	if rec := doSetupRequest(switcher, setupHTTPRequest(http.MethodGet, "/api/me", "", nil)); rec.Code != http.StatusUnauthorized {
		t.Errorf("after switch GET /api/me: status=%d, want 401 (normal auth middleware)", rec.Code)
	}

	// POST /api/setup в обычном режиме снова недоступен и не вызывает сервис повторно.
	repeat := post()
	assertPlainError(t, repeat, http.StatusMethodNotAllowed, "Method Not Allowed\n")
	if attempt != 3 || switches.Load() != 1 {
		t.Fatalf("after switch POST /api/setup reached setup service: attempt=%d switches=%d", attempt, switches.Load())
	}
}

// TestSwitchingHandler проверяет нулевое значение, атомарную замену и работу под конкурентной нагрузкой.
func TestSwitchingHandler(t *testing.T) {
	var zero SwitchingHandler
	rec := doSetupRequest(&zero, setupHTTPRequest(http.MethodGet, "/", "", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("zero SwitchingHandler status = %d, want 503", rec.Code)
	}

	h1 := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("one")) })
	h2 := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("two")) })
	s := NewSwitchingHandler(h1)
	if rec := doSetupRequest(s, setupHTTPRequest(http.MethodGet, "/", "", nil)); rec.Body.String() != "one" {
		t.Fatalf("initial body = %q, want one", rec.Body.String())
	}
	s.Set(h2)
	if rec := doSetupRequest(s, setupHTTPRequest(http.MethodGet, "/", "", nil)); rec.Body.String() != "two" {
		t.Fatalf("body after Set = %q, want two", rec.Body.String())
	}

	s.Set(h1)
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					rec := doSetupRequest(s, setupHTTPRequest(http.MethodGet, "/", "", nil))
					if rec.Code != http.StatusOK || (rec.Body.String() != "one" && rec.Body.String() != "two") {
						t.Errorf("unexpected concurrent response: status=%d body=%q", rec.Code, rec.Body.String())
						return
					}
				}
			}
		}()
	}
	for i := 0; i < 500; i++ {
		if i%2 == 0 {
			s.Set(h2)
		} else {
			s.Set(h1)
		}
	}
	close(stop)
	wg.Wait()
}
