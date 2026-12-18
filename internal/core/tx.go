package core

import (
	"context"
	"database/sql"
	"errors"
)

const (
	// setActorSQL устанавливает транзакционно-локальные параметры app.actor и
	// app.ip, которые читают триггеры аудита PostgreSQL.
	setActorSQL = "SELECT set_config('app.actor',$1,true),set_config('app.ip',$2,true)"

	// setActionSQL устанавливает транзакционно-локальные параметры app.action и
	// app.batch для триггеров аудита карточек.
	setActionSQL = "SELECT set_config('app.action',$1,true),set_config('app.batch',$2,true)"

	// insertAuditSQL добавляет запись в журнал аудита от имени актора.
	insertAuditSQL = "INSERT INTO audit_log(actor,ip,action,detail,dept) VALUES($1,$2,$3,$4,$5)"
)

// Querier — общий интерфейс выполнения SQL-запросов, который реализуют
// *sql.DB, *sql.Tx, *sql.Conn и TxSession.
type Querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Tx — интерфейс транзакции БД с фиксацией и откатом. Реализуется *sql.Tx
// и тестовыми заглушками.
type Tx interface {
	Querier
	Commit() error
	Rollback() error
}

// Beginner — интерфейс начала транзакции с конкретным типом транзакции T.
// Параметр типа позволяет передавать *sql.DB напрямую (T = *sql.Tx) без
// адаптеров, а в юнит-тестах использовать заглушки (T = *fakeTx).
type Beginner[T Tx] interface {
	BeginTx(ctx context.Context, opts *sql.TxOptions) (T, error)
}

// TxSession — контекст выполняемой транзакции, передаваемый в колбэк InTx.
// Предоставляет доступ к SQL-запросам внутри транзакции, актору, настройке
// параметров аудита (app.action/app.batch) и записи в audit_log.
// Фиксация и откат выполняются только самим InTx; методы Commit/Rollback
// наружу не экспонируются, чтобы не нарушать жизненный цикл транзакции.
type TxSession struct {
	tx    Tx
	actor Actor
}

// NewTxSession создаёт сессию для уже начатой транзакции tx от имени actor.
// Предназначена для временного использования legacy-кодом (core.Req.Begin)
// при переходе на core.InTx и удаляется вместе с core.Req.
func NewTxSession(tx Tx, actor Actor) *TxSession {
	return &TxSession{tx: tx, actor: actor}
}

// Raw возвращает нижележащую транзакцию (в рабочем коде *sql.Tx) для
// вспомогательных функций, которым нужен исходный объект транзакции.
func (s *TxSession) Raw() Tx {
	return s.tx
}

// Actor возвращает актора, от имени которого выполняется транзакция.
func (s *TxSession) Actor() Actor {
	return s.actor
}

// ExecContext выполняет запрос внутри текущей транзакции.
func (s *TxSession) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return s.tx.ExecContext(ctx, query, args...)
}

// QueryContext выполняет запрос, возвращающий строки, внутри текущей транзакции.
func (s *TxSession) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return s.tx.QueryContext(ctx, query, args...)
}

// QueryRowContext выполняет запрос, возвращающий одну строку, внутри текущей транзакции.
func (s *TxSession) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return s.tx.QueryRowContext(ctx, query, args...)
}

// SetAction устанавливает транзакционно-локальные app.action и app.batch,
// которые триггер track_number записывает в audit_log.
func (s *TxSession) SetAction(ctx context.Context, action, batch string) error {
	_, err := s.tx.ExecContext(nonNilContext(ctx), setActionSQL, action, batch)
	return err
}

// Audit записывает событие в audit_log внутри текущей транзакции от имени
// актора сессии (actor.Login, actor.IP, actor.Dept).
func (s *TxSession) Audit(ctx context.Context, action, detail string) error {
	return WriteAudit(ctx, s.tx, s.actor, action, detail)
}

// WriteAudit добавляет запись в audit_log через переданный Querier
// (например, *sql.DB вне транзакции или *sql.Tx внутри неё) от имени actor.
// Возвращает исходную ошибку выполнения запроса.
func WriteAudit(ctx context.Context, q Querier, actor Actor, action, detail string) error {
	_, err := q.ExecContext(nonNilContext(ctx), insertAuditSQL, actor.Login, actor.IP, action, detail, actor.Dept)
	return err
}

// InTx выполняет fn внутри одной транзакции БД:
//  1. Открывает транзакцию через db.BeginTx(ctx, nil).
//  2. Устанавливает транзакционно-локальные app.actor и app.ip из actor.
//  3. Вызывает fn с TxSession.
//  4. При возврате fn == nil фиксирует транзакцию (Commit).
//
// Автоматический откат (Rollback) выполняется, если установка параметров
// сессии или fn вернули ошибку, а также при панике в fn (включая паники
// legacy-хелперов Fail, Require и Check). При панике транзакция откатывается,
// а исходное значение паники пробрасывается дальше без изменений.
//
// Все возвращаемые ошибки (начала, установки параметров, колбэка, фиксации)
// нормализуются через ToProblem в Problem с безопасным сообщением для клиента;
// исходная причина доступна через errors.Is/errors.As. Если колбэк вернул
// ошибку и откат тоже завершился ошибкой, возвращается errors.Join обеих
// нормализованных ошибок, при этом приоритет HTTP-статуса сохраняется за
// ошибкой колбэка. Если Commit вернул ошибку, транзакция считается уже
// завершённой (как в database/sql) и повторный Rollback не вызывается.
func InTx[T Tx](ctx context.Context, db Beginner[T], actor Actor, fn func(*TxSession) error) (err error) {
	if fn == nil {
		return Problem{Code: 500, Msg: ErrMsgInternal, Err: errors.New("core: InTx: nil callback")}
	}
	ctx = nonNilContext(ctx)
	raw, beginErr := db.BeginTx(ctx, nil)
	if beginErr != nil {
		return ToProblem(beginErr)
	}
	finished := false
	defer func() {
		if x := recover(); x != nil {
			_ = raw.Rollback()
			panic(x)
		}
		if err != nil && !finished {
			if rbErr := raw.Rollback(); rbErr != nil {
				err = errors.Join(err, ToProblem(rbErr))
			}
		}
	}()

	if _, execErr := raw.ExecContext(ctx, setActorSQL, actor.Login, actor.IP); execErr != nil {
		return ToProblem(execErr)
	}
	if fnErr := fn(&TxSession{tx: raw, actor: actor}); fnErr != nil {
		return ToProblem(fnErr)
	}
	finished = true
	if commitErr := raw.Commit(); commitErr != nil {
		return ToProblem(commitErr)
	}
	return nil
}

// nonNilContext заменяет nil-контекст на context.Background().
func nonNilContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}
