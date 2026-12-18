package core

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lib/pq"
	"github.com/lib/pq/pqerror"

	"registry3/internal/httpapi"
)

// stubSQLStateError — тестовая ошибка, реализующая SQLState() string без
// использования драйвера PostgreSQL.
type stubSQLStateError struct {
	state string
	msg   string
}

// Error возвращает тестовое сообщение ошибки.
func (e stubSQLStateError) Error() string { return e.msg }

// SQLState возвращает заданный тестовый код SQLSTATE.
func (e stubSQLStateError) SQLState() string { return e.state }

// TestProblemErrorContract проверяет, что Problem и *Problem реализуют error,
// httpapi.StatusError и fmt.Stringer, а HTTP-статус берётся из Code.
func TestProblemErrorContract(t *testing.T) {
	var _ error = Problem{}
	var _ error = (*Problem)(nil)
	var _ httpapi.StatusError = Problem{}
	var _ httpapi.StatusError = (*Problem)(nil)

	p := Problem{Code: http.StatusConflict, Msg: "Конфликт версий"}
	if got := p.Error(); got != "Конфликт версий" {
		t.Fatalf("Error() = %q", got)
	}
	if got := p.HTTPStatus(); got != http.StatusConflict {
		t.Fatalf("HTTPStatus() = %d", got)
	}
	if got := fmt.Sprint(&p); got != "Конфликт версий" {
		t.Fatalf("fmt.Sprint(*Problem) = %q", got)
	}
	if p.Unwrap() != nil {
		t.Fatalf("Unwrap() без причины = %v, want nil", p.Unwrap())
	}
}

// TestProblemSafeMessages проверяет подстановку безопасных сообщений при
// пустом Msg, некорректных статусах и наличии внутренней причины Err.
func TestProblemSafeMessages(t *testing.T) {
	cause := errors.New("secret db password")
	cases := []struct {
		name       string
		problem    Problem
		wantStatus int
		wantMsg    string
	}{
		{"explicit 4xx", Problem{Code: 422, Msg: "Неверные данные", Err: cause}, 422, "Неверные данные"},
		{"explicit 5xx", Problem{Code: 503, Msg: "Сервис временно недоступен", Err: cause}, 503, "Сервис временно недоступен"},
		{"empty 500 hides cause", Problem{Code: 500, Err: cause}, 500, ErrMsgInternal},
		{"empty 503 hides cause", Problem{Code: 503, Err: cause}, 503, ErrMsgInternal},
		{"zero code hides cause", Problem{Err: cause}, 500, ErrMsgInternal},
		{"negative code", Problem{Code: -1, Msg: "internal", Err: cause}, 500, ErrMsgInternal},
		{"status below 100", Problem{Code: 99}, 500, ErrMsgInternal},
		{"status above 599", Problem{Code: 600, Msg: "bad"}, 500, ErrMsgInternal},
		{"empty 400", Problem{Code: 400}, 400, "Ошибка запроса (400)"},
		{"empty 404", Problem{Code: 404}, 404, "Ошибка запроса (404)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.problem.Error(); got != tc.wantMsg {
				t.Fatalf("Error() = %q, want %q", got, tc.wantMsg)
			}
			if strings.Contains(tc.problem.Error(), "secret") {
				t.Fatalf("Error() раскрывает причину: %q", tc.problem.Error())
			}
			if got := tc.problem.HTTPStatus(); got != tc.wantStatus {
				t.Fatalf("HTTPStatus() = %d, want %d", got, tc.wantStatus)
			}
			if tc.problem.Err != nil && !errors.Is(tc.problem, cause) {
				t.Fatal("Unwrap не возвращает исходную причину")
			}
			status, msg := httpapi.MapError(tc.problem)
			if status != tc.wantStatus || msg != tc.wantMsg {
				t.Fatalf("httpapi.MapError = (%d, %q), want (%d, %q)", status, msg, tc.wantStatus, tc.wantMsg)
			}
		})
	}
}

// TestProblemErrorsAs проверяет извлечение Problem и *Problem через errors.As
// для значений, указателей, обёрток и типизированного nil-указателя.
func TestProblemErrorsAs(t *testing.T) {
	val := Problem{Code: 409, Msg: "conflict"}
	ptrConcrete := &Problem{Code: 400, Msg: "bad request"}
	var ptr error = ptrConcrete

	for _, err := range []error{val, &val, fmt.Errorf("outer: %w", val)} {
		var gotVal Problem
		if !errors.As(err, &gotVal) || gotVal.Code != 409 || gotVal.Msg != "conflict" {
			t.Fatalf("errors.As в Problem для %T: %+v", err, gotVal)
		}
		var gotPtr *Problem
		if !errors.As(err, &gotPtr) || gotPtr == nil || gotPtr.Code != 409 {
			t.Fatalf("errors.As в *Problem для %T: %+v", err, gotPtr)
		}
	}

	for _, err := range []error{ptr, fmt.Errorf("outer: %w", ptr)} {
		var gotVal Problem
		if !errors.As(err, &gotVal) || gotVal.Code != 400 || gotVal.Msg != "bad request" {
			t.Fatalf("errors.As в Problem для *Problem %T: %+v", err, gotVal)
		}
		var gotPtr *Problem
		if !errors.As(err, &gotPtr) || gotPtr != ptrConcrete {
			t.Fatalf("errors.As в *Problem для %T: %p, want %p", err, gotPtr, ptrConcrete)
		}
	}

	var nilPtr *Problem
	var typedNil error = nilPtr
	if status, msg, ok := MapError(typedNil); !ok || status != 500 || msg != ErrMsgInternal {
		t.Fatalf("MapError(typed nil) = (%d, %q, %t)", status, msg, ok)
	}
	if got := ToProblem(typedNil); got.Code != 500 || got.Msg != ErrMsgInternal {
		t.Fatalf("ToProblem(typed nil) = %+v", got)
	}
	if got := ToProblem(nilAsProblemError{}); got.Code != 500 || got.Msg != ErrMsgInternal {
		t.Fatalf("ToProblem(nilAsProblemError) = %+v", got)
	}
}

// nilAsProblemError — тестовая ошибка, чей метод As подставляет nil в *Problem.
type nilAsProblemError struct{}

// Error возвращает описание тестовой ошибки.
func (nilAsProblemError) Error() string { return "nil As" }

// As подставляет nil, если целью является *Problem, иначе возвращает false.
func (nilAsProblemError) As(target any) bool {
	if pp, ok := target.(**Problem); ok {
		*pp = nil
		return true
	}
	return false
}

// TestToProblemAndFromError проверяет нормализацию nil, Problem, обёрнутых
// Problem, неизвестных ошибок и сохранение цепочки errors.Is.
func TestToProblemAndFromError(t *testing.T) {
	if got := ToProblem(nil); got != (Problem{}) {
		t.Fatalf("ToProblem(nil) = %+v", got)
	}
	if got := FromError(nil); got != nil {
		t.Fatalf("FromError(nil) = %v", got)
	}

	direct := Problem{Code: 403, Msg: "Нет доступа к этой операции"}
	if got := ToProblem(direct); got != direct {
		t.Fatalf("ToProblem(Problem) = %+v, want %+v", got, direct)
	}
	if got := ToProblem(&direct); got != direct {
		t.Fatalf("ToProblem(*Problem) = %+v, want %+v", got, direct)
	}

	wrapped := fmt.Errorf("save card: %w", direct)
	got := ToProblem(wrapped)
	if got.Code != 403 || got.Msg != "Нет доступа к этой операции" {
		t.Fatalf("ToProblem(wrapped Problem) = %+v", got)
	}
	if !errors.Is(got, direct) || !errors.Is(got, wrapped) {
		t.Fatalf("потеряна цепочка обёрток: %v", got)
	}
	if status, msg := httpapi.MapError(got); status != 403 || msg != "Нет доступа к этой операции" {
		t.Fatalf("httpapi.MapError(wrapped Problem) = (%d, %q)", status, msg)
	}

	sentinel := errors.New("secret internal failure")
	unknown := fmt.Errorf("query cards: %w", sentinel)
	got = ToProblem(unknown)
	if got.Code != 500 || got.Msg != ErrMsgInternal {
		t.Fatalf("ToProblem(unknown) = %+v", got)
	}
	if strings.Contains(got.Error(), "secret") || strings.Contains(got.Msg, "query cards") {
		t.Fatalf("утечка деталей неизвестной ошибки: %q", got.Error())
	}
	if !errors.Is(got, sentinel) {
		t.Fatal("errors.Is не находит исходную ошибку")
	}
}

// TestPostgreSQLErrorMapping проверяет таблицу преобразования SQLSTATE
// PostgreSQL для прямых *pq.Error, обёрнутых *pq.Error и произвольных
// реализаций SQLState() string.
func TestPostgreSQLErrorMapping(t *testing.T) {
	cases := []struct {
		code     pqerror.Code
		wantCode int
		wantMsg  string
	}{
		{pqerror.UniqueViolation, 409, ErrMsgConflict},
		{pqerror.ExclusionViolation, 409, ErrMsgConflict},
		{pqerror.TRSerializationFailure, 409, ErrMsgConflict},
		{pqerror.TRDeadlockDetected, 409, ErrMsgConflict},
		{pqerror.RestrictViolation, 400, ErrMsgBadRequest},
		{pqerror.NotNullViolation, 400, ErrMsgBadRequest},
		{pqerror.ForeignKeyViolation, 400, ErrMsgBadRequest},
		{pqerror.CheckViolation, 400, ErrMsgBadRequest},
		{pqerror.InvalidTextRepresentation, 400, ErrMsgBadRequest},
		{pqerror.StringDataRightTruncation, 400, ErrMsgBadRequest},
		{pqerror.NumericValueOutOfRange, 400, ErrMsgBadRequest},
		{pqerror.InvalidDatetimeFormat, 400, ErrMsgBadRequest},
		{pqerror.DatetimeFieldOverflow, 400, ErrMsgBadRequest},
		{pqerror.CharacterNotInRepertoire, 400, ErrMsgBadRequest},
		{pqerror.InvalidBinaryRepresentation, 400, ErrMsgBadRequest},
		{pqerror.BadCopyFileFormat, 400, ErrMsgBadRequest},
		{pqerror.UntranslatableCharacter, 400, ErrMsgBadRequest},
		{pqerror.NonstandardUseOfEscapeCharacter, 400, ErrMsgBadRequest},
		{pqerror.RaiseException, 500, ErrMsgInternal},
		{pqerror.InternalError, 500, ErrMsgInternal},
		{pqerror.ConnectionFailure, 500, ErrMsgInternal},
		{pqerror.UndefinedTable, 500, ErrMsgInternal},
		{pqerror.QueryCanceled, 500, ErrMsgInternal},
		{pqerror.Code("23599"), 500, ErrMsgInternal},
		{pqerror.Code(""), 500, ErrMsgInternal},
	}

	for _, tc := range cases {
		t.Run(string(tc.code), func(t *testing.T) {
			pqErr := &pq.Error{
				Code:       tc.code,
				Message:    "secret postgres detail",
				Constraint: "phone_unique",
				Table:      "phone_numbers",
			}
			inputs := []struct {
				name string
				err  error
			}{
				{"direct pq", pqErr},
				{"wrapped pq", fmt.Errorf("update phone_numbers: %w", pqErr)},
				{"custom sqlstate", fmt.Errorf("db call: %w", stubSQLStateError{state: string(tc.code), msg: "secret postgres detail"})},
			}
			for _, in := range inputs {
				t.Run(in.name, func(t *testing.T) {
					status, msg, ok := MapError(in.err)
					if !ok || status != tc.wantCode || msg != tc.wantMsg {
						t.Fatalf("MapError = (%d, %q, %t), want (%d, %q, true)", status, msg, ok, tc.wantCode, tc.wantMsg)
					}

					p := ToProblem(in.err)
					if p.Code != tc.wantCode || p.Msg != tc.wantMsg || p.Error() != tc.wantMsg {
						t.Fatalf("ToProblem = %+v, Error() = %q", p, p.Error())
					}
					if strings.Contains(p.Error(), "secret") {
						t.Fatalf("утечка деталей PostgreSQL: %q", p.Error())
					}
					if !errors.Is(p, in.err) {
						t.Fatal("ToProblem потерял исходную ошибку")
					}

					if status, msg := httpapi.MapError(FromError(in.err)); status != tc.wantCode || msg != tc.wantMsg {
						t.Fatalf("httpapi.MapError(FromError) = (%d, %q), want (%d, %q)", status, msg, tc.wantCode, tc.wantMsg)
					}
				})
			}

			var extracted *pq.Error
			if !errors.As(ToProblem(fmt.Errorf("wrap: %w", pqErr)), &extracted) || extracted != pqErr {
				t.Fatal("errors.As не находит исходный *pq.Error внутри Problem")
			}
		})
	}
}

// TestMapErrorUnrecognized проверяет, что MapError не перехватывает nil,
// неизвестные ошибки и *http.MaxBytesError (оставляя их httpapi).
func TestMapErrorUnrecognized(t *testing.T) {
	for _, err := range []error{nil, errors.New("boom"), &http.MaxBytesError{Limit: 10}} {
		if status, msg, ok := MapError(err); ok || status != 0 || msg != "" {
			t.Fatalf("MapError(%v) = (%d, %q, %t), want (0, \"\", false)", err, status, msg, ok)
		}
	}

	rec := httptest.NewRecorder()
	httpapi.WriteError(rec, &http.MaxBytesError{Limit: 10}, MapError)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("MaxBytesError через WriteError = %d, want 413", rec.Code)
	}
}

// TestHTTPAPIAdapterWithCoreErrors проверяет совместную работу core.Problem,
// core.MapError и httpapi.Adapter, а также совпадение текста ошибки 500.
func TestHTTPAPIAdapterWithCoreErrors(t *testing.T) {
	if ErrMsgInternal != httpapi.DefaultInternalMessage {
		t.Fatalf("ErrMsgInternal = %q, httpapi.DefaultInternalMessage = %q", ErrMsgInternal, httpapi.DefaultInternalMessage)
	}

	h := httpapi.Adapter(func(w http.ResponseWriter, r *http.Request) error {
		switch r.URL.Path {
		case "/conflict":
			return FromError(fmt.Errorf("insert: %w", &pq.Error{Code: pqerror.UniqueViolation, Message: "secret"}))
		case "/bad":
			return Problem{Code: 400, Msg: "Выберите от 1 до 500 строк"}
		default:
			return FromError(errors.New("secret connection string"))
		}
	}, httpapi.WithErrorMapper(MapError))

	for _, tc := range []struct {
		path       string
		wantStatus int
		wantBody   string
	}{
		{"/conflict", 409, ErrMsgConflict + "\n"},
		{"/bad", 400, "Выберите от 1 до 500 строк\n"},
		{"/internal", 500, ErrMsgInternal + "\n"},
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
}

// TestFromPanic проверяет преобразование значений recover() в Problem.
func TestFromPanic(t *testing.T) {
	if got := FromPanic(nil); got != (Problem{}) {
		t.Fatalf("FromPanic(nil) = %+v", got)
	}
	if got := FromPanic(Problem{Code: 429, Msg: "Повторите позже"}); got.Code != 429 || got.Msg != "Повторите позже" {
		t.Fatalf("FromPanic(Problem) = %+v", got)
	}
	if got := FromPanic(&Problem{Code: 401, Msg: "Сеанс завершён"}); got.Code != 401 || got.Msg != "Сеанс завершён" {
		t.Fatalf("FromPanic(*Problem) = %+v", got)
	}
	if got := FromPanic(&pq.Error{Code: pqerror.TRDeadlockDetected, Message: "secret"}); got.Code != 409 || got.Msg != ErrMsgConflict {
		t.Fatalf("FromPanic(*pq.Error) = %+v", got)
	}
	if got := FromPanic(errors.New("secret")); got.Code != 500 || got.Msg != ErrMsgInternal {
		t.Fatalf("FromPanic(error) = %+v", got)
	}
	for _, x := range []any{"secret string panic", 42} {
		got := FromPanic(x)
		if got.Code != 500 || got.Msg != ErrMsgInternal || strings.Contains(got.Error(), "secret") {
			t.Fatalf("FromPanic(%v) = %+v", x, got)
		}
		if got.Err == nil {
			t.Fatalf("FromPanic(%v) не сохранил причину в Err", x)
		}
	}
}
