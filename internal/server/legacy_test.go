package server

import (
	"context"
	"database/sql/driver"
	"net/http"
	"net/http/httptest"
	"testing"

	"registry3/internal/core"
	"registry3/internal/httpapi"
)

// TestAdaptLegacyPublic проверяет, что публичный legacy-обработчик получает
// заполненный *core.Req с ResponseWriter, запросом и IP из контекста без вызова БД.
func TestAdaptLegacyPublic(t *testing.T) {
	var gotIP, gotMethod, gotPath string
	h := adaptLegacy(func(q *core.Req) {
		gotIP = q.IP
		gotMethod = q.R.Method
		gotPath = q.R.URL.Path
		if q.W == nil {
			t.Error("q.W is nil")
		}
		q.Send(core.M{"ok": true})
	}, false)

	req := httptest.NewRequest(http.MethodPost, "/api/login", nil)
	req = req.WithContext(context.WithValue(req.Context(), clientIPKey{}, "198.51.100.20"))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"ok\":true}\n" {
		t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
	}
	if gotIP != "198.51.100.20" || gotMethod != http.MethodPost || gotPath != "/api/login" {
		t.Fatalf("req fields: ip=%q method=%q path=%q", gotIP, gotMethod, gotPath)
	}
}

// TestAdaptLegacyAuth проверяет, что защищённый legacy-обработчик вызывается
// только после успешной аутентификации и получает Actor и IP из auth.Auth.
func TestAdaptLegacyAuth(t *testing.T) {
	t.Run("unauthenticated stops before handler", func(t *testing.T) {
		useStubDB(t, &stubDBConfig{})
		called := false
		h := adaptLegacy(func(_ *core.Req) { called = true }, true)
		p := core.FromPanic(mustRecover(t, func() {
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/summary", nil))
		}))
		if called {
			t.Fatal("handler must not run without session")
		}
		if p.Code != http.StatusUnauthorized {
			t.Fatalf("panic problem = %#v", p)
		}
	})

	t.Run("authenticated populates actor and ip", func(t *testing.T) {
		useStubDB(t, &stubDBConfig{
			queryRows: [][]driver.Value{{"operator", "Оператор", "Отдел", "{create}", true}},
		})
		var gotActor core.Actor
		h := adaptLegacy(func(q *core.Req) {
			gotActor = q.Actor
			q.Send(core.M{})
		}, true)
		req := httptest.NewRequest(http.MethodGet, "/api/summary", nil)
		req = req.WithContext(context.WithValue(req.Context(), clientIPKey{}, "192.0.2.55"))
		req.AddCookie(&http.Cookie{Name: "sim3", Value: "token"})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
		if gotActor.Login != "operator" || gotActor.Role != "Оператор" || gotActor.Dept != "Отдел" || !gotActor.OTP || gotActor.IP != "192.0.2.55" {
			t.Fatalf("actor = %#v", gotActor)
		}
	})
}

// TestAdaptLegacyTransactionRollback проверяет откат незавершённой транзакции
// q.Tx при панике и при обычном возврате обработчика, а также отсутствие отката
// после сброса q.Tx (фиксации).
func TestAdaptLegacyTransactionRollback(t *testing.T) {
	t.Run("rollback on panic", func(t *testing.T) {
		silenceLogs(t)
		cfg := &stubDBConfig{}
		useStubDB(t, cfg)
		routes := []apiRoute{{
			method: http.MethodPost,
			path:   "/api/tx",
			handler: func(q *core.Req) {
				q.Begin()
				panic(core.Problem{Code: 400, Msg: "сбой"})
			},
		}}
		h := apiMiddleware(adaptLegacy(routes[0].handler, false))
		req := httptest.NewRequest(http.MethodPost, "/api/tx", nil)
		req.Header.Set("X-Registry", "3")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest || cfg.rollbacks.Load() != 1 {
			t.Fatalf("status=%d rollbacks=%d, want 400 and 1 rollback", rec.Code, cfg.rollbacks.Load())
		}
	})

	t.Run("rollback on normal return without commit", func(t *testing.T) {
		cfg := &stubDBConfig{}
		useStubDB(t, cfg)
		h := adaptLegacy(func(q *core.Req) {
			q.Begin()
			q.Send(core.M{})
		}, false)
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/tx", nil))
		if cfg.rollbacks.Load() != 1 {
			t.Fatalf("rollbacks = %d, want 1", cfg.rollbacks.Load())
		}
	})

	t.Run("no rollback after commit", func(t *testing.T) {
		cfg := &stubDBConfig{}
		useStubDB(t, cfg)
		h := adaptLegacy(func(q *core.Req) {
			q.Begin()
			q.Commit()
			q.Send(core.M{})
		}, false)
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/tx", nil))
		if cfg.rollbacks.Load() != 0 || cfg.commits.Load() != 1 {
			t.Fatalf("rollbacks=%d commits=%d, want 0 and 1", cfg.rollbacks.Load(), cfg.commits.Load())
		}
	})
}

// TestAdaptLegacyThroughHTTPAPIAdapter проверяет совместимость legacy-адаптера
// с httpapi.RecoverPanicsWith при панике core.Check с ошибкой БД.
func TestAdaptLegacyThroughHTTPAPIAdapter(t *testing.T) {
	silenceLogs(t)
	cfg := &stubDBConfig{}
	useStubDB(t, cfg)
	h := httpapi.RecoverPanicsWith(httpapi.WithErrorMapper(core.MapError))(adaptLegacy(func(q *core.Req) {
		q.Begin()
		core.Check(&fakeSQLError{state: "23505"})
	}, false))
	req := httptest.NewRequest(http.MethodPost, "/api/tx", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || rec.Body.String() != core.ErrMsgConflict+"\n" {
		t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
	}
	if cfg.rollbacks.Load() != 1 {
		t.Fatalf("rollbacks = %d, want 1", cfg.rollbacks.Load())
	}
}

// fakeSQLError — тестовая ошибка с кодом SQLSTATE PostgreSQL.
type fakeSQLError struct {
	state string
}

// Error возвращает текст тестовой ошибки БД.
func (e *fakeSQLError) Error() string { return "sqlstate " + e.state }

// SQLState возвращает пятисимвольный код SQLSTATE.
func (e *fakeSQLError) SQLState() string { return e.state }

// mustRecover вызывает fn и возвращает значение recover() из её паники.
func mustRecover(t *testing.T, fn func()) any {
	t.Helper()
	var got any
	func() {
		defer func() { got = recover() }()
		fn()
	}()
	if got == nil {
		t.Fatal("expected panic")
	}
	return got
}
