package server

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"testing"

	"registry3/internal/core"
)

// stubDBConfig настраивает ответы и счётчики тестового драйвера database/sql.
type stubDBConfig struct {
	pingErr   error
	queryErr  error
	queryRows [][]driver.Value
	execErr   error
	beginErr  error
	rollbacks atomic.Int64
	commits   atomic.Int64
}

var (
	stubDriverOnce sync.Once
	stubDSNSeq     atomic.Int64
	stubConfigs    sync.Map
)

// stubDriver — тестовая реализация driver.Driver, создающая соединения с
// конфигурацией, зарегистрированной под уникальным DSN.
type stubDriver struct{}

// Open возвращает соединение для DSN, зарегистрированного в stubConfigs.
func (stubDriver) Open(name string) (driver.Conn, error) {
	v, ok := stubConfigs.Load(name)
	if !ok {
		return nil, fmt.Errorf("unknown stub DSN %q", name)
	}
	return &stubConn{cfg: v.(*stubDBConfig)}, nil
}

// stubConn — тестовое соединение с поддержкой Ping, QueryContext, ExecContext и Begin.
type stubConn struct {
	cfg *stubDBConfig
}

// Prepare возвращает тестовый подготовленный запрос для данного соединения.
func (c *stubConn) Prepare(query string) (driver.Stmt, error) {
	return &stubStmt{conn: c, query: query}, nil
}

// Close закрывает тестовое соединение (без побочных эффектов).
func (c *stubConn) Close() error { return nil }

// Begin начинает тестовую транзакцию либо возвращает настроенную ошибку.
func (c *stubConn) Begin() (driver.Tx, error) {
	if c.cfg.beginErr != nil {
		return nil, c.cfg.beginErr
	}
	return &stubTx{cfg: c.cfg}, nil
}

// Ping возвращает настроенную ошибку проверки доступности БД.
func (c *stubConn) Ping(_ context.Context) error { return c.cfg.pingErr }

// QueryContext возвращает настроенные строки или ошибку запроса.
func (c *stubConn) QueryContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
	if c.cfg.queryErr != nil {
		return nil, c.cfg.queryErr
	}
	return &stubRows{rows: c.cfg.queryRows}, nil
}

// ExecContext возвращает настроенную ошибку или результат с одной затронутой строкой.
func (c *stubConn) ExecContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
	if c.cfg.execErr != nil {
		return nil, c.cfg.execErr
	}
	return driver.RowsAffected(1), nil
}

// stubStmt — тестовый подготовленный запрос, делегирующий вызовы соединению.
type stubStmt struct {
	conn  *stubConn
	query string
}

// Close закрывает подготовленный запрос (без побочных эффектов).
func (s *stubStmt) Close() error { return nil }

// NumInput возвращает -1, отключая проверку числа параметров драйвером.
func (s *stubStmt) NumInput() int { return -1 }

// Exec выполняет запрос через ExecContext соединения.
func (s *stubStmt) Exec(args []driver.Value) (driver.Result, error) {
	return s.conn.ExecContext(context.Background(), s.query, namedValues(args))
}

// Query выполняет запрос через QueryContext соединения.
func (s *stubStmt) Query(args []driver.Value) (driver.Rows, error) {
	return s.conn.QueryContext(context.Background(), s.query, namedValues(args))
}

// stubTx — тестовая транзакция, подсчитывающая фиксации и откаты.
type stubTx struct {
	cfg *stubDBConfig
}

// Commit увеличивает счётчик фиксаций транзакции.
func (tx *stubTx) Commit() error {
	tx.cfg.commits.Add(1)
	return nil
}

// Rollback увеличивает счётчик откатов транзакции.
func (tx *stubTx) Rollback() error {
	tx.cfg.rollbacks.Add(1)
	return nil
}

// stubRows — тестовый набор строк с пятью колонками (под запрос auth.Auth).
type stubRows struct {
	rows [][]driver.Value
	pos  int
}

// Columns возвращает имена пяти колонок выборки сеанса.
func (r *stubRows) Columns() []string {
	return []string{"login", "role", "dept", "rights", "otp"}
}

// Close закрывает набор строк (без побочных эффектов).
func (r *stubRows) Close() error { return nil }

// Next копирует очередную строку в dest либо возвращает io.EOF.
func (r *stubRows) Next(dest []driver.Value) error {
	if r.pos >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.pos])
	r.pos++
	return nil
}

// namedValues преобразует позиционные аргументы driver.Value в NamedValue.
func namedValues(args []driver.Value) []driver.NamedValue {
	out := make([]driver.NamedValue, len(args))
	for i, v := range args {
		out[i] = driver.NamedValue{Ordinal: i + 1, Value: v}
	}
	return out
}

// useStubDB регистрирует тестовый драйвер (один раз на процесс), открывает
// *sql.DB с конфигурацией cfg и подменяет core.DB до конца теста.
func useStubDB(t *testing.T, cfg *stubDBConfig) *sql.DB {
	t.Helper()
	stubDriverOnce.Do(func() { sql.Register("server_stub", stubDriver{}) })
	dsn := fmt.Sprintf("stub-%d", stubDSNSeq.Add(1))
	stubConfigs.Store(dsn, cfg)
	db, err := sql.Open("server_stub", dsn)
	if err != nil {
		stubConfigs.Delete(dsn)
		t.Fatalf("open stub db: %v", err)
	}
	prev := core.DB
	core.DB = db
	t.Cleanup(func() {
		core.DB = prev
		_ = db.Close()
		stubConfigs.Delete(dsn)
	})
	return db
}
