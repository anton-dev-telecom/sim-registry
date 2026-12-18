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

// Excel sometimes exports decimal octets padded with zeros. Keep malformed
// values intact for the same strict validation used by the manual form.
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
func Allowed(q *core.Req, a Row, old *Row) bool {
	if q.Dept != "" && a[11] != q.Dept {
		return false
	}
	if old == nil {
		return q.Can("create") && (a[10] != "Архив" || q.Can("archive"))
	}
	return q.Can("edit") && (old[2] == a[2] || q.Can("icc")) && (old[10] == a[10] || (old[10] != "Архив" && a[10] != "Архив") || q.Can("archive"))
}
func Action(q *core.Req, action, batch string) {
	_, e := q.Tx.Exec("SELECT set_config('app.action',$1,true),set_config('app.batch',$2,true)", action, batch)
	core.Check(e)
}

// Apply all changes in one transaction. Optimistic checks include every row.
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
func existing(q *core.Req, c Card) Row {
	var a []string
	e := q.Tx.QueryRow("SELECT vals FROM phone_numbers WHERE id=$1 AND version=$2 AND NOT removed AND ($3='' OR dept=$3)", c.ID, c.Version, q.Dept).Scan(pq.Array(&a))
	if e != nil {
		panic(core.Problem{Code: 409, Msg: "Карточка изменилась или недоступна. Обновите список."})
	}
	return Row(a)
}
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

func like(s string) string {
	return strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(s)
}
func column(j int) string {
	if j < 0 || j >= len(cols) {
		core.Fail("Неизвестный столбец")
	}
	return cols[j]
}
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
func AuditList(q *core.Req) {
	core.Require(q.Can("audit"))
	p, _ := strconv.Atoi(q.R.URL.Query().Get("page"))
	if p < 0 {
		p = 0
	}
	q.Send(core.Query("SELECT id,at,actor,ip,action,detail,previous,current_vals,batch FROM (SELECT id,at,actor,ip,action,detail,dept,CASE WHEN $1='' OR previous[12]=$1 THEN previous END AS previous,current_vals,batch FROM audit_log) scoped WHERE ($1='' OR dept=$1) AND ($2='%%' OR concat_ws(' ',actor,ip,action,detail,previous,current_vals) ILIKE $2) ORDER BY id DESC LIMIT 51 OFFSET $3", q.Dept, "%"+like(q.R.URL.Query().Get("q"))+"%", p*50))
}
func Values(q *core.Req) {
	j, e := strconv.Atoi(q.R.URL.Query().Get("col"))
	if e != nil {
		core.Fail("Нужен столбец")
	}
	c := column(j)
	q.Send(core.Query("SELECT DISTINCT coalesce("+c+",'') AS v FROM phone_numbers WHERE NOT removed AND ($1='' OR dept=$1) AND coalesce("+c+",'') ILIKE $2 ORDER BY 1 LIMIT 200", q.Dept, "%"+like(q.R.URL.Query().Get("q"))+"%"))
}
