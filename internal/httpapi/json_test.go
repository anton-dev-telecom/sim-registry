package httpapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// decodeStatusMessage проверяет, что err не nil, и возвращает его HTTP-статус
// и сообщение для клиента через MapError.
func decodeStatusMessage(t *testing.T, err error) (int, string) {
	t.Helper()
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	status, msg := MapError(err)
	return status, msg
}

// TestDecodeJSONSuccess проверяет успешное декодирование JSON в структуру и
// карту, допуск завершающих пробелов, точное попадание в лимит и отсутствие
// лимита при maxBytes <= 0.
func TestDecodeJSONSuccess(t *testing.T) {
	var in struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(`{"name":"SIM","count":3}`))
	if err := DecodeJSON(rec, req, &in, 1024); err != nil {
		t.Fatalf("DecodeJSON: %v", err)
	}
	if in.Name != "SIM" || in.Count != 3 {
		t.Fatalf("decoded = %+v", in)
	}

	in = struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}{}
	exact := `{"name":"SIM","count":3}`
	req = httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(exact+"\n  "))
	if err := DecodeJSON(rec, req, &in, 1024); err != nil {
		t.Fatalf("DecodeJSON trailing whitespace: %v", err)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(exact))
	if err := DecodeJSON(rec, req, &in, int64(len(exact))); err != nil {
		t.Fatalf("DecodeJSON exact limit: %v", err)
	}

	var m map[string]int
	req = httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(`{"a":1}`))
	if err := DecodeJSON(rec, req, &m, 0); err != nil || m["a"] != 1 {
		t.Fatalf("DecodeJSON unlimited map: m=%v err=%v", m, err)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(`{"a":1}`))
	if err := DecodeJSON(rec, req, &m, -1); err != nil || m["a"] != 1 {
		t.Fatalf("DecodeJSON negative limit: m=%v err=%v", m, err)
	}
}

// TestDecodeJSONInvalid проверяет ошибки синтаксиса, несовпадения типов, а
// также ошибки программиста (неуказатель и nil вместо цели декодирования).
func TestDecodeJSONInvalid(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"truncated", `{`, ErrMsgInvalidJSON},
		{"wrong type", `{"count":"abc"}`, ErrMsgInvalidJSON},
		{"not json", `not json`, ErrMsgInvalidJSON},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var in struct {
				Count int `json:"count"`
			}
			req := httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(tc.body))
			status, msg := decodeStatusMessage(t, DecodeJSON(httptest.NewRecorder(), req, &in, 1024))
			if status != http.StatusBadRequest || msg != tc.want {
				t.Fatalf("got (%d, %q), want (400, %q)", status, msg, tc.want)
			}
		})
	}

	var in struct{}
	req := httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(`{}`))
	if status, msg := decodeStatusMessage(t, DecodeJSON(httptest.NewRecorder(), req, in, 1024)); status != http.StatusInternalServerError || msg != DefaultInternalMessage {
		t.Fatalf("non-pointer target: got (%d, %q)", status, msg)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(`{}`))
	if status, msg := decodeStatusMessage(t, DecodeJSON(httptest.NewRecorder(), req, nil, 1024)); status != http.StatusInternalServerError || msg != DefaultInternalMessage {
		t.Fatalf("nil target: got (%d, %q)", status, msg)
	}
}

// TestDecodeJSONEmptyBody проверяет пустое тело, тело из одних пробелов и nil
// Body запроса.
func TestDecodeJSONEmptyBody(t *testing.T) {
	for _, body := range []string{"", "   \n\t"} {
		var in map[string]any
		req := httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(body))
		status, msg := decodeStatusMessage(t, DecodeJSON(httptest.NewRecorder(), req, &in, 1024))
		if status != http.StatusBadRequest || msg != ErrMsgEmptyBody {
			t.Fatalf("body %q: got (%d, %q), want (400, %q)", body, status, msg, ErrMsgEmptyBody)
		}
	}

	var in map[string]any
	status, msg := decodeStatusMessage(t, DecodeJSON(httptest.NewRecorder(), &http.Request{}, &in, 1024))
	if status != http.StatusBadRequest || msg != ErrMsgEmptyBody {
		t.Fatalf("nil body: got (%d, %q)", status, msg)
	}
}

// TestDecodeJSONTrailingData проверяет отклонение второго JSON-значения и
// произвольных лишних данных после основного JSON.
func TestDecodeJSONTrailingData(t *testing.T) {
	for _, body := range []string{`{"a":1} {"b":2}`, `{"a":1} garbage`, `[1,2][3,4]`, `{} null`} {
		var in any
		req := httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(body))
		status, msg := decodeStatusMessage(t, DecodeJSON(httptest.NewRecorder(), req, &in, 1024))
		if status != http.StatusBadRequest || msg != ErrMsgTrailingData {
			t.Fatalf("body %q: got (%d, %q), want (400, %q)", body, status, msg, ErrMsgTrailingData)
		}
	}
}

// TestDecodeJSONBodyLimit проверяет превышение лимита как на первом чтении,
// так и при проверке лишних данных после корректного JSON-префикса.
func TestDecodeJSONBodyLimit(t *testing.T) {
	var in map[string]any
	req := httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(`{"a":1}`))
	status, msg := decodeStatusMessage(t, DecodeJSON(httptest.NewRecorder(), req, &in, 5))
	if status != http.StatusRequestEntityTooLarge || msg != ErrMsgBodyTooLarge {
		t.Fatalf("oversized value: got (%d, %q), want (413, %q)", status, msg, ErrMsgBodyTooLarge)
	}

	// Сам JSON помещается в лимит, но хвост из пробелов превышает его при
	// чтении декодером на этапе проверки лишних данных.
	req = httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(`{"a":1}`+strings.Repeat(" ", 100)))
	status, msg = decodeStatusMessage(t, DecodeJSON(httptest.NewRecorder(), req, &in, 10))
	if status != http.StatusRequestEntityTooLarge || msg != ErrMsgBodyTooLarge {
		t.Fatalf("oversized trailing whitespace: got (%d, %q), want (413, %q)", status, msg, ErrMsgBodyTooLarge)
	}

	large := `{"a":"` + strings.Repeat("x", 500) + `"}`
	req = httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader(large))
	if err := DecodeJSON(httptest.NewRecorder(), req, &in, 1024); err != nil {
		t.Fatalf("within limit: %v", err)
	}
}

// TestWriteJSON проверяет статус, Content-Type, формат тела и отсутствие
// частичной записи при ошибке сериализации JSON.
func TestWriteJSON(t *testing.T) {
	rec := httptest.NewRecorder()
	if err := WriteJSON(rec, 0, map[string]bool{"ok": true}); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != ContentTypeJSON {
		t.Fatalf("Content-Type = %q, want %q", ct, ContentTypeJSON)
	}
	if got := rec.Body.String(); got != "{\"ok\":true}\n" {
		t.Fatalf("body = %q", got)
	}

	rec = httptest.NewRecorder()
	if err := WriteJSON(rec, http.StatusCreated, struct{}{}); err != nil {
		t.Fatalf("WriteJSON 201: %v", err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", rec.Code)
	}

	rec = httptest.NewRecorder()
	err := WriteJSON(rec, http.StatusOK, make(chan int))
	if err == nil {
		t.Fatal("expected marshal error")
	}
	if rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "" {
		t.Fatalf("partial write on marshal error: body=%q headers=%v", rec.Body.String(), rec.Header())
	}
	var httpErr *Error
	if !errors.As(err, &httpErr) || httpErr.Status != http.StatusInternalServerError {
		t.Fatalf("marshal error = %#v, want 500 *Error", err)
	}
}
