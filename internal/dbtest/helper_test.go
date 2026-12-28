package dbtest

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"database/sql"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lib/pq"
	"github.com/pressly/goose/v3"
	"github.com/xuri/excelize/v2"

	"github.com/anton-dev-telecom/sim-registry/internal/cards"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
)

const allColumnsMapping = "[0,1,2,3,4,5,6,7,8,9,10,11,12]"

// openTestDB создаёт отдельную схему для теста, подключается с search_path
// <схема>,public, применяет миграции Goose и удаляет схему в t.Cleanup.
func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("SIM_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SIM_TEST_DATABASE_URL не задан")
	}
	ctx := context.Background()
	base, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("sql.Open base: %v", err)
	}
	t.Cleanup(func() { base.Close() })
	if err := base.PingContext(ctx); err != nil {
		t.Fatalf("ping test database: %v", err)
	}
	var hasTrgm bool
	if err := base.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pg_extension WHERE extname='pg_trgm')").Scan(&hasTrgm); err != nil {
		t.Fatalf("check pg_trgm: %v", err)
	}
	if !hasTrgm {
		t.Fatal("тестовая база должна содержать расширение pg_trgm")
	}

	schema := newSchemaName(t)
	quoted := pq.QuoteIdentifier(schema)
	if _, err := base.ExecContext(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatalf("create schema %s: %v", schema, err)
	}
	t.Cleanup(func() {
		if _, err := base.ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+quoted+" CASCADE"); err != nil {
			t.Errorf("drop schema %s: %v", schema, err)
		}
	})

	searchDSN, err := withSearchPath(dsn, schema)
	if err != nil {
		t.Fatalf("build search_path DSN: %v", err)
	}
	db, err := sql.Open("postgres", searchDSN)
	if err != nil {
		t.Fatalf("sql.Open test schema: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("ping test schema: %v", err)
	}
	var current string
	if err := db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&current); err != nil {
		t.Fatalf("read current_schema: %v", err)
	}
	if current != schema {
		t.Fatalf("current_schema = %q, want %q", current, schema)
	}

	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS(filepath.Join("..", "..", "migrations")))
	if err != nil {
		t.Fatalf("goose provider: %v", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("goose up: %v", err)
	}
	return db
}

// newSchemaName возвращает уникальное имя схемы для одного теста.
func newSchemaName(t *testing.T) string {
	t.Helper()
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	return "dbtest_" + hex.EncodeToString(b)
}

// withSearchPath добавляет search_path=<схема>,public к URL или строке подключения.
func withSearchPath(dsn, schema string) (string, error) {
	value := schema + ",public"
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			return "", err
		}
		q := u.Query()
		q.Set("search_path", value)
		u.RawQuery = q.Encode()
		return u.String(), nil
	}
	return dsn + " search_path=" + value, nil
}

// testActor возвращает глобального администратора для доменных сервисов.
func testActor() core.Actor {
	return core.Actor{Login: "admin", IP: "127.0.0.1", Rights: []string{"*"}}
}

// testRow возвращает корректную строку карточки с заданными телефоном и ICC.
func testRow(phone, icc string) cards.Row {
	return cards.Row{
		"Связь", phone, icc, "10.0.0.1",
		"МТС", "Модем", "Офис", "", "Примечание", "", "Активна", "Запад", "Трекер",
	}
}

// requireProblem проверяет, что err является core.Problem с ожидаемыми кодом и
// сообщением.
func requireProblem(t *testing.T, err error, code int, msg string) {
	t.Helper()
	var p core.Problem
	if !errors.As(err, &p) {
		t.Fatalf("err = %v (%T), want core.Problem", err, err)
	}
	if p.Code != code || p.Msg != msg {
		t.Fatalf("Problem = %#v, want code=%d msg=%q", p, code, msg)
	}
}

// cardByPhone загружает активную карточку по номеру телефона.
func cardByPhone(t *testing.T, db *sql.DB, phone string) (cards.Card, bool) {
	t.Helper()
	var c cards.Card
	var vals []string
	err := db.QueryRowContext(context.Background(), "SELECT id,version,vals FROM phone_numbers WHERE phone=$1 AND NOT removed", phone).Scan(&c.ID, &c.Version, pq.Array(&vals))
	if errors.Is(err, sql.ErrNoRows) {
		return cards.Card{}, false
	}
	if err != nil {
		t.Fatalf("load card %s: %v", phone, err)
	}
	c.V = cards.Row(vals)
	return c, true
}

// countRows выполняет запрос, возвращающий одну числовую величину.
func countRows(t *testing.T, db *sql.DB, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := db.QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return n
}

// buildXLSX формирует книгу XLSX в памяти с указанными строками на первом листе.
func buildXLSX(t *testing.T, rows [][]string) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	sw, err := f.NewStreamWriter("Sheet1")
	if err != nil {
		t.Fatalf("NewStreamWriter: %v", err)
	}
	for i, row := range rows {
		cells := make([]any, len(row))
		for j, s := range row {
			cells[j] = s
		}
		if err := sw.SetRow(fmt.Sprintf("A%d", i+1), cells); err != nil {
			t.Fatalf("SetRow %d: %v", i+1, err)
		}
	}
	if err := sw.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatalf("Write XLSX: %v", err)
	}
	return buf.Bytes()
}

// newTOTPSecret возвращает случайный base32-секрет из 20 байт.
func newTOTPSecret(t *testing.T) string {
	t.Helper()
	key := make([]byte, 20)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(key)
}

// totpCode вычисляет шестизначный TOTP-код для шага step.
func totpCode(t *testing.T, secret string, step int64) string {
	t.Helper()
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil || len(key) != 20 {
		t.Fatalf("invalid TOTP secret %q: %v", secret, err)
	}
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(step))
	mac := hmac.New(sha1.New, key)
	mac.Write(b[:])
	sum := mac.Sum(nil)
	n := binary.BigEndian.Uint32(sum[sum[len(sum)-1]&15:]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1000000)
}
