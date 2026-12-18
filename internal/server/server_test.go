package server

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"registry3/internal/auth"
	"registry3/internal/core"
	"registry3/internal/httpapi"
)

// testAssets возвращает тестовую файловую систему с OpenAPI и файлами UI.
func testAssets() fstest.MapFS {
	return fstest.MapFS{
		"docs/openapi.yaml":    {Data: []byte("openapi: 3.0.0\n")},
		"ui/dist/index.html":   {Data: []byte("<html>ok</html>")},
		"ui/dist/app.js":       {Data: []byte("console.log('ok')")},
		"ui/dist/sub/data.txt": {Data: []byte("nested")},
	}
}

// assertSecurityHeaders проверяет наличие всех заголовков безопасности на ответе.
func assertSecurityHeaders(t *testing.T, h http.Header) {
	t.Helper()
	want := map[string]string{
		"Cache-Control":          "no-store",
		"X-Frame-Options":        "DENY",
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "same-origin",
		"Content-Security-Policy": "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
			"frame-ancestors 'none'; base-uri 'none'; form-action 'self'",
	}
	for k, v := range want {
		if got := h.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
}

// TestOpenAPI проверяет статус, Content-Type, тело и заголовки безопасности /openapi.yaml.
func TestOpenAPI(t *testing.T) {
	rec := httptest.NewRecorder()
	Handler(testAssets()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/yaml" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if !strings.Contains(rec.Body.String(), "openapi:") {
		t.Fatalf("body = %q", rec.Body.String())
	}
	assertSecurityHeaders(t, rec.Header())
}

// TestStaticFilesAndHeaders проверяет раздачу index.html и статических файлов,
// редирект /index.html, заголовки безопасности, HEAD-запросы и 404 для
// несуществующих путей и не-root путей с завершающим слэшем.
func TestStaticFilesAndHeaders(t *testing.T) {
	h := Handler(testAssets())

	t.Run("index and security headers", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("index status = %d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "html") {
			t.Fatalf("index body = %q", rec.Body.String())
		}
		assertSecurityHeaders(t, rec.Header())
	})

	t.Run("static asset", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app.js", nil))
		if rec.Code != http.StatusOK || rec.Body.String() != "console.log('ok')" {
			t.Fatalf("app.js: status=%d body=%q", rec.Code, rec.Body.String())
		}
		assertSecurityHeaders(t, rec.Header())
	})

	t.Run("head request has no body", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/", nil))
		if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
			t.Fatalf("HEAD /: status=%d body=%q", rec.Code, rec.Body.String())
		}
	})

	t.Run("index.html redirects to root", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/index.html", nil))
		if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != "./" {
			t.Fatalf("index.html: status=%d location=%q", rec.Code, rec.Header().Get("Location"))
		}
	})

	t.Run("missing and trailing slash return 404", func(t *testing.T) {
		for _, path := range []string{"/missing", "/missing/", "/app.js/", "/sub/", "/sub/data.txt/"} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			if rec.Code != http.StatusNotFound {
				t.Errorf("GET %s status = %d, want 404", path, rec.Code)
			}
			assertSecurityHeaders(t, rec.Header())
		}
	})
}

// TestHealthz проверяет /healthz при доступной и недоступной БД через тестовый
// драйвер, а также то, что healthz не увеличивает счётчик API-запросов.
func TestHealthz(t *testing.T) {
	t.Run("database available", func(t *testing.T) {
		useStubDB(t, &stubDBConfig{})
		before := core.Calls.Load()
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		assertSecurityHeaders(t, rec.Header())
		if got := core.Calls.Load(); got != before {
			t.Fatalf("Calls changed: %d -> %d", before, got)
		}
	})

	t.Run("database unavailable", func(t *testing.T) {
		useStubDB(t, &stubDBConfig{pingErr: errors.New("connection refused")})
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if rec.Code != http.StatusServiceUnavailable || rec.Body.String() != "Database unavailable\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		assertSecurityHeaders(t, rec.Header())
	})
}

// TestMetricsForbidden проверяет отказ 403 при пустом или неверном токене /metrics.
func TestMetricsForbidden(t *testing.T) {
	t.Setenv("METRICS_TOKEN", "")
	rec := httptest.NewRecorder()
	Handler(testAssets()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("metrics without token status = %d", rec.Code)
	}

	t.Setenv("METRICS_TOKEN", "secret")
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	Handler(testAssets()).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("metrics with wrong token status = %d", rec.Code)
	}
}

// TestMetricsSuccess проверяет выдачу счётчиков /metrics с корректным токеном.
func TestMetricsSuccess(t *testing.T) {
	useStubDB(t, &stubDBConfig{})
	t.Setenv("METRICS_TOKEN", "secret")
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	Handler(testAssets()).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, metric := range []string{"sim_requests_total ", "sim_errors_total ", "sim_db_busy 0\n", "sim_uptime_seconds "} {
		if !strings.Contains(body, metric) {
			t.Errorf("metrics body missing %q:\n%s", metric, body)
		}
	}
	assertSecurityHeaders(t, rec.Header())
}

// TestNotFoundAndMethodNotAllowed фиксирует 404 для неизвестных путей (включая
// /api/ с завершающим слэшем) и 405 с заголовком Allow для известных путей с
// неподдерживаемым методом.
func TestNotFoundAndMethodNotAllowed(t *testing.T) {
	useStubDB(t, &stubDBConfig{})
	h := Handler(testAssets())

	notFound := [][2]string{
		{http.MethodGet, "/api/unknown"},
		{http.MethodPost, "/api/unknown"},
		{http.MethodDelete, "/api/unknown"},
		{http.MethodGet, "/api/"},
		{http.MethodGet, "/api"},
		{http.MethodGet, "/api/me/"},
		{http.MethodPost, "/api/me/"},
		{http.MethodGet, "/api/login/"},
		{http.MethodPost, "/api/login/"},
		{http.MethodPost, "/healthz/"},
		{http.MethodGet, "/healthz/"},
		{http.MethodGet, "/openapi.yaml/"},
	}
	for _, tc := range notFound {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(tc[0], tc[1], nil)
		req.Header.Set("X-Registry", "3")
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: status = %d, want 404", tc[0], tc[1], rec.Code)
		}
	}

	methodNotAllowed := []struct {
		method string
		path   string
		allow  string
	}{
		{http.MethodPost, "/healthz", "GET, HEAD"},
		{http.MethodPost, "/metrics", "GET, HEAD"},
		{http.MethodPost, "/openapi.yaml", "GET, HEAD"},
		{http.MethodPost, "/", "GET, HEAD"},
		{http.MethodPost, "/app.js", "GET, HEAD"},
		{http.MethodGet, "/api/login", "POST"},
		{http.MethodPost, "/api/me", "GET, HEAD"},
		{http.MethodDelete, "/api/cards", "POST, PUT"},
		{http.MethodPut, "/api/catalog", "DELETE, GET, HEAD, POST"},
		{http.MethodPost, "/api/users", "PUT"},
		{http.MethodGet, "/api/sessions", "DELETE"},
	}
	for _, tc := range methodNotAllowed {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s: status = %d, want 405", tc.method, tc.path, rec.Code)
			continue
		}
		if got := rec.Header().Get("Allow"); got != tc.allow {
			t.Errorf("%s %s: Allow = %q, want %q", tc.method, tc.path, got, tc.allow)
		}
		assertSecurityHeaders(t, rec.Header())
	}
}

// TestAPIRouteTable проверяет полноту и согласованность таблицы маршрутов /api/:
// все 28 сочетаний метод+путь уникальны, обработчики заданы, публичен только /api/login,
// все 26 переведённых маршрутов (9 auth, 7 read cards, 5 write cards/catalog и
// 5 imports) используют новые обработчики, а оставшиеся (backups) — legacy-адаптер.
func TestAPIRouteTable(t *testing.T) {
	routes := apiRoutes()
	if len(routes) != 28 {
		t.Fatalf("len(apiRoutes()) = %d, want 28", len(routes))
	}
	migratedRoutes := map[string]bool{
		"POST /api/login":      true,
		"GET /api/me":          true,
		"POST /api/logout":     true,
		"POST /api/password":   true,
		"POST /api/otp":        true,
		"GET /api/admin":       true,
		"PUT /api/users":       true,
		"PUT /api/roles":       true,
		"DELETE /api/sessions": true,
		"GET /api/values":      true,
		"GET /api/summary":     true,
		"POST /api/query":      true,
		"POST /api/export":     true,
		"GET /api/history":     true,
		"GET /api/audit":       true,
		"GET /api/catalog":     true,
		"POST /api/cards":      true,
		"PUT /api/cards":       true,
		"POST /api/bulk":       true,
		"POST /api/catalog":    true,
		"DELETE /api/catalog":  true,
		"POST /api/preview":    true,
		"GET /api/report":      true,
		"POST /api/apply":      true,
		"POST /api/undo":       true,
		"GET /api/batches":     true,
	}
	seen := make(map[string]bool, len(routes))
	publicCount := 0
	for _, route := range routes {
		key := route.method + " " + route.path
		if route.handler == nil && route.legacy == nil {
			t.Errorf("%s: nil handler", key)
		}
		if !strings.HasPrefix(route.path, "/api/") {
			t.Errorf("%s: path must start with /api/", key)
		}
		if migratedRoutes[key] {
			if route.handler == nil || route.legacy != nil {
				t.Errorf("%s: migrated route must use new handler without legacy adapter", key)
			}
		} else if route.legacy == nil || route.handler != nil {
			t.Errorf("%s: unmigrated route must use only legacy adapter", key)
		}
		if seen[key] {
			t.Errorf("duplicate route %s", key)
		}
		seen[key] = true
		if !route.auth {
			publicCount++
			if key != "POST /api/login" {
				t.Errorf("unexpected public route %s", key)
			}
		}
	}
	if publicCount != 1 {
		t.Fatalf("public routes = %d, want 1", publicCount)
	}
}

// TestAPIRouteDispatch проверяет сопоставление каждого зарегистрированного
// маршрута /api/ его обработчику через тестовую таблицу шпионов для обоих
// видов обработчиков (новый HandlerFunc и временный legacy-адаптер).
func TestAPIRouteDispatch(t *testing.T) {
	useStubDB(t, &stubDBConfig{})
	routes := apiRoutes()

	t.Run("new handler", func(t *testing.T) {
		var called []string
		spies := make([]apiRoute, len(routes))
		for i, route := range routes {
			spies[i] = route
			spies[i].auth = false
			spies[i].legacy = nil
			key := route.method + " " + route.path
			spies[i].handler = func(w http.ResponseWriter, _ *http.Request) error {
				called = append(called, key)
				return httpapi.WriteJSON(w, http.StatusOK, map[string]string{"route": key})
			}
		}
		assertRouteDispatch(t, spies, routes, &called)
	})

	t.Run("legacy adapter", func(t *testing.T) {
		var called []string
		spies := make([]apiRoute, len(routes))
		for i, route := range routes {
			spies[i] = route
			spies[i].auth = false
			spies[i].handler = nil
			key := route.method + " " + route.path
			spies[i].legacy = func(q *core.Req) {
				called = append(called, key)
				q.Send(core.M{"route": key})
			}
		}
		assertRouteDispatch(t, spies, routes, &called)
	})
}

// assertRouteDispatch проверяет, что каждый маршрут из routes вызывает ровно
// свой обработчик из spies и возвращает статус 200.
func assertRouteDispatch(t *testing.T, spies, routes []apiRoute, called *[]string) {
	t.Helper()
	h := httpapi.Chain(newMux(testAssets(), spies), httpapi.SecurityHeaders)
	for _, route := range routes {
		*called = nil
		req := httptest.NewRequest(route.method, route.path, nil)
		req.Header.Set("X-Registry", "3")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		key := route.method + " " + route.path
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status = %d, want 200 (body=%q)", key, rec.Code, rec.Body.String())
		}
		if len(*called) != 1 || (*called)[0] != key {
			t.Errorf("%s: called = %v, want [%s]", key, *called, key)
		}
	}
}

// TestAPIAuthenticationFlow проверяет текущий поток аутентификации: защищённые
// маршруты проходят через middleware requireAuth (401 без сеанса), GET /api/me
// возвращает JSON актора при активном сеансе, а POST /api/login не требует сеанса.
func TestAPIAuthenticationFlow(t *testing.T) {
	t.Run("protected routes require session", func(t *testing.T) {
		useStubDB(t, &stubDBConfig{})
		h := Handler(testAssets())
		for _, route := range apiRoutes() {
			if !route.auth {
				continue
			}
			req := httptest.NewRequest(route.method, route.path, nil)
			req.Header.Set("X-Registry", "3")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized || rec.Body.String() != "Сеанс завершён\n" {
				t.Errorf("%s %s: status=%d body=%q, want 401", route.method, route.path, rec.Code, rec.Body.String())
			}
		}
	})

	t.Run("login does not require session", func(t *testing.T) {
		useStubDB(t, &stubDBConfig{})
		req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader("{"))
		req.Header.Set("X-Registry", "3")
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest || rec.Body.String() != "Неверный формат запроса\n" {
			t.Fatalf("status=%d body=%q, want 400 invalid JSON", rec.Code, rec.Body.String())
		}
	})

	t.Run("me returns actor JSON", func(t *testing.T) {
		cfg := &stubDBConfig{
			queryRows: [][]driver.Value{{"admin", "Администратор", "", "{*}", false}},
		}
		useStubDB(t, cfg)
		t.Setenv("PASS_MIN", "14")
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.RemoteAddr = "203.0.113.10:4567"
		req.AddCookie(&http.Cookie{Name: "sim3", Value: "session-token"})
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
			t.Fatalf("Content-Type = %q", ct)
		}
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if got["Login"] != "admin" || got["Role"] != "Администратор" || got["IP"] != "203.0.113.10" || got["Min"] != float64(14) || got["OTP"] != false {
			t.Fatalf("unexpected actor JSON: %v", got)
		}
		rights, ok := got["Rights"].([]any)
		if !ok || len(rights) != 1 || rights[0] != "*" {
			t.Fatalf("Rights = %v", got["Rights"])
		}
		queries := cfg.recordedQueries()
		if len(queries) != 1 || len(queries[0].args) != 1 || queries[0].args[0] != auth.HashToken("session-token") {
			t.Fatalf("session query = %+v, want hashed cookie token", queries)
		}
	})
}
