package main

import (
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"github.com/lib/pq"
)

var fields = []string{"Назначение", "№ телефона", "ICC", "IP", "Оператор", "Тариф", "Место установки", "Документооборот", "Примечание", "ПЭУ", "Статус", "Подразделение", "Устройство"}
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
func importIPv4(raw string) string {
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

func clean(a *Row) string {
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
func (q *Req) allowed(a Row, old *Row) bool {
	if q.Dept != "" && a[11] != q.Dept {
		return false
	}
	if old == nil {
		return q.can("create") && (a[10] != "Архив" || q.can("archive"))
	}
	return q.can("edit") && (old[2] == a[2] || q.can("icc")) && (old[10] == a[10] || (old[10] != "Архив" && a[10] != "Архив") || q.can("archive"))
}
func (q *Req) action(action, batch string) {
	_, e := q.tx.Exec("SELECT set_config('app.action',$1,true),set_config('app.batch',$2,true)", action, batch)
	check(e)
}

// Apply all changes in one transaction. Optimistic checks include every row.
func (q *Req) write(cards []Card, action, batch string) {
	q.action(action, batch)
	_, e := q.tx.Exec("CREATE TEMP TABLE pending ON COMMIT DROP AS SELECT * FROM jsonb_to_recordset($1::jsonb) AS x(\"ID\" bigint,\"Version\" bigint,\"V\" text[])", jsonStr(cards))
	check(e)
	for _, i := range []int{4, 5, 6, 11, 12, 2} {
		table := directories[i]
		if i == 2 {
			table = "physical_sims"
		}
		_, e = q.tx.Exec(fmt.Sprintf(`INSERT INTO %s SELECT DISTINCT "V"[%d] FROM pending WHERE "V"[%d]<>'' ORDER BY 1 ON CONFLICT DO NOTHING`, table, i+1, i+1))
		check(e)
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
	r, e := q.tx.Exec(`UPDATE phone_numbers n SET version=n.version+1,`+strings.Join(sets, ",")+` FROM pending p WHERE n.id=p."ID" AND n.version=p."Version" AND NOT n.removed AND ($1='' OR n.dept=$1)`, q.Dept)
	check(e)
	n, _ := r.RowsAffected()
	r, e = q.tx.Exec("INSERT INTO phone_numbers(" + strings.Join(cols, ",") + ") SELECT " + strings.Join(values, ",") + ` FROM pending p WHERE p."ID"=0`)
	check(e)
	k, _ := r.RowsAffected()
	if int(n+k) != len(cards) {
		panic(problem{409, "Карточки изменились. Обновите список, изменения не сохранены."})
	}
}
func (q *Req) existing(c Card) Row {
	var a []string
	e := q.tx.QueryRow("SELECT vals FROM phone_numbers WHERE id=$1 AND version=$2 AND NOT removed AND ($3='' OR dept=$3)", c.ID, c.Version, q.Dept).Scan(pq.Array(&a))
	if e != nil {
		panic(problem{409, "Карточка изменилась или недоступна. Обновите список."})
	}
	return Row(a)
}
func (q *Req) save() {
	var c Card
	q.body(&c)
	q.begin()
	var old *Row
	act := "Добавление"
	if q.r.Method == "PUT" {
		v := q.existing(c)
		old = &v
		act = "Изменение"
	} else {
		require(c.ID == 0)
	}
	if msg := clean(&c.V); msg != "" {
		fail(msg)
	}
	require(q.allowed(c.V, old))
	q.write([]Card{c}, act, "")
	q.commit()
	q.send(M{})
}
func (q *Req) bulk() {
	var a struct {
		Cards []Card
		Field int
		Value string
	}
	q.body(&a)
	require(q.can("edit"))
	if a.Field < 0 || a.Field >= len(cols) || a.Field == 1 || a.Field == 2 || len(a.Cards) == 0 || len(a.Cards) > 500 {
		fail("Выберите от 1 до 500 строк и допустимое поле")
	}
	q.begin()
	for i, c := range a.Cards {
		v := q.existing(c)
		c.V = v
		c.V[a.Field] = a.Value
		if msg := clean(&c.V); msg != "" {
			fail(msg)
		}
		require(q.allowed(c.V, &v))
		a.Cards[i] = c
	}
	q.write(a.Cards, "Массовое изменение", "")
	q.commit()
	q.send(M{})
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
		fail("Неизвестный столбец")
	}
	return cols[j]
}
func (q *Req) criteria(s Search) (string, string, []any) {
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
		fail("Слишком много условий")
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
			fail("Неизвестный фильтр")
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
func (q *Req) list(export bool) {
	var s Search
	q.body(&s)
	if export {
		require(q.can("export"))
	}
	if s.Size < 1 || s.Size > 200 {
		s.Size = 50
	}
	if s.Page < 0 || s.Page > 200000 {
		s.Page = 0
	}
	w, o, args := q.criteria(s)
	stmt := " FROM phone_numbers WHERE " + w
	var total int
	check(db.QueryRowContext(q.r.Context(), "SELECT count(*)"+stmt, args...).Scan(&total))
	limit := fmt.Sprintf(" LIMIT %d OFFSET %d", s.Size, s.Page*s.Size)
	if export {
		if total > 100000 {
			fail("Уточните фильтр до 100 000 строк")
		}
		limit = " LIMIT 100000"
	}
	rows, e := db.QueryContext(q.r.Context(), "SELECT id,version,vals"+stmt+" ORDER BY "+o+limit, args...)
	check(e)
	defer rows.Close()
	items := []Card{}
	for rows.Next() {
		var c Card
		var a []string
		check(rows.Scan(&c.ID, &c.Version, pq.Array(&a)))
		c.V = Row(a)
		items = append(items, c)
	}
	check(rows.Err())
	if export {
		q.audit("Экспорт Excel", fmt.Sprint(len(items)))
		q.excel("SIM", items, nil)
		return
	}
	q.send(M{"items": items, "total": total})
}
func (q *Req) summary() {
	s := " FROM phone_numbers WHERE NOT removed AND ($1='' OR dept=$1)"
	g := func(col string) []M {
		return query("SELECT "+col+" AS label,count(*) AS n"+s+" GROUP BY 1 ORDER BY 2 DESC,1 LIMIT 8", q.Dept)
	}
	m := M{"status": g("status"), "carriers": g("carrier"), "tariffs": g("tariff")}
	if q.can("audit") {
		m["events"] = query("SELECT at,actor,action,detail FROM audit_log WHERE ($1='' OR dept=$1) ORDER BY id DESC LIMIT 6", q.Dept)
	}
	q.send(m)
}
func (q *Req) catalog() {
	if q.r.Method == "GET" {
		m := M{}
		for i, t := range directories {
			s := "SELECT name FROM " + t + " WHERE name<>'' ORDER BY 1"
			if q.Dept != "" {
				m[strconv.Itoa(i)] = query("SELECT DISTINCT "+cols[i]+" AS name FROM phone_numbers WHERE dept=$1 AND NOT removed AND "+cols[i]+"<>'' ORDER BY 1", q.Dept)
			} else {
				m[strconv.Itoa(i)] = query(s)
			}
		}
		q.send(m)
		return
	}
	q.global("catalog")
	var a struct {
		Col  int
		Name string
	}
	q.body(&a)
	a.Name = strings.TrimSpace(a.Name)
	t := directories[a.Col]
	if t == "" || a.Name == "" {
		fail("Проверьте название")
	}
	q.begin()
	s := "INSERT INTO " + t + " VALUES($1)"
	if q.r.Method == "DELETE" {
		s = "DELETE FROM " + t + " WHERE name=$1"
	}
	_, e := q.tx.Exec(s, a.Name)
	check(e)
	q.audit("Справочник", q.r.Method+" "+fields[a.Col]+" · "+a.Name)
	q.commit()
	q.send(M{})
}
func (q *Req) history() {
	id, e := strconv.ParseInt(q.r.URL.Query().Get("id"), 10, 64)
	if e != nil {
		fail("Выберите номер")
	}
	var ok bool
	check(db.QueryRow("SELECT EXISTS(SELECT 1 FROM phone_numbers WHERE id=$1 AND NOT removed AND ($2='' OR dept=$2))", id, q.Dept).Scan(&ok))
	require(ok)
	m := M{"assignments": query("SELECT phone,icc,assigned,released,actor FROM sim_assignments WHERE number_id=$1 AND ($2='' OR dept=$2) ORDER BY id DESC", id, q.Dept)}
	if q.can("audit") {
		m["events"] = query("SELECT at,actor,action,CASE WHEN $2='' OR previous[12]=$2 THEN previous END AS previous,current_vals FROM audit_log WHERE number_id=$1 AND ($2='' OR dept=$2) ORDER BY id DESC", id, q.Dept)
	}
	q.send(m)
}
func (q *Req) auditList() {
	require(q.can("audit"))
	p, _ := strconv.Atoi(q.r.URL.Query().Get("page"))
	if p < 0 {
		p = 0
	}
	q.send(query("SELECT id,at,actor,ip,action,detail,previous,current_vals,batch FROM (SELECT id,at,actor,ip,action,detail,dept,CASE WHEN $1='' OR previous[12]=$1 THEN previous END AS previous,current_vals,batch FROM audit_log) scoped WHERE ($1='' OR dept=$1) AND ($2='%%' OR concat_ws(' ',actor,ip,action,detail,previous,current_vals) ILIKE $2) ORDER BY id DESC LIMIT 51 OFFSET $3", q.Dept, "%"+like(q.r.URL.Query().Get("q"))+"%", p*50))
}
func (q *Req) values() {
	j, e := strconv.Atoi(q.r.URL.Query().Get("col"))
	if e != nil {
		fail("Нужен столбец")
	}
	c := column(j)
	q.send(query("SELECT DISTINCT coalesce("+c+",'') AS v FROM phone_numbers WHERE NOT removed AND ($1='' OR dept=$1) AND coalesce("+c+",'') ILIKE $2 ORDER BY 1 LIMIT 200", q.Dept, "%"+like(q.r.URL.Query().Get("q"))+"%"))
}
