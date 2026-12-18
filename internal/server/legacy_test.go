package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"registry3/internal/core"
	"registry3/internal/httpapi"
)

// TestAdaptLegacyPublic проверяет, что публичный legacy-обработчик получает
// заполненный *core.Req с ResponseWriter, запросом и IP из контекста без актора.
func TestAdaptLegacyPublic(t *testing.T) {
	var gotIP, gotMethod, gotPath string
	var gotActor core.Actor
	h := adaptLegacy(func(q *core.Req) {
		gotIP = q.IP
		gotActor = q.Actor
		gotMethod = q.R.Method
		gotPath = q.R.URL.Path
		if q.W == nil {
			t.Error("q.W is nil")
		}
		q.Send(core.M{"ok": true})
	})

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
	if !reflect.DeepEqual(gotActor, core.Actor{IP: "198.51.100.20"}) {
		t.Fatalf("public actor = %#v, want only IP", gotActor)
	}
}

// TestAdaptLegacyActorFromContext проверяет перенос актора из контекста запроса
// во временный core.Req (все поля и клиентский IP), а также доступность актора
// в q.R.Context() без вызова auth.Auth в адаптере.
func TestAdaptLegacyActorFromContext(t *testing.T) {
	want := core.Actor{
		Login:  "operator",
		Role:   "Оператор",
		Dept:   "Отдел",
		Rights: []string{"create", "edit"},
		OTP:    true,
		Min:    14,
	}
	var gotActor core.Actor
	var ctxActor core.Actor
	var ctxOK bool
	h := adaptLegacy(func(q *core.Req) {
		gotActor = q.Actor
		ctxActor, ctxOK = actorFromContext(q.R.Context())
		q.Send(core.M{})
	})

	req := httptest.NewRequest(http.MethodGet, "/api/summary", nil)
	ctx := contextWithActor(req.Context(), want)
	ctx = context.WithValue(ctx, clientIPKey{}, "192.0.2.55")
	req = req.WithContext(ctx)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	wantWithIP := want
	wantWithIP.IP = "192.0.2.55"
	if !reflect.DeepEqual(gotActor, wantWithIP) {
		t.Fatalf("req actor = %#v, want %#v", gotActor, wantWithIP)
	}
	if !ctxOK || !reflect.DeepEqual(ctxActor, want) {
		t.Fatalf("request context actor = %#v (ok=%t), want %#v", ctxActor, ctxOK, want)
	}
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
		h := apiMiddleware(adaptLegacy(routes[0].handler))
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
		})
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
		})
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
	}))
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
