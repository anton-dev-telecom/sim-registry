package core

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/lib/pq"
	"github.com/lib/pq/pqerror"

	"registry3/internal/httpapi"
)

// fakeResult — тестовая реализация sql.Result.
type fakeResult int64

// LastInsertId возвращает 0 для тестового результата.
func (r fakeResult) LastInsertId() (int64, error) { return 0, nil }

// RowsAffected возвращает заданное количество затронутых строк.
func (r fakeResult) RowsAffected() (int64, error) { return int64(r), nil }

// execCall записывает SQL-запрос и аргументы вызова.
type execCall struct {
	query string
	args  []any
}

// fakeTx — тестовая реализация Tx с журналом событий и инъекцией ошибок.
type fakeTx struct {
	events      *[]string
	execs       []execCall
	execErr     error
	execErrOn   string
	commitErr   error
	rollbackErr error
	commits     int
	rollbacks   int
	queries     []execCall
	queryRows   []execCall
}

// record добавляет событие в общий журнал, если он задан.
func (f *fakeTx) record(event string) {
	if f.events != nil {
		*f.events = append(*f.events, event)
	}
}

// ExecContext записывает вызов ExecContext и возвращает настроенную ошибку.
func (f *fakeTx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	f.record("exec")
	f.execs = append(f.execs, execCall{query: query, args: args})
	if f.execErr != nil && (f.execErrOn == "" || strings.Contains(query, f.execErrOn)) {
		return nil, f.execErr
	}
	return fakeResult(1), nil
}

// QueryContext записывает вызов QueryContext.
func (f *fakeTx) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	f.record("query")
	f.queries = append(f.queries, execCall{query: query, args: args})
	if f.execErr != nil {
		return nil, f.execErr
	}
	return nil, nil
}

// QueryRowContext записывает вызов QueryRowContext.
func (f *fakeTx) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	f.record("query_row")
	f.queryRows = append(f.queryRows, execCall{query: query, args: args})
	return nil
}

// Commit увеличивает счётчик фиксаций и возвращает настроенную ошибку.
func (f *fakeTx) Commit() error {
	f.record("commit")
	f.commits++
	return f.commitErr
}

// Rollback увеличивает счётчик откатов и возвращает настроенную ошибку.
func (f *fakeTx) Rollback() error {
	f.record("rollback")
	f.rollbacks++
	return f.rollbackErr
}

// fakeDB — тестовая реализация Beginner[*fakeTx].
type fakeDB struct {
	tx    *fakeTx
	err   error
	calls int
	opts  *sql.TxOptions
	ctx   context.Context
}

// BeginTx возвращает настроенную транзакцию или ошибку начала.
func (d *fakeDB) BeginTx(ctx context.Context, opts *sql.TxOptions) (*fakeTx, error) {
	d.calls++
	d.ctx = ctx
	d.opts = opts
	if d.tx != nil {
		d.tx.record("begin")
	}
	if d.err != nil {
		return nil, d.err
	}
	if d.tx == nil {
		d.tx = &fakeTx{}
	}
	return d.tx, nil
}

// testActor возвращает актора с заполненными логином, IP и подразделением.
func testActor() Actor {
	return Actor{Login: "ivanov", IP: "192.0.2.10", Dept: "Отдел продаж", Role: "Инженер"}
}

// TestInTxCommitOnSuccess проверяет порядок begin → set_config → callback →
// commit, установку app.actor/app.ip и отсутствие отката при успехе.
func TestInTxCommitOnSuccess(t *testing.T) {
	var events []string
	tx := &fakeTx{events: &events}
	db := &fakeDB{tx: tx}
	actor := testActor()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var gotSession *TxSession
	err := InTx(ctx, db, actor, func(s *TxSession) error {
		events = append(events, "callback")
		gotSession = s
		return nil
	})
	if err != nil {
		t.Fatalf("InTx вернул ошибку: %v", err)
	}
	wantEvents := []string{"begin", "exec", "callback", "commit"}
	if strings.Join(events, ",") != strings.Join(wantEvents, ",") {
		t.Fatalf("порядок событий = %v, want %v", events, wantEvents)
	}
	if db.calls != 1 || db.opts != nil || db.ctx != ctx {
		t.Fatalf("BeginTx: calls=%d opts=%v ctx=%v", db.calls, db.opts, db.ctx)
	}
	if len(tx.execs) != 1 || tx.execs[0].query != setActorSQL {
		t.Fatalf("запросы ExecContext = %+v", tx.execs)
	}
	args := tx.execs[0].args
	if len(args) != 2 || args[0] != actor.Login || args[1] != actor.IP {
		t.Fatalf("аргументы set_config = %v, want [%q %q]", args, actor.Login, actor.IP)
	}
	if tx.commits != 1 || tx.rollbacks != 0 {
		t.Fatalf("commits=%d rollbacks=%d, want (1, 0)", tx.commits, tx.rollbacks)
	}
	if gotSession == nil || gotSession.Raw() != tx || !reflect.DeepEqual(gotSession.Actor(), actor) {
		t.Fatalf("некорректный TxSession: %+v", gotSession)
	}
}

// TestInTxAuditAndQueries проверяет SetAction, Audit и делегирование
// ExecContext/QueryContext/QueryRowContext внутри транзакции.
func TestInTxAuditAndQueries(t *testing.T) {
	tx := &fakeTx{}
	db := &fakeDB{tx: tx}
	actor := testActor()

	err := InTx(context.Background(), db, actor, func(s *TxSession) error {
		if err := s.SetAction(context.Background(), "Импорт", "batch-42"); err != nil {
			return err
		}
		if _, err := s.ExecContext(context.Background(), "UPDATE phone_numbers SET version=version+1 WHERE id=$1", 7); err != nil {
			return err
		}
		_, _ = s.QueryContext(context.Background(), "SELECT id FROM phone_numbers WHERE dept=$1", actor.Dept)
		_ = s.QueryRowContext(context.Background(), "SELECT vals FROM phone_numbers WHERE id=$1", 7)
		return s.Audit(context.Background(), "Изменение", "79990000000")
	})
	if err != nil {
		t.Fatalf("InTx: %v", err)
	}
	if len(tx.execs) != 4 {
		t.Fatalf("всего ExecContext = %d, want 4", len(tx.execs))
	}
	if got := tx.execs[1]; got.query != setActionSQL || len(got.args) != 2 || got.args[0] != "Импорт" || got.args[1] != "batch-42" {
		t.Fatalf("SetAction: %+v", got)
	}
	if got := tx.execs[2]; !strings.HasPrefix(got.query, "UPDATE phone_numbers") || len(got.args) != 1 || got.args[0] != 7 {
		t.Fatalf("ExecContext: %+v", got)
	}
	audit := tx.execs[3]
	if audit.query != insertAuditSQL {
		t.Fatalf("SQL аудита = %q, want %q", audit.query, insertAuditSQL)
	}
	wantArgs := []any{actor.Login, actor.IP, "Изменение", "79990000000", actor.Dept}
	if len(audit.args) != len(wantArgs) {
		t.Fatalf("аргументы аудита = %v", audit.args)
	}
	for i := range wantArgs {
		if audit.args[i] != wantArgs[i] {
			t.Fatalf("аргумент аудита[%d] = %v, want %v", i, audit.args[i], wantArgs[i])
		}
	}
	if len(tx.queries) != 1 || tx.queries[0].args[0] != actor.Dept {
		t.Fatalf("QueryContext: %+v", tx.queries)
	}
	if len(tx.queryRows) != 1 || tx.queryRows[0].args[0] != 7 {
		t.Fatalf("QueryRowContext: %+v", tx.queryRows)
	}
	if tx.commits != 1 || tx.rollbacks != 0 {
		t.Fatalf("commits=%d rollbacks=%d", tx.commits, tx.rollbacks)
	}
}

// TestWriteAudit проверяет автономную запись аудита через Querier и возврат
// исходной ошибки записи.
func TestWriteAudit(t *testing.T) {
	tx := &fakeTx{}
	actor := testActor()
	if err := WriteAudit(context.Background(), tx, actor, "Выход", ""); err != nil {
		t.Fatalf("WriteAudit: %v", err)
	}
	if len(tx.execs) != 1 || tx.execs[0].query != insertAuditSQL || tx.execs[0].args[2] != "Выход" {
		t.Fatalf("WriteAudit вызовы: %+v", tx.execs)
	}

	sentinel := errors.New("audit insert failed")
	bad := &fakeTx{execErr: sentinel}
	if err := WriteAudit(context.Background(), bad, actor, "Выход", ""); !errors.Is(err, sentinel) {
		t.Fatalf("WriteAudit ошибка = %v, want %v", err, sentinel)
	}
}

// TestInTxRollbackOnReturnedError проверяет откат при возвращённой ошибке,
// сокрытие деталей неизвестной ошибки и сохранение errors.Is.
func TestInTxRollbackOnReturnedError(t *testing.T) {
	sentinel := errors.New("secret disk failure")
	tx := &fakeTx{}
	db := &fakeDB{tx: tx}

	err := InTx(context.Background(), db, testActor(), func(s *TxSession) error {
		return fmt.Errorf("write cards: %w", sentinel)
	})
	if tx.rollbacks != 1 || tx.commits != 0 {
		t.Fatalf("commits=%d rollbacks=%d, want (0, 1)", tx.commits, tx.rollbacks)
	}
	p := ToProblem(err)
	if p.Code != 500 || p.Msg != ErrMsgInternal {
		t.Fatalf("нормализованная ошибка = %+v", p)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("утечка деталей ошибки: %q", err.Error())
	}
	if !errors.Is(err, sentinel) {
		t.Fatal("errors.Is не находит исходную ошибку")
	}
}

// TestInTxRollbackOnDomainErrors проверяет сохранение статуса Problem и
// маппинг ошибок PostgreSQL при откате транзакции.
func TestInTxRollbackOnDomainErrors(t *testing.T) {
	cases := []struct {
		name       string
		fnErr      error
		wantStatus int
		wantMsg    string
	}{
		{"problem conflict", Problem{Code: 409, Msg: "Карточки изменились. Обновите список, изменения не сохранены."}, 409, "Карточки изменились. Обновите список, изменения не сохранены."},
		{"wrapped problem", fmt.Errorf("check: %w", Problem{Code: 400, Msg: "Неверный статус"}), 400, "Неверный статус"},
		{"unique violation", &pq.Error{Code: pqerror.UniqueViolation, Message: "duplicate key"}, 409, ErrMsgConflict},
		{"wrapped fk violation", fmt.Errorf("update: %w", &pq.Error{Code: pqerror.ForeignKeyViolation, Message: "fk"}), 400, ErrMsgBadRequest},
		{"deadlock", &pq.Error{Code: pqerror.TRDeadlockDetected, Message: "deadlock"}, 409, ErrMsgConflict},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tx := &fakeTx{}
			err := InTx(context.Background(), &fakeDB{tx: tx}, testActor(), func(s *TxSession) error {
				return tc.fnErr
			})
			if tx.rollbacks != 1 || tx.commits != 0 {
				t.Fatalf("commits=%d rollbacks=%d, want (0, 1)", tx.commits, tx.rollbacks)
			}
			if status, msg, ok := MapError(err); !ok || status != tc.wantStatus || msg != tc.wantMsg {
				t.Fatalf("MapError = (%d, %q, %t), want (%d, %q, true)", status, msg, ok, tc.wantStatus, tc.wantMsg)
			}
			if !errors.Is(err, tc.fnErr) {
				t.Fatal("потеряна исходная ошибка колбэка")
			}
		})
	}
}

// TestInTxRollbackOnPanic проверяет откат при панике (строка, legacy Fail,
// Require, Check с pq.Error) и проброс исходного значения паники дальше.
func TestInTxRollbackOnPanic(t *testing.T) {
	pqErr := &pq.Error{Code: pqerror.UniqueViolation, Message: "duplicate"}
	cases := []struct {
		name string
		fn   func(*TxSession) error
	}{
		{"string panic", func(s *TxSession) error { panic("unexpected state") }},
		{"legacy Fail", func(s *TxSession) error { Fail("Неверные данные"); return nil }},
		{"legacy Require", func(s *TxSession) error { Require(false); return nil }},
		{"legacy Check pq", func(s *TxSession) error { Check(pqErr); return nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tx := &fakeTx{}
			var recovered any
			func() {
				defer func() { recovered = recover() }()
				_ = InTx(context.Background(), &fakeDB{tx: tx}, testActor(), tc.fn)
			}()
			if recovered == nil {
				t.Fatal("ожидалась паника")
			}
			if tx.rollbacks != 1 || tx.commits != 0 {
				t.Fatalf("commits=%d rollbacks=%d, want (0, 1)", tx.commits, tx.rollbacks)
			}
			switch tc.name {
			case "string panic":
				if recovered != "unexpected state" {
					t.Fatalf("recover = %v", recovered)
				}
			case "legacy Check pq":
				if recovered != pqErr {
					t.Fatalf("recover = %v, want исходный *pq.Error", recovered)
				}
			default:
				p, ok := recovered.(Problem)
				if !ok || p.Err != nil {
					t.Fatalf("recover = %#v, want исходный Problem", recovered)
				}
			}
		})
	}
}

// TestInTxBeginError проверяет ошибку начала транзакции: запросы и откат не
// выполняются, ошибка нормализуется.
func TestInTxBeginError(t *testing.T) {
	for _, beginErr := range []error{errors.New("connection refused"), &pq.Error{Code: pqerror.ConnectionFailure, Message: "secret"}} {
		tx := &fakeTx{}
		db := &fakeDB{tx: tx, err: beginErr}
		called := false
		err := InTx(context.Background(), db, testActor(), func(s *TxSession) error {
			called = true
			return nil
		})
		if called || db.calls != 1 || len(tx.execs) != 0 || tx.commits != 0 || tx.rollbacks != 0 {
			t.Fatalf("called=%t execs=%d commits=%d rollbacks=%d", called, len(tx.execs), tx.commits, tx.rollbacks)
		}
		p := ToProblem(err)
		if p.Code != 500 || p.Msg != ErrMsgInternal || !errors.Is(err, beginErr) {
			t.Fatalf("ошибка начала = %+v", p)
		}
	}
}

// TestInTxSetActorError проверяет откат без вызова колбэка, если установка
// app.actor/app.ip завершилась ошибкой.
func TestInTxSetActorError(t *testing.T) {
	sentinel := &pq.Error{Code: pqerror.SyntaxErrorOrAccessRuleViolation, Message: "secret"}
	tx := &fakeTx{execErr: sentinel}
	called := false
	err := InTx(context.Background(), &fakeDB{tx: tx}, testActor(), func(s *TxSession) error {
		called = true
		return nil
	})
	if called {
		t.Fatal("колбэк не должен вызываться при ошибке set_config")
	}
	if len(tx.execs) != 1 || tx.rollbacks != 1 || tx.commits != 0 {
		t.Fatalf("execs=%d commits=%d rollbacks=%d", len(tx.execs), tx.commits, tx.rollbacks)
	}
	if p := ToProblem(err); p.Code != 500 || p.Msg != ErrMsgInternal || !errors.Is(err, sentinel) {
		t.Fatalf("ошибка set_config = %+v", p)
	}
}

// TestInTxCommitError проверяет ошибку фиксации: повторный откат не вызывается,
// ошибка нормализуется (включая сбой сериализации при commit → 409).
func TestInTxCommitError(t *testing.T) {
	cases := []struct {
		name       string
		commitErr  error
		wantStatus int
		wantMsg    string
	}{
		{"unknown commit error", errors.New("secret commit failure"), 500, ErrMsgInternal},
		{"serialization failure on commit", &pq.Error{Code: pqerror.TRSerializationFailure, Message: "could not serialize"}, 409, ErrMsgConflict},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tx := &fakeTx{commitErr: tc.commitErr}
			err := InTx(context.Background(), &fakeDB{tx: tx}, testActor(), func(s *TxSession) error {
				return nil
			})
			if tx.commits != 1 || tx.rollbacks != 0 {
				t.Fatalf("commits=%d rollbacks=%d, want (1, 0)", tx.commits, tx.rollbacks)
			}
			if status, msg, ok := MapError(err); !ok || status != tc.wantStatus || msg != tc.wantMsg {
				t.Fatalf("MapError = (%d, %q, %t)", status, msg, ok)
			}
			if !errors.Is(err, tc.commitErr) {
				t.Fatal("потеряна ошибка фиксации")
			}
		})
	}
}

// TestInTxRollbackError проверяет ошибку отката: сохраняются обе причины, а
// HTTP-статус определяется исходной ошибкой колбэка, а не ошибкой отката.
func TestInTxRollbackError(t *testing.T) {
	fnErr := Problem{Code: 400, Msg: "Неверный диапазон"}
	rbErr := errors.New("secret rollback failure")
	tx := &fakeTx{rollbackErr: rbErr}

	err := InTx(context.Background(), &fakeDB{tx: tx}, testActor(), func(s *TxSession) error {
		return fnErr
	})
	if tx.rollbacks != 1 || tx.commits != 0 {
		t.Fatalf("commits=%d rollbacks=%d, want (0, 1)", tx.commits, tx.rollbacks)
	}
	if !errors.Is(err, fnErr) || !errors.Is(err, rbErr) {
		t.Fatalf("errors.Join потерял одну из ошибок: %v", err)
	}
	if status, msg, ok := MapError(err); !ok || status != 400 || msg != "Неверный диапазон" {
		t.Fatalf("MapError = (%d, %q, %t), want (400, \"Неверный диапазон\", true)", status, msg, ok)
	}
	if status, msg := httpapi.MapError(err); status != 400 || msg != "Неверный диапазон" {
		t.Fatalf("httpapi.MapError = (%d, %q)", status, msg)
	}
}

// TestInTxNilCallbackAndNilContext проверяет защиту от nil-колбэка и замену
// nil-контекста на context.Background().
func TestInTxNilCallbackAndNilContext(t *testing.T) {
	db := &fakeDB{}
	err := InTx(context.Background(), db, testActor(), nil)
	if db.calls != 0 {
		t.Fatal("BeginTx не должен вызываться при nil-колбэке")
	}
	if p := ToProblem(err); p.Code != 500 || p.Msg != ErrMsgInternal {
		t.Fatalf("ошибка nil-колбэка = %+v", p)
	}

	db = &fakeDB{}
	var nilCtx context.Context
	err = InTx(nilCtx, db, testActor(), func(s *TxSession) error { return nil })
	if err != nil || db.ctx != context.Background() {
		t.Fatalf("nil-контекст: err=%v ctx=%v", err, db.ctx)
	}
}

// stubDriver — минимальный драйвер database/sql для проверки InTx с реальным *sql.DB.
type stubDriver struct {
	conn *stubConn
}

// Open возвращает общее тестовое соединение.
func (d stubDriver) Open(string) (driver.Conn, error) { return d.conn, nil }

// stubConn — тестовое соединение database/sql со счётчиками вызовов.
type stubConn struct {
	execs     int
	commits   int
	rollbacks int
}

// Prepare не используется, так как соединение реализует driver.ExecerContext.
func (c *stubConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare is not supported")
}

// Close закрывает тестовое соединение.
func (c *stubConn) Close() error { return nil }

// Begin начинает тестовую транзакцию database/sql.
func (c *stubConn) Begin() (driver.Tx, error) { return &stubTx{conn: c}, nil }

// ExecContext выполняет запрос в памяти без реальной БД.
func (c *stubConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.execs++
	return driver.RowsAffected(1), nil
}

// stubTx — тестовая транзакция database/sql.
type stubTx struct {
	conn *stubConn
}

// Commit фиксирует тестовую транзакцию.
func (t *stubTx) Commit() error { t.conn.commits++; return nil }

// Rollback откатывает тестовую транзакцию.
func (t *stubTx) Rollback() error { t.conn.rollbacks++; return nil }

// TestNewTxSession проверяет создание TxSession поверх уже начатой транзакции.
func TestNewTxSession(t *testing.T) {
	tx := &fakeTx{}
	actor := testActor()
	session := NewTxSession(tx, actor)
	if session.Raw() != tx || !reflect.DeepEqual(session.Actor(), actor) {
		t.Fatalf("NewTxSession = raw %v actor %#v, want %v %#v", session.Raw(), session.Actor(), tx, actor)
	}
}

// TestInTxWithDatabaseSQL проверяет работу InTx с реальным *sql.DB и *sql.Tx
// поверх встроенного тестового драйвера (без PostgreSQL).
func TestInTxWithDatabaseSQL(t *testing.T) {
	conn := &stubConn{}
	sql.Register("core_in_tx_stub", stubDriver{conn: conn})
	db, err := sql.Open("core_in_tx_stub", "")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	actor := testActor()
	err = InTx(context.Background(), db, actor, func(s *TxSession) error {
		if _, ok := s.Raw().(*sql.Tx); !ok {
			t.Fatalf("Raw() = %T, want *sql.Tx", s.Raw())
		}
		return s.Audit(context.Background(), "Вход", "")
	})
	if err != nil {
		t.Fatalf("InTx commit: %v", err)
	}
	if conn.execs != 2 || conn.commits != 1 || conn.rollbacks != 0 {
		t.Fatalf("после успеха: execs=%d commits=%d rollbacks=%d", conn.execs, conn.commits, conn.rollbacks)
	}

	err = InTx(context.Background(), db, actor, func(s *TxSession) error {
		return errors.New("fail")
	})
	if err == nil {
		t.Fatal("ожидалась ошибка колбэка")
	}
	if conn.commits != 1 || conn.rollbacks != 1 {
		t.Fatalf("после ошибки: commits=%d rollbacks=%d, want (1, 1)", conn.commits, conn.rollbacks)
	}
}
