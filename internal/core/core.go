package core

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"sync/atomic"
	"time"
)

var DB *sql.DB

type M = map[string]any

type Problem struct {
	Code int
	Msg  string
}

// Fail aborts the current operation by panicking with a 400 Problem carrying
// the user-facing message s.
func Fail(s string) { panic(Problem{400, s}) }

// Require panics with a 403 Problem ("Нет доступа к этой операции") when ok
// is false.
func Require(ok bool) {
	if !ok {
		panic(Problem{403, "Нет доступа к этой операции"})
	}
}

// Check panics with e if e is non-nil, delegating error mapping to the
// caller's recover handler (or terminating the process in CLI commands).
func Check(e error) {
	if e != nil {
		panic(e)
	}
}

// JSONStr marshals v to a JSON string and panics via Check on failure.
func JSONStr(v any) string { b, e := json.Marshal(v); Check(e); return string(b) }

var Calls, Failures atomic.Int64
var Opened = time.Now()

type Actor struct {
	Login, Role, Dept, IP string
	Rights                []string
	OTP                   bool
	Min                   int
}

type Req struct {
	W http.ResponseWriter
	R *http.Request
	Actor
	Tx *sql.Tx
}

// Body decodes the request JSON body into v. It panics with a 400 Problem
// ("Неверный формат запроса") if the body is not valid JSON for v.
func (q *Req) Body(v any) {
	if json.NewDecoder(q.R.Body).Decode(v) != nil {
		Fail("Неверный формат запроса")
	}
}

// Send writes v as a JSON response with Content-Type application/json.
// Encoding errors are ignored.
func (q *Req) Send(v any) {
	q.W.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(q.W).Encode(v)
}

// Begin starts a transaction on q.Tx using the request context (or
// context.Background when R is nil) and sets the transaction-local PostgreSQL
// settings app.actor and app.ip consumed by audit triggers. Panics on error;
// the transaction must later be committed with Commit or rolled back.
func (q *Req) Begin() {
	ctx := context.Background()
	if q.R != nil {
		ctx = q.R.Context()
	}
	t, e := DB.BeginTx(ctx, nil)
	Check(e)
	q.Tx = t
	_, e = t.Exec("SELECT set_config('app.actor',$1,true),set_config('app.ip',$2,true)", q.Login, q.IP)
	Check(e)
}

// Commit commits q.Tx and clears the field so deferred rollback handlers skip
// it. Panics via Check if the commit fails.
func (q *Req) Commit() { Check(q.Tx.Commit()); q.Tx = nil }

// Audit inserts a row into audit_log using q.Login, q.IP, and q.Dept. When a
// transaction is active on q.Tx the insert runs inside it; otherwise it runs
// directly on DB. Panics via Check on failure.
func (q *Req) Audit(action, detail string) {
	const stmt = "INSERT INTO audit_log(actor,ip,action,detail,dept) VALUES($1,$2,$3,$4,$5)"
	var x interface {
		Exec(string, ...any) (sql.Result, error)
	} = DB
	if q.Tx != nil {
		x = q.Tx
	}
	_, e := x.Exec(stmt, q.Login, q.IP, action, detail, q.Dept)
	Check(e)
}

// Can reports whether the actor holds the specific right s or the wildcard "*".
func (q *Req) Can(s string) bool {
	for _, v := range q.Rights {
		if v == "*" || v == s {
			return true
		}
	}
	return false
}

// Global requires the actor to be unscoped to a department (Dept == "") and to
// hold right s; otherwise it panics with a 403 Problem.
func (q *Req) Global(s string) { Require(q.Dept == "" && q.Can(s)) }

// Token returns the hex-encoded SHA-256 hash of the sim3 session cookie, or ""
// when the cookie is absent. Only the hash, never the raw token, is stored in
// the database.
func (q *Req) Token() string {
	c, e := q.R.Cookie("sim3")
	if e != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(c.Value)))
}

// MapsFrom checks e, closes rows, and decodes each row's single JSON column
// (produced by row_to_json) into a slice of maps. Panics on query, scan, or
// JSON decoding errors.
func MapsFrom(rows *sql.Rows, e error) []M {
	Check(e)
	defer rows.Close()
	list := []M{}
	for rows.Next() {
		var s []byte
		Check(rows.Scan(&s))
		var v M
		Check(json.Unmarshal(s, &v))
		list = append(list, v)
	}
	Check(rows.Err())
	return list
}

// Query executes s wrapped as SELECT row_to_json(z) FROM (<s>) z against DB
// and returns the decoded rows via MapsFrom. Panics on database errors.
func Query(s string, args ...any) []M {
	return MapsFrom(DB.Query("SELECT row_to_json(z) FROM ("+s+") z", args...))
}
