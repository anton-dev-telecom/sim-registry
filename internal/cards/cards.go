package cards

import (
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"github.com/lib/pq"

	"registry3/internal/core"
)

var Fields = []string{"Назначение", "№ телефона", "ICC", "IP", "Оператор", "Тариф", "Место установки", "Документооборот", "Примечание", "ПЭУ", "Статус", "Подразделение", "Устройство"}
var cols = []string{"purpose", "phone", "icc", "ip", "carrier", "tariff", "place", "paperwork", "note", "peu", "status", "dept", "device"}
var directories = map[int]string{4: "operators", 5: "tariffs", 6: "locations", 11: "departments", 12: "devices"}

type Row [13]string
type Card struct {
	ID, Version int64
	V           Row
}

var digits = regexp.MustCompile(`^[0-9]{10}$`)

// ImportIPv4 strips leading zeros from decimal octets exported by Excel (for
// example, "010.000.008.009" becomes "10.0.8.9"). Malformed or non-IPv4 values
// are returned unchanged so validate applies the same strict rules as the
// manual form.
func ImportIPv4(raw string) string {
	parts := strings.SplitN(raw, ".", 5)
	if len(parts) != 4 {
		return raw
	}
	for i, part := range parts {
		if part == "" {
			return raw
		}
		parts[i] = strings.TrimLeft(part, "0")
		if parts[i] == "" {
			parts[i] = "0"
		}
	}
	ip := strings.Join(parts, ".")
	if addr, err := netip.ParseAddr(ip); err != nil || !addr.Is4() {
		return raw
	}
	return ip
}

// validate checks that the phone is exactly 10 digits and the optional IP is a
// strict IPv4 address without leading zeros. Returns a Russian error message
// or "" when valid.
func validate(a Row) string {
	var issues []string
	if !digits.MatchString(a[1]) {
		issues = append(issues, "Телефон должен содержать ровно 10 цифр без кода страны, пробелов и знаков")
	}
	if a[3] != "" {
		if ip, err := netip.ParseAddr(a[3]); err != nil || !ip.Is4() {
			issues = append(issues, "Укажите IPv4 из четырёх чисел от 0 до 255 без ведущих нулей, например 10.0.0.1, или оставьте IP пустым")
		}
	}
	return strings.Join(issues, ". ")
}

// Clean normalizes a card row in place: trims whitespace (except phone and IP),
// enforces a 16000-character field limit, defaults an empty status to "Активна",
// checks allowed statuses and ICC length (<= 200), and validates phone/IP.
// Returns a user-facing error message or "" when valid.
func Clean(a *Row) string {
	for j := range a {
		if j != 1 && j != 3 {
			a[j] = strings.TrimSpace(a[j])
		}
		if len(a[j]) > 16000 {
			return "Слишком длинное значение"
		}
	}
	if a[10] == "" {
		a[10] = "Активна"
	}
	switch a[10] {
	case "Активна", "Блокировка", "Резерв", "Архив":
	default:
		return "Проверьте статус"
	}
	if len(a[2]) > 200 {
		return "Слишком длинный ICC"
	}
	return validate(*a)
}

// Allowed checks row-level permissions: department-scoped actors may only
// access their own department; creating requires "create" (plus "archive" for
// archived cards); editing requires "edit", "icc" when ICC changes, and
// "archive" when moving to or from "Архив".
func Allowed(q *core.Req, a Row, old *Row) bool {
	if q.Dept != "" && a[11] != q.Dept {
		return false
	}
	if old == nil {
		return q.Can("create") && (a[10] != "Архив" || q.Can("archive"))
	}
	return q.Can("edit") && (old[2] == a[2] || q.Can("icc")) && (old[10] == a[10] || (old[10] != "Архив" && a[10] != "Архив") || q.Can("archive"))
}

// Action sets transaction-local app.action and app.batch on q.Tx so database
// audit triggers record the operation type and import batch. Panics on error.
func Action(q *core.Req, action, batch string) {
	_, e := q.Tx.Exec("SELECT set_config('app.action',$1,true),set_config('app.batch',$2,true)", action, batch)
	core.Check(e)
}

// Write applies all card inserts (ID == 0) and optimistic-concurrency updates
// in the caller's transaction q.Tx. It records audit context via Action,
// stages rows in a temporary table, upserts referenced catalog and physical_sims
// values, and updates only non-removed rows matching ID, version, and
// department scope. Panics with 409 if any row changed concurrently, or via
// core.Check on database errors.
func Write(q *core.Req, cards []Card, action, batch string) {
	Action(q, action, batch)
	_, e := q.Tx.Exec("CREATE TEMP TABLE pending ON COMMIT DROP AS SELECT * FROM jsonb_to_recordset($1::jsonb) AS x(\"ID\" bigint,\"Version\" bigint,\"V\" text[])", core.JSONStr(cards))
	core.Check(e)
	for _, i := range []int{4, 5, 6, 11, 12, 2} {
		table := directories[i]
		if i == 2 {
			table = "physical_sims"
		}
		_, e = q.Tx.Exec(fmt.Sprintf(`INSERT INTO %s SELECT DISTINCT "V"[%d] FROM pending WHERE "V"[%d]<>'' ORDER BY 1 ON CONFLICT DO NOTHING`, table, i+1, i+1))
		core.Check(e)
	}
	var values, sets []string
	for j, col := range cols {
		v := fmt.Sprintf(`p."V"[%d]`, j+1)
		if j == 2 {
			v = "nullif(" + v + ",'')"
		}
		values = append(values, v)
		sets = append(sets, col+"="+v)
	}
	r, e := q.Tx.Exec(`UPDATE phone_numbers n SET version=n.version+1,`+strings.Join(sets, ",")+` FROM pending p WHERE n.id=p."ID" AND n.version=p."Version" AND NOT n.removed AND ($1='' OR n.dept=$1)`, q.Dept)
	core.Check(e)
	n, _ := r.RowsAffected()
	r, e = q.Tx.Exec("INSERT INTO phone_numbers(" + strings.Join(cols, ",") + ") SELECT " + strings.Join(values, ",") + ` FROM pending p WHERE p."ID"=0`)
	core.Check(e)
	k, _ := r.RowsAffected()
	if int(n+k) != len(cards) {
		panic(core.Problem{Code: 409, Msg: "Карточки изменились. Обновите список, изменения не сохранены."})
	}
}

// existing loads the current values of c within q.Tx, requiring a non-removed
// row with matching version and department scope. Panics with 409 when the
// card is missing or was concurrently modified.
func existing(q *core.Req, c Card) Row {
	var a []string
	e := q.Tx.QueryRow("SELECT vals FROM phone_numbers WHERE id=$1 AND version=$2 AND NOT removed AND ($3='' OR dept=$3)", c.ID, c.Version, q.Dept).Scan(pq.Array(&a))
	if e != nil {
		panic(core.Problem{Code: 409, Msg: "Карточка изменилась или недоступна. Обновите список."})
	}
	return Row(a)
}

// Save handles POST /api/cards (create, ID must be 0) and PUT /api/cards
// (optimistic update). It cleans and validates the card, checks Allowed, and
// commits the write in a transaction before responding with {}.
func Save(q *core.Req) {
	var c Card
	q.Body(&c)
	q.Begin()
	var old *Row
	act := "Добавление"
	if q.R.Method == "PUT" {
		v := existing(q, c)
		old = &v
		act = "Изменение"
	} else {
		core.Require(c.ID == 0)
	}
	if msg := Clean(&c.V); msg != "" {
		core.Fail(msg)
	}
	core.Require(Allowed(q, c.V, old))
	Write(q, []Card{c}, act, "")
	q.Commit()
	q.Send(core.M{})
}

// Bulk handles POST /api/bulk: requires the "edit" right, updates one field
// (other than phone or ICC) on 1..500 cards after checking each row's version
// and permissions inside a transaction, and commits with action
// "Массовое изменение".
func Bulk(q *core.Req) {
	var a struct {
		Cards []Card
		Field int
		Value string
	}
	q.Body(&a)
	core.Require(q.Can("edit"))
	if a.Field < 0 || a.Field >= len(cols) || a.Field == 1 || a.Field == 2 || len(a.Cards) == 0 || len(a.Cards) > 500 {
		core.Fail("Выберите от 1 до 500 строк и допустимое поле")
	}
	q.Begin()
	for i, c := range a.Cards {
		v := existing(q, c)
		c.V = v
		c.V[a.Field] = a.Value
		if msg := Clean(&c.V); msg != "" {
			core.Fail(msg)
		}
		core.Require(Allowed(q, c.V, &v))
		a.Cards[i] = c
	}
	Write(q, a.Cards, "Массовое изменение", "")
	q.Commit()
	q.Send(core.M{})
}

type Filter struct {
	Col       int
	Op, Value string
	Values    []string
}
type Order struct {
	Col  int
	Desc bool
}
type Search struct {
	Text       string
	Filters    []Filter
	Sort       []Order
	Page, Size int
}

// like escapes backslashes, percent signs, and underscores for SQL LIKE/ILIKE.
func like(s string) string {
	return strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(s)
}

// column maps a card field index to its database column name, panicking with
// a 400 Problem ("Неизвестный столбец") for out-of-range indices.
func column(j int) string {
	if j < 0 || j >= len(cols) {
		core.Fail("Неизвестный столбец")
	}
	return cols[j]
}

// criteria builds the parameterized WHERE and ORDER BY clauses (plus args) for
// Search within the actor's department scope. It excludes removed rows, limits
// filters to 25 and sort keys to 13, sorts IPs numerically via inet, and always
// appends id DESC. Panics with 400 on unknown columns, unknown operators, or
// too many conditions.
func criteria(q *core.Req, s Search) (string, string, []any) {
	var where = []string{"NOT removed"}
	var args []any
	arg := func(v any) string { args = append(args, v); return "$" + strconv.Itoa(len(args)) }
	if q.Dept != "" {
		where = append(where, "dept="+arg(q.Dept))
	}
	if t := strings.TrimSpace(s.Text); t != "" {
		where = append(where, "sim_search(vals) LIKE lower("+arg("%"+like(t)+"%")+")")
	}
	if len(s.Filters) > 25 || len(s.Sort) > 13 {
		core.Fail("Слишком много условий")
	}
	for _, f := range s.Filters {
		c := column(f.Col)
		if f.Col == 2 {
			c = "coalesce(icc,'')"
		}
		var x string
		switch f.Op {
		case "empty":
			x = c + "=''"
		case "filled":
			x = c + "<>''"
		case "list":
			x = c + "=ANY(" + arg(pq.Array(f.Values)) + "::text[])"
		case "eq", "neq":
			x = "lower(" + c + ")=lower(" + arg(f.Value) + ")"
			if f.Op == "neq" {
				x = "NOT (" + x + ")"
			}
		case "contains", "not", "start", "end":
			t := like(f.Value)
			if f.Op != "start" {
				t = "%" + t
			}
			if f.Op != "end" {
				t += "%"
			}
			x = c + " ILIKE " + arg(t)
			if f.Op == "not" {
				x = "NOT (" + x + ")"
			}
		default:
			core.Fail("Неизвестный фильтр")
		}
		where = append(where, x)
	}
	order := []string{}
	for _, o := range s.Sort {
		c := "lower(nullif(" + column(o.Col) + ",''))"
		if o.Col == 3 {
			c = "nullif(ip,'')::inet"
		}
		if o.Desc {
			c += " DESC"
		}
		order = append(order, c+" NULLS LAST")
	}
	order = append(order, "id DESC")
	return strings.Join(where, " AND "), strings.Join(order, ","), args
}

// List handles POST /api/query (export=false) and POST /api/export
// (export=true). It normalizes pagination (default 50, max 200 per page), runs
// criteria, and returns {items, total} JSON or, for export (requires "export"
// right, capped at 100 000 rows and audited), streams an XLSX workbook.
func List(q *core.Req, export bool) {
	var s Search
	q.Body(&s)
	if export {
		core.Require(q.Can("export"))
	}
	if s.Size < 1 || s.Size > 200 {
		s.Size = 50
	}
	if s.Page < 0 || s.Page > 200000 {
		s.Page = 0
	}
	w, o, args := criteria(q, s)
	stmt := " FROM phone_numbers WHERE " + w
	var total int
	core.Check(core.DB.QueryRowContext(q.R.Context(), "SELECT count(*)"+stmt, args...).Scan(&total))
	limit := fmt.Sprintf(" LIMIT %d OFFSET %d", s.Size, s.Page*s.Size)
	if export {
		if total > 100000 {
			core.Fail("Уточните фильтр до 100 000 строк")
		}
		limit = " LIMIT 100000"
	}
	rows, e := core.DB.QueryContext(q.R.Context(), "SELECT id,version,vals"+stmt+" ORDER BY "+o+limit, args...)
	core.Check(e)
	defer rows.Close()
	items := []Card{}
	for rows.Next() {
		var c Card
		var a []string
		core.Check(rows.Scan(&c.ID, &c.Version, pq.Array(&a)))
		c.V = Row(a)
		items = append(items, c)
	}
	core.Check(rows.Err())
	if export {
		q.Audit("Экспорт Excel", fmt.Sprint(len(items)))
		Excel(q, "SIM", items, nil)
		return
	}
	q.Send(core.M{"items": items, "total": total})
}

// Summary handles GET /api/summary: returns up to 8 top values each for
// status, carrier, and tariff within the actor's department scope, plus the 6
// latest audit events when the actor holds the "audit" right.
func Summary(q *core.Req) {
	s := " FROM phone_numbers WHERE NOT removed AND ($1='' OR dept=$1)"
	g := func(col string) []core.M {
		return core.Query("SELECT "+col+" AS label,count(*) AS n"+s+" GROUP BY 1 ORDER BY 2 DESC,1 LIMIT 8", q.Dept)
	}
	m := core.M{"status": g("status"), "carriers": g("carrier"), "tariffs": g("tariff")}
	if q.Can("audit") {
		m["events"] = core.Query("SELECT at,actor,action,detail FROM audit_log WHERE ($1='' OR dept=$1) ORDER BY id DESC LIMIT 6", q.Dept)
	}
	q.Send(m)
}

// Catalog handles GET /api/catalog (distinct catalog values visible in the
// actor's department scope) and global-only ("catalog" right) POST/DELETE
// mutations of catalog entries, which run in a transaction with an audit entry.
func Catalog(q *core.Req) {
	if q.R.Method == "GET" {
		m := core.M{}
		for i, t := range directories {
			s := "SELECT name FROM " + t + " WHERE name<>'' ORDER BY 1"
			if q.Dept != "" {
				m[strconv.Itoa(i)] = core.Query("SELECT DISTINCT "+cols[i]+" AS name FROM phone_numbers WHERE dept=$1 AND NOT removed AND "+cols[i]+"<>'' ORDER BY 1", q.Dept)
			} else {
				m[strconv.Itoa(i)] = core.Query(s)
			}
		}
		q.Send(m)
		return
	}
	q.Global("catalog")
	var a struct {
		Col  int
		Name string
	}
	q.Body(&a)
	a.Name = strings.TrimSpace(a.Name)
	t := directories[a.Col]
	if t == "" || a.Name == "" {
		core.Fail("Проверьте название")
	}
	q.Begin()
	s := "INSERT INTO " + t + " VALUES($1)"
	if q.R.Method == "DELETE" {
		s = "DELETE FROM " + t + " WHERE name=$1"
	}
	_, e := q.Tx.Exec(s, a.Name)
	core.Check(e)
	q.Audit("Справочник", q.R.Method+" "+Fields[a.Col]+" · "+a.Name)
	q.Commit()
	q.Send(core.M{})
}

// History handles GET /api/history?id=...: verifies the card exists in the
// actor's department scope, and returns SIM assignment history plus, for
// actors with the "audit" right, audit events (previous values hidden when
// outside the department scope).
func History(q *core.Req) {
	id, e := strconv.ParseInt(q.R.URL.Query().Get("id"), 10, 64)
	if e != nil {
		core.Fail("Выберите номер")
	}
	var ok bool
	core.Check(core.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM phone_numbers WHERE id=$1 AND NOT removed AND ($2='' OR dept=$2))", id, q.Dept).Scan(&ok))
	core.Require(ok)
	m := core.M{"assignments": core.Query("SELECT phone,icc,assigned,released,actor FROM sim_assignments WHERE number_id=$1 AND ($2='' OR dept=$2) ORDER BY id DESC", id, q.Dept)}
	if q.Can("audit") {
		m["events"] = core.Query("SELECT at,actor,action,CASE WHEN $2='' OR previous[12]=$2 THEN previous END AS previous,current_vals FROM audit_log WHERE number_id=$1 AND ($2='' OR dept=$2) ORDER BY id DESC", id, q.Dept)
	}
	q.Send(m)
}

// AuditList handles GET /api/audit (requires "audit" right): returns up to 51
// audit entries for the actor's department scope, optionally filtered by
// substring q, with out-of-scope previous values masked.
func AuditList(q *core.Req) {
	core.Require(q.Can("audit"))
	p, _ := strconv.Atoi(q.R.URL.Query().Get("page"))
	if p < 0 {
		p = 0
	}
	q.Send(core.Query("SELECT id,at,actor,ip,action,detail,previous,current_vals,batch FROM (SELECT id,at,actor,ip,action,detail,dept,CASE WHEN $1='' OR previous[12]=$1 THEN previous END AS previous,current_vals,batch FROM audit_log) scoped WHERE ($1='' OR dept=$1) AND ($2='%%' OR concat_ws(' ',actor,ip,action,detail,previous,current_vals) ILIKE $2) ORDER BY id DESC LIMIT 51 OFFSET $3", q.Dept, "%"+like(q.R.URL.Query().Get("q"))+"%", p*50))
}

// Values handles GET /api/values?col=...&q=...: returns up to 200 distinct
// values of card column col within the actor's department scope matching q
// case-insensitively.
func Values(q *core.Req) {
	j, e := strconv.Atoi(q.R.URL.Query().Get("col"))
	if e != nil {
		core.Fail("Нужен столбец")
	}
	c := column(j)
	q.Send(core.Query("SELECT DISTINCT coalesce("+c+",'') AS v FROM phone_numbers WHERE NOT removed AND ($1='' OR dept=$1) AND coalesce("+c+",'') ILIKE $2 ORDER BY 1 LIMIT 200", q.Dept, "%"+like(q.R.URL.Query().Get("q"))+"%"))
}
