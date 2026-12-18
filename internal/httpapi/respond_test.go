package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// testStatusError — тестовая прикладная ошибка, реализующая StatusError.
type testStatusError struct {
	status int
	msg    string
}

// Error возвращает сообщение тестовой ошибки.
func (e testStatusError) Error() string { return e.msg }

// HTTPStatus возвращает HTTP-статус тестовой ошибки.
func (e testStatusError) HTTPStatus() int { return e.status }

// TestWriteText проверяет запись текста со статусом по умолчанию и явным
// статусом без добавления лишнего перевода строки.
func TestWriteText(t *testing.T) {
	rec := httptest.NewRecorder()
	if err := WriteText(rec, 0, "ok"); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Fatalf("got status=%d body=%q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != ContentTypeText {
		t.Fatalf("Content-Type = %q, want %q", ct, ContentTypeText)
	}

	rec = httptest.NewRecorder()
	if err := WriteText(rec, http.StatusNotFound, "не найдено"); err != nil {
		t.Fatalf("WriteText 404: %v", err)
	}
	if rec.Code != http.StatusNotFound || rec.Body.String() != "не найдено" {
		t.Fatalf("got status=%d body=%q", rec.Code, rec.Body.String())
	}
}

// TestWriteNoContent проверяет пустой ответ 204 без тела, Content-Type и
// Content-Length.
func TestWriteNoContent(t *testing.T) {
	rec := httptest.NewRecorder()
	rec.Header().Set("Content-Type", ContentTypeJSON)
	rec.Header().Set("Content-Length", "10")
	if err := WriteNoContent(rec); err != nil {
		t.Fatalf("WriteNoContent: %v", err)
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("body = %q, want empty", rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "" {
		t.Fatalf("Content-Type = %q, want empty", ct)
	}
	if cl := rec.Header().Get("Content-Length"); cl != "" {
		t.Fatalf("Content-Length = %q, want empty", cl)
	}
}

// TestWriteError проверяет формат ошибок text/plain, извлечение статуса из
// *Error, StatusError и *http.MaxBytesError, сокрытие внутренних деталей и
// пользовательский маппер.
func TestWriteError(t *testing.T) {
	secret := errors.New("secret db password")
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantBody   string
	}{
		{"http error", NewError(http.StatusBadRequest, "Плохой запрос"), 400, "Плохой запрос\n"},
		{"wrapped http error", fmt.Errorf("outer: %w", NewError(http.StatusConflict, "Конфликт")), 409, "Конфликт\n"},
		{"wrapped cause hidden", WrapError(http.StatusForbidden, "Нет доступа", secret), 403, "Нет доступа\n"},
		{"internal with cause", WrapError(500, DefaultInternalMessage, secret), 500, DefaultInternalMessage + "\n"},
		{"empty 5xx message", WrapError(http.StatusBadGateway, "", secret), 502, DefaultInternalMessage + "\n"},
		{"unknown error", secret, 500, DefaultInternalMessage + "\n"},
		{"max bytes", &http.MaxBytesError{}, 413, ErrMsgBodyTooLarge + "\n"},
		{"status error", testStatusError{status: 401, msg: "Сеанс завершён"}, 401, "Сеанс завершён\n"},
		{"wrapped status error", fmt.Errorf("wrap: %w", testStatusError{status: 429, msg: "Слишком много попыток"}), 429, "Слишком много попыток\n"},
		{"zero status", NewError(0, "bad"), 500, DefaultInternalMessage + "\n"},
		{"huge status", NewError(9999, "bad"), 500, DefaultInternalMessage + "\n"},
		{"empty client message", NewError(http.StatusBadRequest, ""), 400, http.StatusText(http.StatusBadRequest) + "\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			rec.Header().Set("Content-Type", ContentTypeJSON)
			rec.Header().Set("Content-Length", "999")
			WriteError(rec, tc.err)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if ct := rec.Header().Get("Content-Type"); ct != ContentTypeText {
				t.Fatalf("Content-Type = %q, want %q", ct, ContentTypeText)
			}
			if nosniff := rec.Header().Get("X-Content-Type-Options"); nosniff != "nosniff" {
				t.Fatalf("X-Content-Type-Options = %q", nosniff)
			}
			if cl := rec.Header().Get("Content-Length"); cl == "999" {
				t.Fatal("stale Content-Length was not removed")
			}
			if got := rec.Body.String(); got != tc.wantBody {
				t.Fatalf("body = %q, want %q", got, tc.wantBody)
			}
			if strings.Contains(rec.Body.String(), "secret") {
				t.Fatalf("internal details leaked: %q", rec.Body.String())
			}
		})
	}
}

// TestWriteErrorNilAndCustomMapper проверяет отсутствие записи при err == nil
// и работу пользовательского ErrorMapper.
func TestWriteErrorNilAndCustomMapper(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, nil)
	if rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "" {
		t.Fatalf("nil error wrote response: body=%q headers=%v", rec.Body.String(), rec.Header())
	}

	sentinel := errors.New("domain conflict")
	mapper := func(err error) (int, string, bool) {
		if errors.Is(err, sentinel) {
			return http.StatusConflict, "Конфликт версий", true
		}
		return 0, "", false
	}
	WriteError(rec, fmt.Errorf("save: %w", sentinel), nil, mapper)
	if rec.Code != http.StatusConflict || rec.Body.String() != "Конфликт версий\n" {
		t.Fatalf("custom mapper: status=%d body=%q", rec.Code, rec.Body.String())
	}
}

// TestErrorType проверяет методы Error, Unwrap, HTTPStatus, конструкторы и
// безопасность nil-указателя *Error.
func TestErrorType(t *testing.T) {
	e := NewError(http.StatusTeapot, "msg")
	if e.Error() != "msg" || e.HTTPStatus() != http.StatusTeapot || e.Unwrap() != nil {
		t.Fatalf("NewError methods: err=%q status=%d unwrap=%v", e.Error(), e.HTTPStatus(), e.Unwrap())
	}

	cause := errors.New("cause")
	wrapped := WrapError(500, "safe", cause)
	if !errors.Is(wrapped, cause) {
		t.Fatal("WrapError must unwrap to cause")
	}
	if !strings.Contains(wrapped.Error(), "safe") || !strings.Contains(wrapped.Error(), "cause") {
		t.Fatalf("Error() = %q, want message and cause", wrapped.Error())
	}
	if WrapError(500, "safe", nil) != nil {
		t.Fatal("WrapError with nil cause must return nil")
	}
	empty := &Error{Status: http.StatusServiceUnavailable}
	if empty.Error() != http.StatusText(http.StatusServiceUnavailable) {
		t.Fatalf("empty Error() = %q", empty.Error())
	}
	causeOnly := &Error{Status: http.StatusInternalServerError, Err: cause}
	if causeOnly.Error() != "cause" {
		t.Fatalf("cause-only Error() = %q", causeOnly.Error())
	}

	var nilErr *Error
	if nilErr.Error() != "<nil>" || nilErr.Unwrap() != nil || nilErr.HTTPStatus() != http.StatusInternalServerError {
		t.Fatal("nil *Error methods are not safe")
	}
}
