package server

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anton-dev-telecom/sim-registry/internal/auth"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
	"github.com/anton-dev-telecom/sim-registry/internal/system"
)

// stubSystemService — тестовая реализация SystemService без обращения к БД.
// Метод делегирует вызов systemFn или возвращает нулевой результат.
type stubSystemService struct {
	systemFn func(ctx context.Context, actor core.Actor) (system.SystemStatus, error)
}

// System вызывает systemFn заглушки.
func (s stubSystemService) System(ctx context.Context, actor core.Actor) (system.SystemStatus, error) {
	if s.systemFn == nil {
		return system.SystemStatus{}, nil
	}
	return s.systemFn(ctx, actor)
}

// serveSystemHandler выполняет HTTP-запрос через httpapi.Adapter с маппером
// core.MapError и, при не-nil actor, помещает актора в контекст запроса.
func serveSystemHandler(actor *core.Actor, h httpapi.HandlerFunc, req *http.Request) *httptest.ResponseRecorder {
	return serveCardsHandler(actor, h, req)
}

// TestSystemHandler проверяет GET /api/system: JSON-контракт полей версии
// приложения (appVersion), версии PostgreSQL, размера, счётчиков, аптайма и
// пула без полей copies и time, права администратора, ошибки сервиса и
// отсутствие актора.
func TestSystemHandler(t *testing.T) {
	actor := core.Actor{Login: "admin", Dept: "", Rights: []string{"*"}}

	t.Run("returns system status JSON without copies and time", func(t *testing.T) {
		var gotActor core.Actor
		svc := stubSystemService{
			systemFn: func(_ context.Context, a core.Actor) (system.SystemStatus, error) {
				gotActor = a
				return system.SystemStatus{
					AppVersion: "0.1.0",
					Version:    "16.4",
					Size:       123456,
					Requests:   7,
					Errors:     2,
					Uptime:     "1h2m3s",
					Pool:       4,
				}, nil
			},
		}
		req := httptest.NewRequest(http.MethodGet, "/api/system", nil)
		req.RemoteAddr = "203.0.113.15:1234"
		rec := serveSystemHandler(&actor, NewSystemHandlers(svc).System, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != httpapi.ContentTypeJSON {
			t.Fatalf("Content-Type = %q", ct)
		}
		if gotActor.Login != "admin" || gotActor.IP != "203.0.113.15" {
			t.Fatalf("actor = %#v", gotActor)
		}
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if len(got) != 7 {
			t.Fatalf("response fields = %d (%v), want 7", len(got), got)
		}
		if got["appVersion"] != "0.1.0" || got["version"] != "16.4" || got["size"] != float64(123456) ||
			got["requests"] != float64(7) || got["errors"] != float64(2) ||
			got["uptime"] != "1h2m3s" || got["pool"] != float64(4) {
			t.Fatalf("unexpected response: %v", got)
		}
		if _, ok := got["copies"]; ok {
			t.Fatalf("response contains removed field copies: %v", got)
		}
		if _, ok := got["time"]; ok {
			t.Fatalf("response contains removed field time: %v", got)
		}
	})

	t.Run("zero status serializes expected fields only", func(t *testing.T) {
		svc := stubSystemService{}
		req := httptest.NewRequest(http.MethodGet, "/api/system", nil)
		rec := serveSystemHandler(&actor, NewSystemHandlers(svc).System, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		if strings.Contains(body, `"copies"`) || strings.Contains(body, `"time"`) {
			t.Fatalf("body = %q, must not contain copies or time", body)
		}
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if len(got) != 7 {
			t.Fatalf("response fields = %d (%v), want 7", len(got), got)
		}
		for _, field := range []string{"appVersion", "version", "size", "requests", "errors", "uptime", "pool"} {
			if _, ok := got[field]; !ok {
				t.Errorf("response missing field %q: %v", field, got)
			}
		}
	})

	t.Run("nil default service still guards rights", func(t *testing.T) {
		h := NewSystemHandlers(nil)
		rec := serveSystemHandler(&core.Actor{Login: "guest"}, h.System, httptest.NewRequest(http.MethodGet, "/api/system", nil))
		assertPlainError(t, rec, http.StatusForbidden, "Нет доступа к этой операции\n")
	})

	t.Run("missing admin right returns 403 before service", func(t *testing.T) {
		for _, denied := range []core.Actor{
			{Login: "guest"},
			{Login: "guest", Rights: []string{"backup"}},
		} {
			called := false
			svc := stubSystemService{
				systemFn: func(_ context.Context, _ core.Actor) (system.SystemStatus, error) {
					called = true
					return system.SystemStatus{}, nil
				},
			}
			rec := serveSystemHandler(&denied, NewSystemHandlers(svc).System,
				httptest.NewRequest(http.MethodGet, "/api/system", nil))
			if called {
				t.Fatal("service must not be called without admin rights")
			}
			assertPlainError(t, rec, http.StatusForbidden, "Нет доступа к этой операции\n")
		}
	})

	t.Run("service errors mapped without leaking details", func(t *testing.T) {
		silenceLogs(t)
		svc := stubSystemService{
			systemFn: func(_ context.Context, _ core.Actor) (system.SystemStatus, error) {
				return system.SystemStatus{}, errors.New("secret database detail")
			},
		}
		rec := serveSystemHandler(&actor, NewSystemHandlers(svc).System,
			httptest.NewRequest(http.MethodGet, "/api/system", nil))
		assertPlainError(t, rec, http.StatusInternalServerError, core.ErrMsgInternal+"\n")
		if strings.Contains(rec.Body.String(), "secret") {
			t.Fatalf("internal details leaked: %q", rec.Body.String())
		}
	})

	t.Run("missing actor returns 401", func(t *testing.T) {
		called := false
		svc := stubSystemService{
			systemFn: func(_ context.Context, _ core.Actor) (system.SystemStatus, error) {
				called = true
				return system.SystemStatus{}, nil
			},
		}
		rec := serveSystemHandler(nil, NewSystemHandlers(svc).System,
			httptest.NewRequest(http.MethodGet, "/api/system", nil))
		if called {
			t.Fatal("service must not be called without actor")
		}
		assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
	})
}

// TestSystemRights проверяет, что маршрут GET /api/system требует прав
// администратора (отсутствие подразделения и право "*") и не вызывает сервис
// при отказе; прочие права доступ не дают.
func TestSystemRights(t *testing.T) {
	denied := []core.Actor{
		{Login: "guest"},
		{Login: "operator", Rights: []string{"users", "edit"}},
		{Login: "backup-only", Rights: []string{"backup"}},
		{Login: "backup-users", Rights: []string{"backup", "users"}},
		{Login: "scoped-star", Dept: "Отдел", Rights: []string{"*"}},
		{Login: "scoped-backup", Dept: "Отдел", Rights: []string{"backup"}},
	}
	for _, actor := range denied {
		t.Run(actor.Login, func(t *testing.T) {
			called := false
			svc := stubSystemService{
				systemFn: func(_ context.Context, _ core.Actor) (system.SystemStatus, error) {
					called = true
					return system.SystemStatus{}, nil
				},
			}
			h := NewSystemHandlers(svc)
			systemRec := serveSystemHandler(&actor, h.System, httptest.NewRequest(http.MethodGet, "/api/system", nil))
			if called {
				t.Fatal("System service called without admin rights")
			}
			assertPlainError(t, systemRec, http.StatusForbidden, "Нет доступа к этой операции\n")
		})
	}
}

// TestSystemRoutesWithStubService проверяет сквозную маршрутизацию GET /api/system
// через newMux: requireAuth загружает актора, обработчик вызывает подменённый
// SystemService с клиентским IP, без сеанса возвращается 401, а удалённый
// POST /api/backup и неверный метод /api/system не вызывают сервис.
func TestSystemRoutesWithStubService(t *testing.T) {
	sessionRow := [][]driver.Value{{"operator", "Администратор", "", "{*}", false}}
	useStubDB(t, &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
		"UPDATE sessions SET seen=now()": sessionRow,
	}})

	var calls []string
	var gotActors []core.Actor
	svc := stubSystemService{
		systemFn: func(_ context.Context, a core.Actor) (system.SystemStatus, error) {
			calls = append(calls, "GET /api/system")
			gotActors = append(gotActors, a)
			return system.SystemStatus{AppVersion: "dev", Version: "16.4"}, nil
		},
	}
	h := httpapi.Chain(newMux(testAssets(), apiRoutesWithServices(nil, nil, nil, svc)),
		httpapi.SecurityHeaders,
		httpapi.RecoverPanicsWith(httpapi.WithErrorMapper(core.MapError)),
	)

	makeReq := func(method, path string) *http.Request {
		req := newAuthTestRequest(method, path, "", "session-raw")
		req.Header.Set("X-Registry", "sim")
		if _, err := req.Cookie(auth.CookieName); err != nil {
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "session-raw"})
		}
		req.RemoteAddr = "198.51.100.88:4321"
		return req
	}

	t.Run("GET /api/system", func(t *testing.T) {
		calls, gotActors = nil, nil
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, makeReq(http.MethodGet, "/api/system"))
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if len(calls) != 1 || calls[0] != "GET /api/system" || len(gotActors) != 1 {
			t.Fatalf("calls=%v actors=%v, want [GET /api/system]", calls, gotActors)
		}
		if a := gotActors[0]; a.Login != "operator" || a.IP != "198.51.100.88" {
			t.Fatalf("actor = %#v", a)
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if _, ok := body["copies"]; ok {
			t.Fatalf("response contains copies: %v", body)
		}
		if _, ok := body["time"]; ok {
			t.Fatalf("response contains time: %v", body)
		}

		callsBefore := len(calls)
		unauth := makeReq(http.MethodGet, "/api/system")
		unauth.Header.Del("Cookie")
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, unauth)
		assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
		if len(calls) != callsBefore {
			t.Fatal("service must not be called without a session")
		}
	})

	t.Run("removed backup route and wrong method do not call service", func(t *testing.T) {
		calls = nil
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, makeReq(http.MethodPost, "/api/backup"))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("POST /api/backup status=%d, want 404", rec.Code)
		}
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, makeReq(http.MethodPost, "/api/system"))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("POST /api/system status=%d, want 405", rec.Code)
		}
		if len(calls) != 0 {
			t.Fatalf("service called for rejected routes: %v", calls)
		}
	})
}
