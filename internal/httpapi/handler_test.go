package httpapi

import (
	"bytes"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// spyResponseWriter подсчитывает вызовы WriteHeader и оборачивает
// httptest.ResponseRecorder для проверки отсутствия повторной записи
// заголовков.
type spyResponseWriter struct {
	*httptest.ResponseRecorder
	writeHeaderCalls int
}

// newSpyWriter создаёт spyResponseWriter с чистым ResponseRecorder.
func newSpyWriter() *spyResponseWriter {
	return &spyResponseWriter{ResponseRecorder: httptest.NewRecorder()}
}

// WriteHeader увеличивает счётчик вызовов и делегирует запись статуса.
func (w *spyResponseWriter) WriteHeader(code int) {
	w.writeHeaderCalls++
	w.ResponseRecorder.WriteHeader(code)
}

// Unwrap возвращает нижележащий ResponseRecorder.
func (w *spyResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseRecorder
}

// TestAdapterSuccess проверяет успешный ответ обработчика без ошибок и без
// повторной записи заголовков.
func TestAdapterSuccess(t *testing.T) {
	rec := newSpyWriter()
	logBuf := &bytes.Buffer{}
	h := Adapter(func(w http.ResponseWriter, r *http.Request) error {
		return WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}, WithLogger(log.New(logBuf, "", 0)))
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/ok", nil))
	if rec.Code != http.StatusOK || rec.writeHeaderCalls != 1 {
		t.Fatalf("status=%d writeHeaderCalls=%d", rec.Code, rec.writeHeaderCalls)
	}
	if rec.Body.String() != "{\"status\":\"ok\"}\n" {
		t.Fatalf("body = %q", rec.Body.String())
	}
	if logBuf.Len() != 0 {
		t.Fatalf("unexpected log: %s", logBuf.String())
	}
}

// TestAdapterReturnedError проверяет преобразование возвращённых ошибок 4xx и
// 5xx, сокрытие причин 5xx от клиента и журналирование только внутренних сбоев.
func TestAdapterReturnedError(t *testing.T) {
	logBuf := &bytes.Buffer{}
	logger := log.New(logBuf, "", 0)

	rec := newSpyWriter()
	h := Adapter(func(w http.ResponseWriter, r *http.Request) error {
		return NewError(http.StatusUnprocessableEntity, "Неверные данные")
	}, WithLogger(logger))
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/cards", nil))
	if rec.Code != 422 || rec.Body.String() != "Неверные данные\n" || rec.writeHeaderCalls != 1 {
		t.Fatalf("4xx: status=%d calls=%d body=%q", rec.Code, rec.writeHeaderCalls, rec.Body.String())
	}
	if logBuf.Len() != 0 {
		t.Fatalf("4xx must not be logged as internal error: %s", logBuf.String())
	}

	for _, tc := range []struct {
		name string
		err  error
	}{
		{"plain internal", errors.New("secret db password")},
		{"wrapped internal", WrapError(500, DefaultInternalMessage, errors.New("secret db password"))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logBuf.Reset()
			rec := newSpyWriter()
			h := Adapter(func(w http.ResponseWriter, r *http.Request) error {
				return tc.err
			}, WithLogger(logger))
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/cards", nil))
			if rec.Code != http.StatusInternalServerError || rec.Body.String() != DefaultInternalMessage+"\n" {
				t.Fatalf("500: status=%d body=%q", rec.Code, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), "secret") {
				t.Fatalf("internal details leaked: %q", rec.Body.String())
			}
			if !strings.Contains(logBuf.String(), "secret db password") || !strings.Contains(logBuf.String(), "/api/cards") {
				t.Fatalf("internal error not logged with cause and path: %s", logBuf.String())
			}
		})
	}
}

// TestAdapterPanic проверяет восстановление после паник с error, строкой,
// runtime-паникой, HTTP-ошибкой и специальной паникой http.ErrAbortHandler.
func TestAdapterPanic(t *testing.T) {
	cases := []struct {
		name       string
		panicValue any
		wantStatus int
		wantBody   string
		wantLog    bool
	}{
		{"error panic", errors.New("panic secret"), 500, DefaultInternalMessage + "\n", true},
		{"string panic", "string panic secret", 500, DefaultInternalMessage + "\n", true},
		{"http error panic", NewError(http.StatusForbidden, "Нет доступа"), 403, "Нет доступа\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logBuf := &bytes.Buffer{}
			rec := newSpyWriter()
			h := Adapter(func(w http.ResponseWriter, r *http.Request) error {
				panic(tc.panicValue)
			}, WithLogger(log.New(logBuf, "", 0)))
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/panic", nil))
			if rec.Code != tc.wantStatus || rec.Body.String() != tc.wantBody || rec.writeHeaderCalls != 1 {
				t.Fatalf("status=%d calls=%d body=%q", rec.Code, rec.writeHeaderCalls, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), "secret") {
				t.Fatalf("panic details leaked: %q", rec.Body.String())
			}
			if tc.wantLog {
				if !strings.Contains(logBuf.String(), "panic:") || !strings.Contains(logBuf.String(), "goroutine") {
					t.Fatalf("expected panic and stack trace in log, got: %s", logBuf.String())
				}
			} else if logBuf.Len() != 0 {
				t.Fatalf("HTTP error panic must not log stack: %s", logBuf.String())
			}
		})
	}

	t.Run("runtime nil pointer", func(t *testing.T) {
		logBuf := &bytes.Buffer{}
		rec := newSpyWriter()
		h := Adapter(func(w http.ResponseWriter, r *http.Request) error {
			var p *int
			_ = *p
			return nil
		}, WithLogger(log.New(logBuf, "", 0)))
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/nil", nil))
		if rec.Code != http.StatusInternalServerError || rec.Body.String() != DefaultInternalMessage+"\n" {
			t.Fatalf("runtime panic: status=%d body=%q", rec.Code, rec.Body.String())
		}
		if logBuf.Len() == 0 {
			t.Fatal("runtime panic must be logged")
		}
	})

	t.Run("ErrAbortHandler", func(t *testing.T) {
		h := Adapter(func(w http.ResponseWriter, r *http.Request) error {
			panic(http.ErrAbortHandler)
		}, WithLogger(log.New(io.Discard, "", 0)))
		defer func() {
			if x := recover(); x != http.ErrAbortHandler {
				t.Fatalf("recovered %v, want http.ErrAbortHandler", x)
			}
		}()
		h.ServeHTTP(newSpyWriter(), httptest.NewRequest(http.MethodGet, "/api/abort", nil))
	})
}

// TestAdapterAfterResponseStarted проверяет, что ошибка или паника после
// начала ответа не приводят к повторной записи заголовков и дописыванию текста
// ошибки в уже отправленное тело.
func TestAdapterAfterResponseStarted(t *testing.T) {
	logBuf := &bytes.Buffer{}
	logger := log.New(logBuf, "", 0)

	t.Run("returned error after write", func(t *testing.T) {
		logBuf.Reset()
		rec := newSpyWriter()
		h := Adapter(func(w http.ResponseWriter, r *http.Request) error {
			if err := WriteText(w, http.StatusOK, "partial"); err != nil {
				return err
			}
			return errors.New("late failure")
		}, WithLogger(logger))
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/late", nil))
		if rec.Code != http.StatusOK || rec.Body.String() != "partial" || rec.writeHeaderCalls != 1 {
			t.Fatalf("status=%d calls=%d body=%q", rec.Code, rec.writeHeaderCalls, rec.Body.String())
		}
		if !strings.Contains(logBuf.String(), "late failure") {
			t.Fatalf("late error must be logged: %s", logBuf.String())
		}
	})

	t.Run("panic after implicit write", func(t *testing.T) {
		logBuf.Reset()
		rec := newSpyWriter()
		h := Adapter(func(w http.ResponseWriter, r *http.Request) error {
			_, _ = w.Write([]byte("streamed"))
			panic("late panic")
		}, WithLogger(logger))
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/stream", nil))
		if rec.Code != http.StatusOK || rec.Body.String() != "streamed" || rec.writeHeaderCalls != 1 {
			t.Fatalf("status=%d calls=%d body=%q", rec.Code, rec.writeHeaderCalls, rec.Body.String())
		}
		if !strings.Contains(logBuf.String(), "late panic") {
			t.Fatalf("late panic must be logged: %s", logBuf.String())
		}
	})

	t.Run("duplicate WriteHeader ignored", func(t *testing.T) {
		rec := newSpyWriter()
		h := Adapter(func(w http.ResponseWriter, r *http.Request) error {
			w.WriteHeader(http.StatusCreated)
			w.WriteHeader(http.StatusInternalServerError)
			return nil
		})
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/dup", nil))
		if rec.Code != http.StatusCreated || rec.writeHeaderCalls != 1 {
			t.Fatalf("status=%d calls=%d", rec.Code, rec.writeHeaderCalls)
		}
	})
}

// TestAdapterCustomMapperAndHandlerFunc проверяет пользовательский маппер в
// Adapter, пропуск nil-опций и прямое использование HandlerFunc как http.Handler.
func TestAdapterCustomMapperAndHandlerFunc(t *testing.T) {
	sentinel := errors.New("version conflict")
	mapper := func(err error) (int, string, bool) {
		if errors.Is(err, sentinel) {
			return http.StatusConflict, "Карточка изменилась", true
		}
		return 0, "", false
	}
	h := Adapter(func(w http.ResponseWriter, r *http.Request) error {
		return WrapError(500, DefaultInternalMessage, sentinel)
	}, nil, WithLogger(nil), WithErrorMapper(nil), WithErrorMapper(mapper))

	rec := newSpyWriter()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/cards", nil))
	if rec.Code != http.StatusConflict || rec.Body.String() != "Карточка изменилась\n" {
		t.Fatalf("custom mapper: status=%d body=%q", rec.Code, rec.Body.String())
	}

	var plain http.Handler = HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return NewError(http.StatusBadRequest, "bad")
	})
	rec = newSpyWriter()
	plain.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/plain", nil))
	if rec.Code != http.StatusBadRequest || rec.Body.String() != "bad\n" {
		t.Fatalf("HandlerFunc.ServeHTTP: status=%d body=%q", rec.Code, rec.Body.String())
	}
}

// TestWriteJSONErrorThroughAdapter проверяет, что ошибка сериализации в
// WriteJSON до записи заголовков превращается адаптером в корректный 500
// text/plain ответ.
func TestWriteJSONErrorThroughAdapter(t *testing.T) {
	rec := newSpyWriter()
	h := Adapter(func(w http.ResponseWriter, r *http.Request) error {
		return WriteJSON(w, http.StatusOK, make(chan int))
	}, WithLogger(log.New(io.Discard, "", 0)))
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/bad-json", nil))
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != DefaultInternalMessage+"\n" {
		t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != ContentTypeText {
		t.Fatalf("Content-Type = %q, want %q", ct, ContentTypeText)
	}
}

// TestResponseWriterOptionalInterfaces проверяет ReadFrom, Flush, Unwrap и
// безопасность вспомогательных функций запроса при nil-значениях.
func TestResponseWriterOptionalInterfaces(t *testing.T) {
	rec := newSpyWriter()
	rw := newResponseWriter(rec)
	n, err := rw.ReadFrom(strings.NewReader("hello"))
	if err != nil || n != 5 || rw.status != http.StatusOK || rw.bytes != 5 {
		t.Fatalf("ReadFrom: n=%d err=%v status=%d bytes=%d", n, err, rw.status, rw.bytes)
	}
	if rec.Body.String() != "hello" {
		t.Fatalf("ReadFrom body = %q", rec.Body.String())
	}
	if unwrapWriter(rw) != rec.ResponseRecorder {
		t.Fatal("unwrapWriter did not reach underlying recorder")
	}

	rec2 := newSpyWriter()
	rw2 := newResponseWriter(rec2)
	rw2.Flush()
	if rw2.status != http.StatusOK || !rec2.Flushed {
		t.Fatalf("Flush: status=%d flushed=%v", rw2.status, rec2.Flushed)
	}

	if requestMethod(nil) != "" || requestPath(nil) != "" || requestPath(&http.Request{}) != "" {
		t.Fatal("request helpers must handle nil safely")
	}
}
