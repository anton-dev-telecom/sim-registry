package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/lib/pq"

	"registry3/internal/core"
	"registry3/internal/httpapi"
)

// stubSessionRow — тестовая реализация rowScanner с полями сеанса или ошибкой.
type stubSessionRow struct {
	login  string
	role   string
	dept   string
	rights string
	otp    bool
	err    error
}

// Scan заполняет dest значениями сеанса либо возвращает настроенную ошибку.
func (s stubSessionRow) Scan(dest ...any) error {
	if s.err != nil {
		return s.err
	}
	*(dest[0].(*string)) = s.login
	*(dest[1].(*string)) = s.role
	*(dest[2].(*string)) = s.dept
	if scanner, ok := dest[3].(sql.Scanner); ok {
		if err := scanner.Scan(s.rights); err != nil {
			return err
		}
	}
	*(dest[4].(*bool)) = s.otp
	return nil
}

// assertSessionEnded проверяет, что ошибка является core.Problem со статусом 401
// и прежним сообщением «Сеанс завершён», корректно маппящимся в HTTP-ответ.
func assertSessionEnded(t *testing.T, err error) {
	t.Helper()
	var p core.Problem
	if !errors.As(err, &p) {
		t.Fatalf("error type = %T (%v), want core.Problem", err, err)
	}
	if p.Code != http.StatusUnauthorized || p.Msg != "Сеанс завершён" {
		t.Fatalf("problem = %#v, want 401 «Сеанс завершён»", p)
	}
	status, msg := httpapi.MapError(err)
	if status != http.StatusUnauthorized || msg != "Сеанс завершён" {
		t.Fatalf("httpapi.MapError = (%d, %q), want (401, %q)", status, msg, "Сеанс завершён")
	}
}

// TestHashToken проверяет SHA-256 хеширование токена сеанса.
func TestHashToken(t *testing.T) {
	const wantABC = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got := HashToken("abc"); got != wantABC {
		t.Fatalf("HashToken(%q) = %q, want %q", "abc", got, wantABC)
	}
	if got := HashToken(""); len(got) != 64 || got == wantABC {
		t.Fatalf("HashToken(empty) = %q", got)
	}
}

// TestTokenFromRequest проверяет чтение cookie sim3 и хеширование её значения.
func TestTokenFromRequest(t *testing.T) {
	cases := []struct {
		name    string
		cookies []*http.Cookie
		nilReq  bool
		want    string
	}{
		{name: "nil request", nilReq: true, want: ""},
		{name: "no cookies", want: ""},
		{name: "unrelated cookie", cookies: []*http.Cookie{{Name: "other", Value: "secret"}}, want: ""},
		{name: "sim3 cookie", cookies: []*http.Cookie{{Name: CookieName, Value: "secret"}}, want: HashToken("secret")},
		{
			name:    "sim3 among other cookies",
			cookies: []*http.Cookie{{Name: "other", Value: "x"}, {Name: CookieName, Value: "raw-token"}},
			want:    HashToken("raw-token"),
		},
		{name: "empty sim3 value keeps legacy hash", cookies: []*http.Cookie{{Name: CookieName, Value: ""}}, want: HashToken("")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var req *http.Request
			if !tc.nilReq {
				req = httptest.NewRequest(http.MethodGet, "/api/me", nil)
				for _, c := range tc.cookies {
					req.AddCookie(c)
				}
			}
			if got := TokenFromRequest(req); got != tc.want {
				t.Fatalf("TokenFromRequest = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestLoadActorSuccess проверяет загрузку актора, SQL-запрос продления сеанса,
// передачу хеша токена, прав, OTP и PASS_MIN.
func TestLoadActorSuccess(t *testing.T) {
	t.Setenv("PASS_MIN", "15")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var gotCtx context.Context
	var gotQuery string
	var gotArgs []any
	query := func(qctx context.Context, q string, args ...any) rowScanner {
		gotCtx = qctx
		gotQuery = q
		gotArgs = args
		return stubSessionRow{login: "ivanov", role: "Оператор", dept: "Отдел", rights: "{create,edit}", otp: true}
	}

	actor, err := loadActor(ctx, query, HashToken("raw-token"))
	if err != nil {
		t.Fatalf("loadActor error: %v", err)
	}
	if gotCtx != ctx {
		t.Fatal("context was not propagated to query")
	}
	if gotQuery != sessionQuery || !strings.Contains(gotQuery, "UPDATE sessions SET seen=now()") ||
		!strings.Contains(gotQuery, Live) || !strings.Contains(gotQuery, "WHERE u.enabled") {
		t.Fatalf("unexpected session query: %q", gotQuery)
	}
	if len(gotArgs) != 1 || gotArgs[0] != HashToken("raw-token") {
		t.Fatalf("query args = %v, want hashed token", gotArgs)
	}
	if actor.Login != "ivanov" || actor.Role != "Оператор" || actor.Dept != "Отдел" ||
		!reflect.DeepEqual(actor.Rights, []string{"create", "edit"}) || !actor.OTP || actor.Min != 15 || actor.IP != "" {
		t.Fatalf("actor = %#v", actor)
	}
}

// TestLoadActorDefaults проверяет PASS_MIN по умолчанию и пустой массив прав.
func TestLoadActorDefaults(t *testing.T) {
	t.Setenv("PASS_MIN", "")
	query := func(_ context.Context, _ string, _ ...any) rowScanner {
		return stubSessionRow{login: "admin", role: "Администратор", rights: "{}"}
	}
	actor, err := loadActor(context.Background(), query, "hashed")
	if err != nil {
		t.Fatalf("loadActor error: %v", err)
	}
	if actor.Min != 12 {
		t.Fatalf("Min = %d, want default 12", actor.Min)
	}
	if actor.Rights == nil || len(actor.Rights) != 0 {
		t.Fatalf("Rights = %#v, want non-nil empty slice", actor.Rights)
	}
	if actor.OTP {
		t.Fatal("OTP must be false")
	}
}

// TestLoadActorMissingAndExpired проверяет 401 «Сеанс завершён» при пустом токене
// и при отсутствии/истечении сеанса (sql.ErrNoRows).
func TestLoadActorMissingAndExpired(t *testing.T) {
	t.Run("empty token skips database", func(t *testing.T) {
		called := false
		query := func(_ context.Context, _ string, _ ...any) rowScanner {
			called = true
			return stubSessionRow{}
		}
		actor, err := loadActor(context.Background(), query, "")
		assertSessionEnded(t, err)
		if called {
			t.Fatal("database must not be queried for empty token")
		}
		if !reflect.DeepEqual(actor, core.Actor{}) {
			t.Fatalf("actor = %#v, want zero", actor)
		}
	})

	for _, tc := range []struct {
		name string
		err  error
	}{
		{name: "no rows", err: sql.ErrNoRows},
		{name: "wrapped no rows", err: fmt.Errorf("query session: %w", sql.ErrNoRows)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			query := func(_ context.Context, _ string, _ ...any) rowScanner {
				return stubSessionRow{err: tc.err}
			}
			actor, err := loadActor(context.Background(), query, "unknown-hash")
			assertSessionEnded(t, err)
			if !reflect.DeepEqual(actor, core.Actor{}) {
				t.Fatalf("actor = %#v, want zero", actor)
			}
		})
	}
}

// TestLoadActorDatabaseErrors проверяет нормализацию ошибок БД без утечки деталей.
func TestLoadActorDatabaseErrors(t *testing.T) {
	cases := []struct {
		name       string
		cause      error
		wantStatus int
		wantMsg    string
	}{
		{
			name:       "plain db error hidden",
			cause:      errors.New("secret db password"),
			wantStatus: http.StatusInternalServerError,
			wantMsg:    core.ErrMsgInternal,
		},
		{
			name:       "serialization failure conflict",
			cause:      &pq.Error{Code: "40001", Message: "secret serialization detail"},
			wantStatus: http.StatusConflict,
			wantMsg:    core.ErrMsgConflict,
		},
		{
			name:       "postgres internal error hidden",
			cause:      &pq.Error{Code: "XX000", Message: "secret sql detail"},
			wantStatus: http.StatusInternalServerError,
			wantMsg:    core.ErrMsgInternal,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			query := func(_ context.Context, _ string, _ ...any) rowScanner {
				return stubSessionRow{err: tc.cause}
			}
			actor, err := loadActor(context.Background(), query, "hashed")
			if err == nil {
				t.Fatal("expected normalized error")
			}
			var p core.Problem
			if !errors.As(err, &p) || p.Code != tc.wantStatus || p.Msg != tc.wantMsg {
				t.Fatalf("error = %#v, want (%d, %q)", err, tc.wantStatus, tc.wantMsg)
			}
			if !errors.Is(err, tc.cause) {
				t.Fatal("original cause must be preserved for errors.Is")
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatalf("internal details leaked: %q", err.Error())
			}
			if !reflect.DeepEqual(actor, core.Actor{}) {
				t.Fatalf("actor = %#v, want zero", actor)
			}
		})
	}
}

// TestLoadActorFromRequestNil проверяет безопасную обработку nil-запроса.
func TestLoadActorFromRequestNil(t *testing.T) {
	actor, err := LoadActorFromRequest(nil)
	assertSessionEnded(t, err)
	if !reflect.DeepEqual(actor, core.Actor{}) {
		t.Fatalf("actor = %#v, want zero", actor)
	}
}
