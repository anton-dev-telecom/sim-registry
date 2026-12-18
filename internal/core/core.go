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

func Fail(s string) { panic(Problem{400, s}) }

func Require(ok bool) {
	if !ok {
		panic(Problem{403, "Нет доступа к этой операции"})
	}
}

func Check(e error) {
	if e != nil {
		panic(e)
	}
}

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

func (q *Req) Body(v any) {
	if json.NewDecoder(q.R.Body).Decode(v) != nil {
		Fail("Неверный формат запроса")
	}
}

func (q *Req) Send(v any) {
	q.W.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(q.W).Encode(v)
}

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

func (q *Req) Commit() { Check(q.Tx.Commit()); q.Tx = nil }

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

func (q *Req) Can(s string) bool {
	for _, v := range q.Rights {
		if v == "*" || v == s {
			return true
		}
	}
	return false
}

func (q *Req) Global(s string) { Require(q.Dept == "" && q.Can(s)) }

func (q *Req) Token() string {
	c, e := q.R.Cookie("sim3")
	if e != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(c.Value)))
}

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

func Query(s string, args ...any) []M {
	return MapsFrom(DB.Query("SELECT row_to_json(z) FROM ("+s+") z", args...))
}
