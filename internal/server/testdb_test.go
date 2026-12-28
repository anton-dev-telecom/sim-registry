package server

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/anton-dev-telecom/sim-registry/internal/core"
)

// stubCall записывает SQL-запрос и позиционные аргументы, полученные стабом БД.
type stubCall struct {
	query string
	args  []any
}

// fakeSQLError — тестовая ошибка с кодом SQLSTATE PostgreSQL.
type fakeSQLError struct {
	state string
}

// Error возвращает текст тестовой ошибки БД.
func (e *fakeSQLError) Error() string { return "sqlstate " + e.state }

// SQLState возвращает пятисимвольный код SQLSTATE.
func (e *fakeSQLError) SQLState() string { return e.state }

// stubDBConfig настраивает ответы и счётчики тестового драйвера database/sql.
type stubDBConfig struct {
	pingErr          error
	queryErr         error
	queryErrByMatch  map[string]error
	queryRows        [][]driver.Value
	queryRowsByMatch map[string][][]driver.Value
	execErr          error
	execRowsByMatch  map[string]int64
	execErrByMatch   map[string]error
	beginErr         error
	previewRows      map[string]string
	txPreviewBackup  map[string]string
	mu               sync.Mutex
	queries          []stubCall
	execs            []stubCall
	rollbacks        atomic.Int64
	commits          atomic.Int64
}

// recordQuery сохраняет вызов QueryContext в потокобезопасном журнале.
func (c *stubDBConfig) recordQuery(query string, args []driver.NamedValue) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.queries = append(c.queries, stubCall{query: query, args: positionalArgs(args)})
}

// recordExec сохраняет вызов ExecContext в потокобезопасном журнале.
func (c *stubDBConfig) recordExec(query string, args []driver.NamedValue) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.execs = append(c.execs, stubCall{query: query, args: positionalArgs(args)})
}

// recordedQueries возвращает копию журнала запросов QueryContext.
func (c *stubDBConfig) recordedQueries() []stubCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]stubCall(nil), c.queries...)
}

// recordedExecs возвращает копию журнала запросов ExecContext.
func (c *stubDBConfig) recordedExecs() []stubCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]stubCall(nil), c.execs...)
}

// applyPreviewExec обновляет тестовую модель таблицы previews при успешном
// DELETE или INSERT, чтобы проверять сохранение прежнего предпросмотра.
func (c *stubDBConfig) applyPreviewExec(query string, args []driver.NamedValue) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.previewRows == nil {
		return
	}
	switch {
	case strings.HasPrefix(query, "DELETE FROM previews"):
		if len(args) >= 2 {
			if owner, ok := args[1].Value.(string); ok {
				delete(c.previewRows, owner)
			}
		} else if len(args) > 0 {
			if owner, ok := args[0].Value.(string); ok {
				delete(c.previewRows, owner)
			}
		}
	case strings.HasPrefix(query, "INSERT INTO previews"):
		if len(args) >= 3 {
			owner, okOwner := args[1].Value.(string)
			payload, okPayload := args[2].Value.(string)
			if okOwner && okPayload {
				c.previewRows[owner] = payload
			}
		}
	}
}

// beginPreviewTx сохраняет копию тестовой таблицы previews для возможного отката.
func (c *stubDBConfig) beginPreviewTx() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.previewRows == nil {
		return
	}
	c.txPreviewBackup = make(map[string]string, len(c.previewRows))
	for owner, payload := range c.previewRows {
		c.txPreviewBackup[owner] = payload
	}
}

// finishPreviewTx восстанавливает тестовую таблицу previews при откате.
func (c *stubDBConfig) finishPreviewTx(restore bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.previewRows == nil {
		return
	}
	if restore && c.txPreviewBackup != nil {
		c.previewRows = c.txPreviewBackup
	}
	c.txPreviewBackup = nil
}

// previewPayload возвращает сохранённый тестовый предпросмотр владельца owner.
func (c *stubDBConfig) previewPayload(owner string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	payload, ok := c.previewRows[owner]
	return payload, ok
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
	c.cfg.beginPreviewTx()
	return &stubTx{cfg: c.cfg}, nil
}

// Ping возвращает настроенную ошибку проверки доступности БД.
func (c *stubConn) Ping(_ context.Context) error { return c.cfg.pingErr }

// QueryContext записывает запрос и возвращает настроенные строки или ошибку запроса.
func (c *stubConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.cfg.recordQuery(query, args)
	for match, err := range c.cfg.queryErrByMatch {
		if strings.Contains(query, match) {
			return nil, err
		}
	}
	if c.cfg.queryErr != nil {
		return nil, c.cfg.queryErr
	}
	rows := c.cfg.queryRows
	for match, matchedRows := range c.cfg.queryRowsByMatch {
		if strings.Contains(query, match) {
			rows = matchedRows
			break
		}
	}
	if c.cfg.previewRows != nil && strings.Contains(query, "SELECT payload FROM previews WHERE id=$1 AND owner_hash=$2") && len(args) >= 2 {
		id, _ := args[0].Value.(string)
		owner, _ := args[1].Value.(string)
		rows = nil
		c.cfg.mu.Lock()
		payload, ok := c.cfg.previewRows[owner]
		c.cfg.mu.Unlock()
		if ok && strings.Contains(payload, `"ID":"`+id+`"`) {
			rows = [][]driver.Value{{payload}}
		}
	}
	return &stubRows{rows: rows}, nil
}

// ExecContext записывает запрос и возвращает настроенную ошибку или результат
// с заданным для совпадающего запроса (либо равным одному) числом затронутых строк.
func (c *stubConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.cfg.recordExec(query, args)
	for match, err := range c.cfg.execErrByMatch {
		if strings.Contains(query, match) {
			return nil, err
		}
	}
	if c.cfg.execErr != nil {
		return nil, c.cfg.execErr
	}
	c.cfg.applyPreviewExec(query, args)
	for match, n := range c.cfg.execRowsByMatch {
		if strings.Contains(query, match) {
			return driver.RowsAffected(n), nil
		}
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

// Commit увеличивает счётчик фиксаций транзакции и фиксирует модель previews.
func (tx *stubTx) Commit() error {
	tx.cfg.commits.Add(1)
	tx.cfg.finishPreviewTx(false)
	return nil
}

// Rollback увеличивает счётчик откатов транзакции и восстанавливает модель previews.
func (tx *stubTx) Rollback() error {
	tx.cfg.rollbacks.Add(1)
	tx.cfg.finishPreviewTx(true)
	return nil
}

// stubRows — тестовый набор строк для запросов сеанса и входа.
type stubRows struct {
	rows [][]driver.Value
	pos  int
}

// Columns возвращает имена колонок по числу колонок первой строки (по умолчанию
// пять колонок выборки сеанса auth.LoadActor).
func (r *stubRows) Columns() []string {
	n := 5
	if len(r.rows) > 0 && len(r.rows[0]) > 0 {
		n = len(r.rows[0])
	}
	cols := make([]string, n)
	for i := range cols {
		cols[i] = fmt.Sprintf("col%d", i)
	}
	return cols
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

// positionalArgs извлекает значения аргументов из NamedValue в порядке следования.
func positionalArgs(args []driver.NamedValue) []any {
	out := make([]any, len(args))
	for i, a := range args {
		out[i] = a.Value
	}
	return out
}

// openStubDB регистрирует тестовый драйвер (один раз на процесс), открывает
// *sql.DB с конфигурацией cfg и закрывает его в конце теста.
func openStubDB(t *testing.T, cfg *stubDBConfig) *sql.DB {
	t.Helper()
	stubDriverOnce.Do(func() { sql.Register("server_stub", stubDriver{}) })
	dsn := fmt.Sprintf("stub-%d", stubDSNSeq.Add(1))
	stubConfigs.Store(dsn, cfg)
	db, err := sql.Open("server_stub", dsn)
	if err != nil {
		stubConfigs.Delete(dsn)
		t.Fatalf("open stub db: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
		stubConfigs.Delete(dsn)
	})
	return db
}

// useStubDB открывает *sql.DB с конфигурацией cfg и подменяет core.DB до
// конца теста.
func useStubDB(t *testing.T, cfg *stubDBConfig) *sql.DB {
	t.Helper()
	db := openStubDB(t, cfg)
	prev := core.DB
	core.DB = db
	t.Cleanup(func() { core.DB = prev })
	return db
}

// withoutGlobalDB сохраняет прежний core.DB, обнуляет его до конца теста и
// возвращает его в cleanup.
func withoutGlobalDB(t *testing.T) {
	t.Helper()
	prev := core.DB
	core.DB = nil
	t.Cleanup(func() { core.DB = prev })
}
