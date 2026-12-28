package server

import (
	"database/sql/driver"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lib/pq"

	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
)

// silenceLogs отключает стандартный журнал на время теста и восстанавливает его после.
func silenceLogs(t *testing.T) {
	t.Helper()
	prev := log.Writer()
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(prev) })
}

// TestMutationRequiresRegistryHeaderAndOrigin проверяет 403 при отсутствии
// X-Registry или чужом Origin и пропуск запроса при корректных заголовках.
func TestMutationRequiresRegistryHeaderAndOrigin(t *testing.T) {
	useStubDB(t, &stubDBConfig{})
	h := Handler(testAssets())

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/cards", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("missing X-Registry status = %d", rec.Code)
	}
	if rec.Body.String() != "Нет доступа к этой операции\n" {
		t.Fatalf("missing X-Registry body = %q", rec.Body.String())
	}
	assertSecurityHeaders(t, rec.Header())

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/cards", nil)
	req.Host = "registry.example"
	req.Header.Set("X-Registry", "sim")
	req.Header.Set("Origin", "https://evil.example")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wrong Origin status = %d", rec.Code)
	}
}

// TestRegistryAndOriginRules проверяет таблицу правил X-Registry и Origin,
// включая PUBLIC_URL с портом :80, пустой Origin и GET-запросы без заголовков.
func TestRegistryAndOriginRules(t *testing.T) {
	useStubDB(t, &stubDBConfig{})
	h := Handler(testAssets())

	cases := []struct {
		name       string
		method     string
		path       string
		publicURL  string
		host       string
		registry   string
		origin     string
		wantStatus int
	}{
		{"get without headers passes middleware", http.MethodGet, "/api/me", "", "example.test", "", "", http.StatusUnauthorized},
		{"head requires registry", http.MethodHead, "/api/me", "", "example.test", "", "", http.StatusForbidden},
		{"head with registry passes middleware", http.MethodHead, "/api/me", "", "example.test", "sim", "", http.StatusUnauthorized},
		{"put without registry forbidden", http.MethodPut, "/api/users", "", "example.test", "", "", http.StatusForbidden},
		{"legacy registry value forbidden", http.MethodPost, "/api/login", "", "example.test", "3", "", http.StatusForbidden},
		{"wrong registry value forbidden", http.MethodPost, "/api/login", "", "example.test", "2", "", http.StatusForbidden},
		{"empty origin allowed", http.MethodPost, "/api/login", "", "example.test", "sim", "", http.StatusBadRequest},
		{"default http origin allowed", http.MethodPost, "/api/login", "", "example.test", "sim", "http://example.test", http.StatusBadRequest},
		{"default https origin forbidden", http.MethodPost, "/api/login", "", "example.test", "sim", "https://example.test", http.StatusForbidden},
		{"public url without port allowed", http.MethodPost, "/api/login", "https://reg.example", "internal:38764", "sim", "https://reg.example", http.StatusBadRequest},
		{"public url trims port 80", http.MethodPost, "/api/login", "https://reg.example:80", "internal:38764", "sim", "https://reg.example", http.StatusBadRequest},
		{"public url mismatch forbidden", http.MethodPost, "/api/login", "https://reg.example:80", "reg.example", "sim", "https://reg.example:80", http.StatusForbidden},
		{"public url trailing slash preserved", http.MethodPost, "/api/login", "https://reg.example/", "internal", "sim", "https://reg.example", http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PUBLIC_URL", tc.publicURL)
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader("{"))
			req.Host = tc.host
			if tc.registry != "" {
				req.Header.Set("X-Registry", tc.registry)
			}
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%q)", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}
}

// TestResolveClientIP проверяет извлечение IP клиента с учётом PUBLIC_URL,
// TRUST_PROXY, loopback-адреса пира и корректности X-Real-IP.
func TestResolveClientIP(t *testing.T) {
	cases := []struct {
		name      string
		remote    string
		publicURL string
		trust     string
		realIP    string
		want      string
	}{
		{"remote host without public url", "203.0.113.5:1234", "", "", "198.51.100.7", "203.0.113.5"},
		{"ipv6 remote host", "[2001:db8::5]:1234", "", "", "", "2001:db8::5"},
		{"remote without port", "not-a-host-port", "", "", "", ""},
		{"trust proxy ignored without public url", "127.0.0.1:1234", "", "1", "198.51.100.7", "127.0.0.1"},
		{"loopback ipv4 with public url uses real ip", "127.0.0.1:1234", "https://reg.example", "", "198.51.100.7", "198.51.100.7"},
		{"loopback ipv6 with public url uses real ip", "[::1]:1234", "https://reg.example", "", "198.51.100.7", "198.51.100.7"},
		{"loopback with invalid real ip keeps peer", "127.0.0.1:1234", "https://reg.example", "", "not-an-ip", "127.0.0.1"},
		{"loopback with empty real ip keeps peer", "127.0.0.1:1234", "https://reg.example", "", "", "127.0.0.1"},
		{"remote peer without trust proxy ignores real ip", "10.0.0.2:1234", "https://reg.example", "", "198.51.100.7", "10.0.0.2"},
		{"remote peer with trust proxy zero ignores real ip", "10.0.0.2:1234", "https://reg.example", "0", "198.51.100.7", "10.0.0.2"},
		{"remote peer with trust proxy one uses real ip", "10.0.0.2:1234", "https://reg.example", "1", "198.51.100.7", "198.51.100.7"},
		{"trust proxy one without public url ignores real ip", "10.0.0.2:1234", "", "1", "198.51.100.7", "10.0.0.2"},
		{"ipv6 real ip canonicalized", "10.0.0.2:1234", "https://reg.example", "1", "2001:0db8:0000:0000:0000:0000:0000:0001", "2001:db8::1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PUBLIC_URL", tc.publicURL)
			t.Setenv("TRUST_PROXY", tc.trust)
			req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
			req.RemoteAddr = tc.remote
			if tc.realIP != "" {
				req.Header.Set("X-Real-IP", tc.realIP)
			}
			if got := resolveClientIP(req); got != tc.want {
				t.Fatalf("resolveClientIP = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestClientIPMiddlewareAndFallback проверяет сохранение IP в контексте через
// withClientIP и вычисление IP напрямую при отсутствии middleware.
func TestClientIPMiddlewareAndFallback(t *testing.T) {
	t.Setenv("PUBLIC_URL", "https://reg.example")
	t.Setenv("TRUST_PROXY", "1")
	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.RemoteAddr = "10.0.0.2:1234"
	req.Header.Set("X-Real-IP", "198.51.100.9")

	if got := clientIP(req); got != "198.51.100.9" {
		t.Fatalf("fallback clientIP = %q", got)
	}
	var fromCtx string
	h := withClientIP(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		fromCtx = clientIP(r)
	}))
	h.ServeHTTP(httptest.NewRecorder(), req)
	if fromCtx != "198.51.100.9" {
		t.Fatalf("context clientIP = %q", fromCtx)
	}
}

// TestLimitBody413 проверяет отклонение запроса со статусом 413 при превышении
// лимита тела 20 МиБ по Content-Length и ограничение потокового чтения без него.
func TestLimitBody413(t *testing.T) {
	useStubDB(t, &stubDBConfig{})
	silenceLogs(t)
	h := Handler(testAssets())

	t.Run("known content length rejected with 413", func(t *testing.T) {
		callsBefore, failuresBefore := core.Calls.Load(), core.Failures.Load()
		req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader("{}"))
		req.Header.Set("X-Registry", "sim")
		req.ContentLength = httpapi.DefaultMaxBodySize + 1
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge || rec.Body.String() != httpapi.ErrMsgBodyTooLarge+"\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != httpapi.ContentTypeText {
			t.Fatalf("Content-Type = %q", ct)
		}
		assertSecurityHeaders(t, rec.Header())
		if core.Calls.Load() != callsBefore+1 || core.Failures.Load() != failuresBefore+1 {
			t.Fatalf("counters: calls %d->%d failures %d->%d", callsBefore, core.Calls.Load(), failuresBefore, core.Failures.Load())
		}
	})

	t.Run("streaming body capped during read", func(t *testing.T) {
		// Тело больше 20 МиБ без известного Content-Length: MaxBytesReader
		// возвращает *http.MaxBytesError при чтении сверх лимита.
		payload := `{"login":"` + strings.Repeat("a", httpapi.DefaultMaxBodySize) + `"}`
		req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(payload))
		req.Header.Set("X-Registry", "sim")
		req.ContentLength = -1
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code == http.StatusOK {
			t.Fatalf("oversized streaming body must not succeed: status=%d", rec.Code)
		}
	})
}

// TestPanicRecoveryAndErrorMapping проверяет маппинг возвращённых ошибок
// (core.Problem, *pq.Error и неизвестных) и восстановление после неожиданной
// паники в text/plain ответы без утечки внутренних деталей.
func TestPanicRecoveryAndErrorMapping(t *testing.T) {
	silenceLogs(t)
	cases := []struct {
		name       string
		err        error
		panicValue any
		shouldPan  bool
		wantStatus int
		wantBody   string
	}{
		{name: "problem 400", err: core.Problem{Code: 400, Msg: "Неверные данные"}, wantStatus: 400, wantBody: "Неверные данные\n"},
		{name: "problem 403", err: core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}, wantStatus: 403, wantBody: "Нет доступа к этой операции\n"},
		{name: "pq unique violation", err: &pq.Error{Code: "23505", Message: "duplicate key"}, wantStatus: 409, wantBody: core.ErrMsgConflict + "\n"},
		{name: "pq serialization failure", err: &pq.Error{Code: "40001"}, wantStatus: 409, wantBody: core.ErrMsgConflict + "\n"},
		{name: "pq deadlock", err: &pq.Error{Code: "40P01"}, wantStatus: 409, wantBody: core.ErrMsgConflict + "\n"},
		{name: "pq foreign key violation", err: &pq.Error{Code: "23503"}, wantStatus: 400, wantBody: core.ErrMsgBadRequest + "\n"},
		{name: "pq check violation", err: &pq.Error{Code: "23514"}, wantStatus: 400, wantBody: core.ErrMsgBadRequest + "\n"},
		{name: "pq invalid text", err: &pq.Error{Code: "22P02"}, wantStatus: 400, wantBody: core.ErrMsgBadRequest + "\n"},
		{name: "pq internal error hidden", err: &pq.Error{Code: "XX000", Message: "secret sql detail"}, wantStatus: 500, wantBody: core.ErrMsgInternal + "\n"},
		{name: "plain error hidden", err: errors.New("secret internal error"), wantStatus: 500, wantBody: core.ErrMsgInternal + "\n"},
		{name: "string panic hidden", panicValue: "secret string panic", shouldPan: true, wantStatus: 500, wantBody: core.ErrMsgInternal + "\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			callsBefore, failuresBefore := core.Calls.Load(), core.Failures.Load()
			routes := []apiRoute{{
				method: http.MethodGet,
				path:   "/api/boom",
				handler: func(http.ResponseWriter, *http.Request) error {
					if tc.shouldPan {
						panic(tc.panicValue)
					}
					return tc.err
				},
			}}
			h := httpapi.Chain(newMux(testAssets(), routes),
				httpapi.SecurityHeaders,
				httpapi.RecoverPanicsWith(httpapi.WithErrorMapper(core.MapError)),
			)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/boom", nil))
			if rec.Code != tc.wantStatus || rec.Body.String() != tc.wantBody {
				t.Fatalf("status=%d body=%q, want (%d, %q)", rec.Code, rec.Body.String(), tc.wantStatus, tc.wantBody)
			}
			if strings.Contains(rec.Body.String(), "secret") {
				t.Fatalf("internal details leaked: %q", rec.Body.String())
			}
			if ct := rec.Header().Get("Content-Type"); ct != httpapi.ContentTypeText {
				t.Fatalf("Content-Type = %q", ct)
			}
			assertSecurityHeaders(t, rec.Header())
			if core.Calls.Load() != callsBefore+1 || core.Failures.Load() != failuresBefore+1 {
				t.Fatalf("counters: calls %d->%d failures %d->%d", callsBefore, core.Calls.Load(), failuresBefore, core.Failures.Load())
			}
		})
	}
}

// TestRequestCounters проверяет подсчёт успешных и ошибочных API-запросов и
// отсутствие подсчёта служебных и статических запросов.
func TestRequestCounters(t *testing.T) {
	useStubDB(t, &stubDBConfig{queryRows: [][]driver.Value{{"admin", "Администратор", "", "{*}", false}}})
	t.Setenv("METRICS_TOKEN", "secret")
	h := Handler(testAssets())

	calls0, failures0 := core.Calls.Load(), core.Failures.Load()

	// Успешный GET /api/me с cookie активного сеанса.
	rec := httptest.NewRecorder()
	meReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	meReq.AddCookie(&http.Cookie{Name: "sim_session", Value: "session-token"})
	h.ServeHTTP(rec, meReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("me status = %d", rec.Code)
	}
	// Ошибка 403 (нет X-Registry).
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/cards", nil))
	// Неизвестный маршрут /api/unknown — 404 от ServeMux (не доходит до API-middleware).
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/unknown", nil))
	// Служебные и статические маршруты.
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/healthz", nil))
	metricsReq := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	metricsReq.Header.Set("Authorization", "Bearer secret")
	h.ServeHTTP(httptest.NewRecorder(), metricsReq)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	if got := core.Calls.Load() - calls0; got != 2 {
		t.Fatalf("Calls delta = %d, want 2", got)
	}
	if got := core.Failures.Load() - failures0; got != 1 {
		t.Fatalf("Failures delta = %d, want 1", got)
	}
}

// TestStatusRecorder проверяет неявный статус 200, явный статус, игнорирование
// повторного WriteHeader и Unwrap.
func TestStatusRecorder(t *testing.T) {
	rec := httptest.NewRecorder()
	sr := &statusRecorder{ResponseWriter: rec, status: http.StatusOK}
	if _, err := sr.Write([]byte("ok")); err != nil {
		t.Fatalf("write: %v", err)
	}
	sr.WriteHeader(http.StatusInternalServerError)
	if sr.status != http.StatusOK || rec.Code != http.StatusOK || sr.wroteHeader != true {
		t.Fatalf("implicit status: status=%d code=%d", sr.status, rec.Code)
	}
	if sr.Unwrap() != rec {
		t.Fatal("Unwrap did not return underlying recorder")
	}

	rec2 := httptest.NewRecorder()
	sr2 := &statusRecorder{ResponseWriter: rec2, status: http.StatusOK}
	sr2.WriteHeader(http.StatusConflict)
	sr2.WriteHeader(http.StatusOK)
	if sr2.status != http.StatusConflict || rec2.Code != http.StatusConflict {
		t.Fatalf("explicit status: status=%d code=%d", sr2.status, rec2.Code)
	}
}
