package httpapi

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// assertSecurityHeaders проверяет наличие и точные значения всех заголовков
// безопасности, совместимых с текущим сервером.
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

// TestSecurityHeaders проверяет установку заголовков безопасности на успешных
// и ошибочных ответах.
func TestSecurityHeaders(t *testing.T) {
	h := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fail" {
			WriteError(w, NewError(http.StatusForbidden, "Нет доступа"))
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	assertSecurityHeaders(t, rec.Header())

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/fail", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("error status = %d", rec.Code)
	}
	assertSecurityHeaders(t, rec.Header())
}

// TestLimitBody проверяет раннее отклонение по Content-Length, ограничение
// потокового чтения без Content-Length, пропуск допустимого тела, отключение
// лимита и восстановление исходного Body запроса.
func TestLimitBody(t *testing.T) {
	t.Run("known Content-Length rejected early", func(t *testing.T) {
		called := false
		h := LimitBody(10)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
		}))
		req := httptest.NewRequest(http.MethodPost, "/api/upload", strings.NewReader(strings.Repeat("x", 11)))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if called {
			t.Fatal("downstream handler must not run when Content-Length exceeds limit")
		}
		if rec.Code != http.StatusRequestEntityTooLarge || rec.Body.String() != ErrMsgBodyTooLarge+"\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
	})

	t.Run("chunked body limited during read", func(t *testing.T) {
		h := Chain(Adapter(func(w http.ResponseWriter, r *http.Request) error {
			_, err := io.ReadAll(r.Body)
			if err != nil {
				return err
			}
			return WriteText(w, http.StatusOK, "read all")
		}), LimitBody(10))
		req := httptest.NewRequest(http.MethodPost, "/api/upload", strings.NewReader(strings.Repeat("x", 11)))
		req.ContentLength = -1
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge || rec.Body.String() != ErrMsgBodyTooLarge+"\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
	})

	t.Run("within limit passes and restores body", func(t *testing.T) {
		const payload = `{"a":1}`
		req := httptest.NewRequest(http.MethodPost, "/api/upload", strings.NewReader(payload))
		orig := req.Body
		h := LimitBody(64)(Adapter(func(w http.ResponseWriter, r *http.Request) error {
			var v map[string]int
			if err := DecodeJSON(w, r, &v, 0); err != nil {
				return err
			}
			if v["a"] != 1 {
				t.Fatalf("decoded = %v", v)
			}
			return WriteNoContent(w)
		}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d", rec.Code)
		}
		if req.Body != orig {
			t.Fatal("LimitBody must restore original request Body")
		}
	})

	t.Run("non-positive limit disables wrapping", func(t *testing.T) {
		h := LimitBody(0)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, err := io.ReadAll(r.Body)
			if err != nil || len(b) != 100 {
				t.Fatalf("read len=%d err=%v", len(b), err)
			}
			_, _ = w.Write([]byte("ok"))
		}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(strings.Repeat("x", 100))))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d", rec.Code)
		}
	})

	t.Run("security headers preserved on 413", func(t *testing.T) {
		h := Chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}), SecurityHeaders, LimitBody(4))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader("12345")))
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d", rec.Code)
		}
		assertSecurityHeaders(t, rec.Header())
	})
}

// TestRecoverPanicsMiddleware проверяет middleware восстановления после паник
// для обычных http.Handler, включая настройку журнала и панику после записи.
func TestRecoverPanicsMiddleware(t *testing.T) {
	t.Run("default RecoverPanics", func(t *testing.T) {
		orig := log.Writer()
		log.SetOutput(io.Discard)
		t.Cleanup(func() { log.SetOutput(orig) })
		h := RecoverPanics(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			panic("middleware boom")
		}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/panic", nil))
		if rec.Code != http.StatusInternalServerError || rec.Body.String() != DefaultInternalMessage+"\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
	})

	t.Run("custom logger and late panic", func(t *testing.T) {
		logBuf := &bytes.Buffer{}
		h := RecoverPanicsWith(WithLogger(log.New(logBuf, "", 0)))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("started"))
			panic("late middleware panic")
		}))
		rec := newSpyWriter()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/panic", nil))
		if rec.Code != http.StatusOK || rec.Body.String() != "started" || rec.writeHeaderCalls != 1 {
			t.Fatalf("status=%d calls=%d body=%q", rec.Code, rec.writeHeaderCalls, rec.Body.String())
		}
		if !strings.Contains(logBuf.String(), "late middleware panic") {
			t.Fatalf("panic not logged: %s", logBuf.String())
		}
	})
}

// TestChain проверяет порядок выполнения middleware (внешний → внутренний →
// обработчик → внутренний → внешний) и пропуск nil-middleware.
func TestChain(t *testing.T) {
	var order []string
	mw := func(name string) Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name+" before")
				next.ServeHTTP(w, r)
				order = append(order, name+" after")
			})
		}
	}
	h := Chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		order = append(order, "handler")
	}), mw("first"), nil, mw("second"))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	want := []string{"first before", "second before", "handler", "second after", "first after"}
	if strings.Join(order, ",") != strings.Join(want, ",") {
		t.Fatalf("order = %v, want %v", order, want)
	}
}
