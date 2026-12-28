package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lib/pq"
	"github.com/lib/pq/pqerror"

	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
)

// TestCoreErrorsWithHTTPAPIAdapter проверяет совместную работу core.Problem,
// core.MapError и httpapi.Adapter, совпадение текста ошибки 500, а также
// маппинг *http.MaxBytesError в 413 через httpapi.WriteError.
func TestCoreErrorsWithHTTPAPIAdapter(t *testing.T) {
	if core.ErrMsgInternal != httpapi.DefaultInternalMessage {
		t.Fatalf("ErrMsgInternal = %q, httpapi.DefaultInternalMessage = %q", core.ErrMsgInternal, httpapi.DefaultInternalMessage)
	}

	h := httpapi.Adapter(func(w http.ResponseWriter, r *http.Request) error {
		switch r.URL.Path {
		case "/conflict":
			return core.FromError(fmt.Errorf("insert: %w", &pq.Error{Code: pqerror.UniqueViolation, Message: "secret"}))
		case "/bad":
			return core.Problem{Code: 400, Msg: "Выберите от 1 до 500 строк"}
		default:
			return core.FromError(errors.New("secret connection string"))
		}
	}, httpapi.WithErrorMapper(core.MapError))

	for _, tc := range []struct {
		path       string
		wantStatus int
		wantBody   string
	}{
		{"/conflict", 409, core.ErrMsgConflict + "\n"},
		{"/bad", 400, "Выберите от 1 до 500 строк\n"},
		{"/internal", 500, core.ErrMsgInternal + "\n"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, tc.path, nil))
		if rec.Code != tc.wantStatus || rec.Body.String() != tc.wantBody {
			t.Fatalf("%s: status=%d body=%q, want (%d, %q)", tc.path, rec.Code, rec.Body.String(), tc.wantStatus, tc.wantBody)
		}
		if strings.Contains(rec.Body.String(), "secret") {
			t.Fatalf("%s: утечка деталей в ответ: %q", tc.path, rec.Body.String())
		}
	}

	if status, msg, ok := core.MapError(errors.New("boom")); ok || status != 0 || msg != "" {
		t.Fatalf("MapError(unknown) = (%d, %q, %t), want (0, \"\", false)", status, msg, ok)
	}
	rec := httptest.NewRecorder()
	httpapi.WriteError(rec, &http.MaxBytesError{Limit: 10}, core.MapError)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("MaxBytesError через WriteError = %d, want 413", rec.Code)
	}
}
