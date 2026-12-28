package server

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anton-dev-telecom/sim-registry/internal/auth"
	"github.com/anton-dev-telecom/sim-registry/internal/backups"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
)

// stubBackupsService — тестовая реализация BackupsService без обращения к БД.
// Каждый метод делегирует вызов соответствующей функции или возвращает нулевой результат.
type stubBackupsService struct {
	systemFn func(ctx context.Context, actor core.Actor) (backups.SystemStatus, error)
	backupFn func(ctx context.Context, actor core.Actor) (backups.BackupResult, error)
}

// System вызывает systemFn заглушки.
func (s stubBackupsService) System(ctx context.Context, actor core.Actor) (backups.SystemStatus, error) {
	if s.systemFn == nil {
		return backups.SystemStatus{}, nil
	}
	return s.systemFn(ctx, actor)
}

// Backup вызывает backupFn заглушки.
func (s stubBackupsService) Backup(ctx context.Context, actor core.Actor) (backups.BackupResult, error) {
	if s.backupFn == nil {
		return backups.BackupResult{}, nil
	}
	return s.backupFn(ctx, actor)
}

// serveBackupsHandler выполняет HTTP-запрос через httpapi.Adapter с маппером
// core.MapError и, при не-nil actor, помещает актора в контекст запроса.
func serveBackupsHandler(actor *core.Actor, h httpapi.HandlerFunc, req *http.Request) *httptest.ResponseRecorder {
	return serveCardsHandler(actor, h, req)
}

// TestBackupsSystemHandler проверяет GET /api/system: JSON-контракт полей
// версии приложения (appVersion), версии PostgreSQL, размера, копий с датой,
// времени, счётчиков, аптайма и пула, не-nil массив копий, права, ошибки
// сервиса и отсутствие актора.
func TestBackupsSystemHandler(t *testing.T) {
	actor := core.Actor{Login: "admin", Dept: "", Rights: []string{"*"}}
	date := time.Date(2026, 12, 18, 10, 20, 30, 0, time.UTC)

	t.Run("returns full system status JSON", func(t *testing.T) {
		var gotActor core.Actor
		svc := stubBackupsService{
			systemFn: func(_ context.Context, a core.Actor) (backups.SystemStatus, error) {
				gotActor = a
				return backups.SystemStatus{
					AppVersion: "0.1.0",
					Version:    "16.4",
					Size:       123456,
					Copies: []backups.Copy{
						{Name: "SIM-20261218-102030-abcdef.dump", Bytes: 42, Date: date},
					},
					Time:     "02:00",
					Requests: 7,
					Errors:   2,
					Uptime:   "1h2m3s",
					Pool:     4,
				}, nil
			},
		}
		req := httptest.NewRequest(http.MethodGet, "/api/system", nil)
		req.RemoteAddr = "203.0.113.15:1234"
		rec := serveBackupsHandler(&actor, NewBackupsHandlers(svc).System, req)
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
		if len(got) != 9 {
			t.Fatalf("response fields = %d (%v), want 9", len(got), got)
		}
		if got["appVersion"] != "0.1.0" || got["version"] != "16.4" || got["size"] != float64(123456) ||
			got["time"] != "02:00" || got["requests"] != float64(7) || got["errors"] != float64(2) ||
			got["uptime"] != "1h2m3s" || got["pool"] != float64(4) {
			t.Fatalf("unexpected response: %v", got)
		}
		copies, ok := got["copies"].([]any)
		if !ok || len(copies) != 1 {
			t.Fatalf("copies = %v", got["copies"])
		}
		copyItem, ok := copies[0].(map[string]any)
		if !ok || len(copyItem) != 3 {
			t.Fatalf("copy = %v", copies[0])
		}
		if copyItem["name"] != "SIM-20261218-102030-abcdef.dump" || copyItem["bytes"] != float64(42) ||
			copyItem["date"] != "2026-12-18T10:20:30Z" {
			t.Fatalf("copy fields = %v", copyItem)
		}
		if _, err := time.Parse(time.RFC3339, copyItem["date"].(string)); err != nil {
			t.Fatalf("copy date is not RFC3339: %v", err)
		}
	})

	t.Run("empty copies serialize as array", func(t *testing.T) {
		svc := stubBackupsService{}
		req := httptest.NewRequest(http.MethodGet, "/api/system", nil)
		rec := serveBackupsHandler(&actor, NewBackupsHandlers(svc).System, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		if !strings.Contains(body, `"copies":[]`) || strings.Contains(body, `"copies":null`) {
			t.Fatalf("body = %q, want empty copies array", body)
		}
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		for _, field := range []string{"appVersion", "version", "size", "copies", "time", "requests", "errors", "uptime", "pool"} {
			if _, ok := got[field]; !ok {
				t.Errorf("response missing field %q: %v", field, got)
			}
		}
	})

	t.Run("missing admin right returns 403 before service", func(t *testing.T) {
		for _, denied := range []core.Actor{
			{Login: "guest"},
			{Login: "guest", Rights: []string{"backup"}},
		} {
			called := false
			svc := stubBackupsService{
				systemFn: func(_ context.Context, _ core.Actor) (backups.SystemStatus, error) {
					called = true
					return backups.SystemStatus{}, nil
				},
			}
			rec := serveBackupsHandler(&denied, NewBackupsHandlers(svc).System,
				httptest.NewRequest(http.MethodGet, "/api/system", nil))
			if called {
				t.Fatal("service must not be called without admin rights")
			}
			assertPlainError(t, rec, http.StatusForbidden, "Нет доступа к этой операции\n")
		}
	})

	t.Run("service errors mapped without leaking details", func(t *testing.T) {
		silenceLogs(t)
		svc := stubBackupsService{
			systemFn: func(_ context.Context, _ core.Actor) (backups.SystemStatus, error) {
				return backups.SystemStatus{}, errors.New("secret database detail")
			},
		}
		rec := serveBackupsHandler(&actor, NewBackupsHandlers(svc).System,
			httptest.NewRequest(http.MethodGet, "/api/system", nil))
		assertPlainError(t, rec, http.StatusInternalServerError, core.ErrMsgInternal+"\n")
		if strings.Contains(rec.Body.String(), "secret") {
			t.Fatalf("internal details leaked: %q", rec.Body.String())
		}
	})

	t.Run("missing actor returns 401", func(t *testing.T) {
		called := false
		svc := stubBackupsService{
			systemFn: func(_ context.Context, _ core.Actor) (backups.SystemStatus, error) {
				called = true
				return backups.SystemStatus{}, nil
			},
		}
		rec := serveBackupsHandler(nil, NewBackupsHandlers(svc).System,
			httptest.NewRequest(http.MethodGet, "/api/system", nil))
		if called {
			t.Fatal("service must not be called without actor")
		}
		assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
	})
}

// TestBackupsBackupHandler проверяет POST /api/backup: успешный ответ с именем
// файла без разбора тела, права, маппинг ошибок блокировки/pg_dump/внутренних
// сбоев и параллельный запуск с занятой блокировкой.
func TestBackupsBackupHandler(t *testing.T) {
	actor := core.Actor{Login: "admin", Dept: "", Rights: []string{"*"}}

	t.Run("success returns backup name and ignores body", func(t *testing.T) {
		var gotActor core.Actor
		svc := stubBackupsService{
			backupFn: func(_ context.Context, a core.Actor) (backups.BackupResult, error) {
				gotActor = a
				return backups.BackupResult{Name: "SIM-20261218-102030-abcdef.dump"}, nil
			},
		}
		req := httptest.NewRequest(http.MethodPost, "/api/backup", strings.NewReader("not-json"))
		req.RemoteAddr = "203.0.113.20:4321"
		rec := serveBackupsHandler(&actor, NewBackupsHandlers(svc).Backup, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "{\"name\":\"SIM-20261218-102030-abcdef.dump\"}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != httpapi.ContentTypeJSON {
			t.Fatalf("Content-Type = %q", ct)
		}
		if gotActor.Login != "admin" || gotActor.IP != "203.0.113.20" {
			t.Fatalf("actor = %#v", gotActor)
		}
	})

	t.Run("missing admin right returns 403 before service", func(t *testing.T) {
		for _, denied := range []core.Actor{
			{Login: "guest"},
			{Login: "guest", Rights: []string{"backup"}},
		} {
			called := false
			svc := stubBackupsService{
				backupFn: func(_ context.Context, _ core.Actor) (backups.BackupResult, error) {
					called = true
					return backups.BackupResult{}, nil
				},
			}
			rec := serveBackupsHandler(&denied, NewBackupsHandlers(svc).Backup,
				httptest.NewRequest(http.MethodPost, "/api/backup", nil))
			if called {
				t.Fatal("service must not be called without admin rights")
			}
			assertPlainError(t, rec, http.StatusForbidden, "Нет доступа к этой операции\n")
		}
	})

	t.Run("service errors mapped", func(t *testing.T) {
		silenceLogs(t)
		cases := []struct {
			name   string
			err    error
			status int
			body   string
		}{
			{
				name:   "backup lock held",
				err:    core.Problem{Code: 400, Msg: "Уже создаётся копия. Повторите позже"},
				status: http.StatusBadRequest,
				body:   "Уже создаётся копия. Повторите позже\n",
			},
			{
				name:   "pg_dump failed",
				err:    core.Problem{Code: 400, Msg: "Копия не создана. Проверьте pg_dump, доступ к БД и каталогу."},
				status: http.StatusBadRequest,
				body:   "Копия не создана. Проверьте pg_dump, доступ к БД и каталогу.\n",
			},
			{
				name:   "internal error hides details",
				err:    errors.New("secret filesystem failure"),
				status: http.StatusInternalServerError,
				body:   core.ErrMsgInternal + "\n",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				svc := stubBackupsService{
					backupFn: func(_ context.Context, _ core.Actor) (backups.BackupResult, error) {
						return backups.BackupResult{}, tc.err
					},
				}
				rec := serveBackupsHandler(&actor, NewBackupsHandlers(svc).Backup,
					httptest.NewRequest(http.MethodPost, "/api/backup", nil))
				assertPlainError(t, rec, tc.status, tc.body)
				if strings.Contains(rec.Body.String(), "secret") {
					t.Fatalf("internal details leaked: %q", rec.Body.String())
				}
			})
		}
	})

	t.Run("parallel request gets lock error while first runs", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		var releaseOnce sync.Once
		releaseFirst := func() {
			releaseOnce.Do(func() { close(release) })
		}
		defer releaseFirst()
		var calls atomic.Int32
		svc := stubBackupsService{
			backupFn: func(_ context.Context, _ core.Actor) (backups.BackupResult, error) {
				if calls.Add(1) == 1 {
					close(started)
					<-release
					return backups.BackupResult{Name: "SIM-first.dump"}, nil
				}
				return backups.BackupResult{}, core.Problem{Code: 400, Msg: "Уже создаётся копия. Повторите позже"}
			},
		}
		h := NewBackupsHandlers(svc)
		firstDone := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			firstDone <- serveBackupsHandler(&actor, h.Backup, httptest.NewRequest(http.MethodPost, "/api/backup", nil))
		}()
		<-started
		second := serveBackupsHandler(&actor, h.Backup, httptest.NewRequest(http.MethodPost, "/api/backup", nil))
		assertPlainError(t, second, http.StatusBadRequest, "Уже создаётся копия. Повторите позже\n")
		releaseFirst()
		first := <-firstDone
		if first.Code != http.StatusOK || first.Body.String() != "{\"name\":\"SIM-first.dump\"}\n" {
			t.Fatalf("first status=%d body=%q", first.Code, first.Body.String())
		}
		if got := calls.Load(); got != 2 {
			t.Fatalf("service calls = %d, want 2", got)
		}
	})

	t.Run("missing actor returns 401", func(t *testing.T) {
		called := false
		svc := stubBackupsService{
			backupFn: func(_ context.Context, _ core.Actor) (backups.BackupResult, error) {
				called = true
				return backups.BackupResult{}, nil
			},
		}
		rec := serveBackupsHandler(nil, NewBackupsHandlers(svc).Backup,
			httptest.NewRequest(http.MethodPost, "/api/backup", nil))
		if called {
			t.Fatal("service must not be called without actor")
		}
		assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
	})
}

// TestBackupsRights проверяет, что оба системных маршрута требуют права
// администратора (отсутствие подразделения и право "*") и не вызывают сервис
// при отказе; актор только с правом "backup" также получает 403.
func TestBackupsRights(t *testing.T) {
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
			svc := stubBackupsService{
				systemFn: func(_ context.Context, _ core.Actor) (backups.SystemStatus, error) {
					called = true
					return backups.SystemStatus{}, nil
				},
				backupFn: func(_ context.Context, _ core.Actor) (backups.BackupResult, error) {
					called = true
					return backups.BackupResult{}, nil
				},
			}
			h := NewBackupsHandlers(svc)
			systemRec := serveBackupsHandler(&actor, h.System, httptest.NewRequest(http.MethodGet, "/api/system", nil))
			if called {
				t.Fatal("System service called without admin rights")
			}
			assertPlainError(t, systemRec, http.StatusForbidden, "Нет доступа к этой операции\n")

			backupRec := serveBackupsHandler(&actor, h.Backup, httptest.NewRequest(http.MethodPost, "/api/backup", nil))
			if called {
				t.Fatal("Backup service called without admin rights")
			}
			assertPlainError(t, backupRec, http.StatusForbidden, "Нет доступа к этой операции\n")
		})
	}
}

// TestBackupsRoutesWithStubService проверяет сквозную маршрутизацию GET /api/system
// и POST /api/backup через newMux: requireAuth загружает актора, обработчики
// вызывают подменённый BackupsService с клиентским IP, без сеанса возвращается 401.
func TestBackupsRoutesWithStubService(t *testing.T) {
	sessionRow := [][]driver.Value{{"operator", "Администратор", "", "{*}", false}}
	useStubDB(t, &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
		"UPDATE sessions SET seen=now()": sessionRow,
	}})

	var calls []string
	var gotActors []core.Actor
	svc := stubBackupsService{
		systemFn: func(_ context.Context, a core.Actor) (backups.SystemStatus, error) {
			calls = append(calls, "GET /api/system")
			gotActors = append(gotActors, a)
			return backups.SystemStatus{AppVersion: "dev", Version: "16.4", Copies: []backups.Copy{}}, nil
		},
		backupFn: func(_ context.Context, a core.Actor) (backups.BackupResult, error) {
			calls = append(calls, "POST /api/backup")
			gotActors = append(gotActors, a)
			return backups.BackupResult{Name: "SIM-route.dump"}, nil
		},
	}
	h := httpapi.Chain(newMux(testAssets(), apiRoutesWithServices(nil, nil, nil, svc)),
		httpapi.SecurityHeaders,
		httpapi.RecoverPanicsWith(httpapi.WithErrorMapper(core.MapError)),
	)

	makeReq := func(key string) *http.Request {
		var req *http.Request
		switch key {
		case "GET /api/system":
			req = newAuthTestRequest(http.MethodGet, "/api/system", "", "session-raw")
		case "POST /api/backup":
			req = newAuthTestRequest(http.MethodPost, "/api/backup", "", "session-raw")
		}
		req.Header.Set("X-Registry", "sim")
		if _, err := req.Cookie(auth.CookieName); err != nil {
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "session-raw"})
		}
		req.RemoteAddr = "198.51.100.88:4321"
		return req
	}

	for _, key := range []string{"GET /api/system", "POST /api/backup"} {
		t.Run(key, func(t *testing.T) {
			calls, gotActors = nil, nil
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, makeReq(key))
			if rec.Code != http.StatusOK {
				t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
			}
			if len(calls) != 1 || calls[0] != key || len(gotActors) != 1 {
				t.Fatalf("calls=%v actors=%v, want [%s]", calls, gotActors, key)
			}
			if a := gotActors[0]; a.Login != "operator" || a.IP != "198.51.100.88" {
				t.Fatalf("actor = %#v", a)
			}

			unauth := makeReq(key)
			unauth.Header.Del("Cookie")
			rec = httptest.NewRecorder()
			h.ServeHTTP(rec, unauth)
			assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
			if len(calls) != 1 {
				t.Fatal("service must not be called without a session")
			}
		})
	}
}
