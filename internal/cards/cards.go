package cards

import (
	"fmt"
	"net/netip"
	"regexp"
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

// CatalogMutate обрабатывает legacy-запросы POST /api/catalog и DELETE /api/catalog
// (чтение GET /api/catalog выполняет Service.Catalog через HTTP-обработчик).
// Требует глобального права "catalog", добавляет или удаляет значение справочника
// в транзакции с записью аудита «Справочник» и отвечает {}.
func CatalogMutate(q *core.Req) {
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
