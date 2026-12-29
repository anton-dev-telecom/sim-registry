package cards

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"

	"github.com/lib/pq"
	"github.com/lib/pq/pqerror"

	"github.com/anton-dev-telecom/sim-registry/internal/core"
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

// BulkInput — параметры массовой правки поля карточек: карточки с ожидаемыми
// версиями, индекс изменяемого поля (0..12, кроме 1 и 2) и новое значение.
type BulkInput struct {
	Cards []Card
	Field int
	Value string
}

// CatalogInput — параметры изменения справочника: индекс поля карточки
// (4, 5, 6, 11 или 12) и название значения справочника.
type CatalogInput struct {
	Col  int
	Name string
}

// Allowed checks row-level permissions: department-scoped actors may only
// access their own department; creating requires "create" (plus "archive" for
// archived cards); editing requires "edit", "icc" when ICC changes, and
// "archive" when moving to or from "Архив".
func Allowed(actor core.Actor, a Row, old *Row) bool {
	if actor.Dept != "" && a[11] != actor.Dept {
		return false
	}
	if old == nil {
		return Can(actor, "create") && (a[10] != "Архив" || Can(actor, "archive"))
	}
	return Can(actor, "edit") && (old[2] == a[2] || Can(actor, "icc")) && (old[10] == a[10] || (old[10] != "Архив" && a[10] != "Архив") || Can(actor, "archive"))
}

// RequireGlobal returns a 403 Problem unless actor is not department-scoped
// (Dept == "") and holds right s. It lets HTTP handlers check global rights
// before decoding a request body.
func RequireGlobal(actor core.Actor, s string) error {
	if actor.Dept != "" || !Can(actor, s) {
		return core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
	}
	return nil
}

// Action sets transaction-local app.action and app.batch on tx so database
// audit triggers record the operation type and import batch. Returns the
// database error unchanged.
func Action(ctx context.Context, tx *core.TxSession, action, batch string) error {
	return tx.SetAction(ctx, action, batch)
}

// Write applies all card inserts (ID == 0) and optimistic-concurrency updates
// in transaction tx. It records audit context via Action, stages rows in a
// temporary table, upserts referenced catalog and physical_sims values, and
// updates only non-removed rows matching ID, version, and the department scope
// of tx.Actor(). Returns a 409 Problem when the total affected row count
// differs from len(list), and returns database errors unchanged.
func Write(ctx context.Context, tx *core.TxSession, list []Card, action, batch string) error {
	if err := Action(ctx, tx, action, batch); err != nil {
		return err
	}
	payload, err := json.Marshal(list)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "CREATE TEMP TABLE pending ON COMMIT DROP AS SELECT * FROM jsonb_to_recordset($1::jsonb) AS x(\"ID\" bigint,\"Version\" bigint,\"V\" text[])", string(payload)); err != nil {
		return err
	}
	for _, i := range []int{4, 5, 6, 11, 12, 2} {
		table := directories[i]
		if i == 2 {
			table = "physical_sims"
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`INSERT INTO %s SELECT DISTINCT "V"[%d] FROM pending WHERE "V"[%d]<>'' ORDER BY 1 ON CONFLICT DO NOTHING`, table, i+1, i+1)); err != nil {
			return err
		}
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
	r, err := tx.ExecContext(ctx, `UPDATE phone_numbers n SET version=n.version+1,`+strings.Join(sets, ",")+` FROM pending p WHERE n.id=p."ID" AND n.version=p."Version" AND NOT n.removed AND ($1='' OR n.dept=$1)`, tx.Actor().Dept)
	if err != nil {
		return err
	}
	n, _ := r.RowsAffected()
	r, err = tx.ExecContext(ctx, "INSERT INTO phone_numbers("+strings.Join(cols, ",")+") SELECT "+strings.Join(values, ",")+` FROM pending p WHERE p."ID"=0`)
	if err != nil {
		return err
	}
	k, _ := r.RowsAffected()
	if int(n+k) != len(list) {
		return core.Problem{Code: 409, Msg: "Карточки изменились. Обновите список, изменения не сохранены."}
	}
	return nil
}

// writeCard записывает одну карточку в транзакции tx без временной таблицы.
// Функция устанавливает действие аудита через Action, вставляет непустые
// значения справочников через INSERT ... ON CONFLICT DO NOTHING (ICC — в
// physical_sims), затем выполняет прямой INSERT для новой карточки (ID == 0)
// или UPDATE с проверкой ID, версии, NOT removed и подразделения актора.
// Возвращает 409 Problem при несовпадении числа затронутых строк и ошибки БД
// через core.ToProblem.
func writeCard(ctx context.Context, tx *core.TxSession, c Card, action string) error {
	if err := Action(ctx, tx, action, ""); err != nil {
		return core.ToProblem(err)
	}
	for _, i := range []int{4, 5, 6, 11, 12, 2} {
		if c.V[i] == "" {
			continue
		}
		table, col := directories[i], "name"
		if i == 2 {
			table, col = "physical_sims", "icc"
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("INSERT INTO %s(%s) VALUES($1) ON CONFLICT DO NOTHING", table, col), c.V[i]); err != nil {
			return core.ToProblem(err)
		}
	}
	placeholders := make([]string, len(cols))
	values := make([]string, len(cols))
	args := make([]any, 0, len(cols)+3)
	for j := range cols {
		placeholders[j] = fmt.Sprintf("$%d", j+1)
		values[j] = placeholders[j]
		if j == 2 {
			values[j] = "nullif(" + placeholders[j] + ",'')"
		}
		args = append(args, c.V[j])
	}
	if c.ID == 0 {
		r, err := tx.ExecContext(ctx, "INSERT INTO phone_numbers("+strings.Join(cols, ",")+") VALUES("+strings.Join(values, ",")+")", args...)
		if err != nil {
			return core.ToProblem(err)
		}
		n, err := r.RowsAffected()
		if err != nil {
			return core.ToProblem(err)
		}
		if n != 1 {
			return core.Problem{Code: 409, Msg: "Карточки изменились. Обновите список, изменения не сохранены."}
		}
		return nil
	}
	sets := make([]string, 0, len(cols)+1)
	sets = append(sets, "version=n.version+1")
	for j, col := range cols {
		sets = append(sets, col+"="+values[j])
	}
	args = append(args, c.ID, c.Version, tx.Actor().Dept)
	r, err := tx.ExecContext(ctx, `UPDATE phone_numbers n SET `+strings.Join(sets, ",")+` WHERE n.id=$14 AND n.version=$15 AND NOT n.removed AND ($16='' OR n.dept=$16)`, args...)
	if err != nil {
		return core.ToProblem(err)
	}
	n, err := r.RowsAffected()
	if err != nil {
		return core.ToProblem(err)
	}
	if n != 1 {
		return core.Problem{Code: 409, Msg: "Карточка изменилась или недоступна. Обновите список."}
	}
	return nil
}

// existing loads the current values of c within tx, requiring a non-removed
// row with matching version and the department scope of tx.Actor(). Returns a
// 409 Problem when the card is missing or was concurrently modified.
func existing(ctx context.Context, tx *core.TxSession, c Card) (Row, error) {
	var a []string
	err := tx.QueryRowContext(ctx, "SELECT vals FROM phone_numbers WHERE id=$1 AND version=$2 AND NOT removed AND ($3='' OR dept=$3)", c.ID, c.Version, tx.Actor().Dept).Scan(pq.Array(&a))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Row{}, core.Problem{Code: 409, Msg: "Карточка изменилась или недоступна. Обновите список."}
		}
		return Row{}, core.ToProblem(err)
	}
	return Row(a), nil
}

// loadCards загружает карточки по списку ID одним запросом с учётом NOT removed
// и области подразделения tx.Actor(). Возвращает карты по ID с текущими
// версиями и строками. Ошибки БД нормализует через core.ToProblem.
func loadCards(ctx context.Context, tx *core.TxSession, ids []int64) (map[int64]Card, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,version,vals FROM phone_numbers WHERE id=ANY($1) AND NOT removed AND ($2='' OR dept=$2)", pq.Array(ids), tx.Actor().Dept)
	if err != nil {
		return nil, core.ToProblem(err)
	}
	defer rows.Close()
	out := make(map[int64]Card, len(ids))
	for rows.Next() {
		var c Card
		var a []string
		if err := rows.Scan(&c.ID, &c.Version, pq.Array(&a)); err != nil {
			return nil, core.ToProblem(err)
		}
		c.V = Row(a)
		out[c.ID] = c
	}
	if err := rows.Err(); err != nil {
		return nil, core.ToProblem(err)
	}
	return out, nil
}

// Save создаёт (update == false, ID должен быть 0) или изменяет (update == true,
// оптимистичная проверка версии) карточку c. Метод очищает и валидирует
// карточку через Clean (400), проверяет права через Allowed (403) и в
// транзакции записывает изменение с действием аудита «Добавление» или
// «Изменение». Возвращает типизированные ошибки без записи HTTP-ответа.
func (svc Service) Save(ctx context.Context, actor core.Actor, c Card, update bool) error {
	if !update {
		if c.ID != 0 {
			return core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
		}
		if msg := Clean(&c.V); msg != "" {
			return core.Problem{Code: 400, Msg: msg}
		}
		if !Allowed(actor, c.V, nil) {
			return core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
		}
		return core.InTx(ctx, svc.db(), actor, func(tx *core.TxSession) error {
			return writeCard(ctx, tx, c, "Добавление")
		})
	}
	return core.InTx(ctx, svc.db(), actor, func(tx *core.TxSession) error {
		v, err := existing(ctx, tx, c)
		if err != nil {
			return err
		}
		if msg := Clean(&c.V); msg != "" {
			return core.Problem{Code: 400, Msg: msg}
		}
		if !Allowed(actor, c.V, &v) {
			return core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
		}
		return writeCard(ctx, tx, c, "Изменение")
	})
}

// Bulk изменяет одно поле (кроме телефона и ICC) у 1..500 карточек. Сначала
// требует право "edit" (403) и проверяет поле и количество карточек (400), затем
// в одной транзакции загружает карточки одним запросом (loadCards), для каждой
// проверяет наличие, версию и доступность, очищает и валидирует строку (Clean)
// и проверяет права (Allowed), после чего записывает все изменения с действием
// аудита «Массовое изменение».
func (svc Service) Bulk(ctx context.Context, actor core.Actor, in BulkInput) error {
	if !Can(actor, "edit") {
		return core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
	}
	if in.Field < 0 || in.Field >= len(cols) || in.Field == 1 || in.Field == 2 || len(in.Cards) == 0 || len(in.Cards) > 500 {
		return core.Problem{Code: 400, Msg: "Выберите от 1 до 500 строк и допустимое поле"}
	}
	return core.InTx(ctx, svc.db(), actor, func(tx *core.TxSession) error {
		list := append([]Card(nil), in.Cards...)
		ids := make([]int64, len(list))
		for i, c := range list {
			ids[i] = c.ID
		}
		current, err := loadCards(ctx, tx, ids)
		if err != nil {
			return err
		}
		for i, c := range list {
			old, ok := current[c.ID]
			if !ok || old.Version != c.Version {
				return core.Problem{Code: 409, Msg: "Карточка изменилась или недоступна. Обновите список."}
			}
			c.V = old.V
			c.V[in.Field] = in.Value
			if msg := Clean(&c.V); msg != "" {
				return core.Problem{Code: 400, Msg: msg}
			}
			if !Allowed(actor, c.V, &old.V) {
				return core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
			}
			list[i] = c
		}
		return Write(ctx, tx, list, "Массовое изменение", "")
	})
}

// CatalogMutate добавляет (method == "POST") или удаляет (method == "DELETE")
// значение справочника из in. Требует глобального права "catalog" (403), обрезает
// название и проверяет поле и непустое имя (400 «Проверьте название»), затем в
// транзакции выполняет INSERT или DELETE и пишет аудит «Справочник» с detail
// "<method> <Поле> · <имя>". При удалении используемого значения возвращает 400.
func (svc Service) CatalogMutate(ctx context.Context, actor core.Actor, method string, in CatalogInput) error {
	if err := RequireGlobal(actor, "catalog"); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	t := directories[in.Col]
	if t == "" || in.Name == "" {
		return core.Problem{Code: 400, Msg: "Проверьте название"}
	}
	return core.InTx(ctx, svc.db(), actor, func(tx *core.TxSession) error {
		s := "INSERT INTO " + t + " VALUES($1)"
		if method == "DELETE" {
			s = "DELETE FROM " + t + " WHERE name=$1"
		}
		if _, err := tx.ExecContext(ctx, s, in.Name); err != nil {
			var se interface {
				error
				SQLState() string
			}
			if method == "DELETE" && errors.As(err, &se) && pqerror.Code(se.SQLState()) == pqerror.ForeignKeyViolation {
				return core.Problem{Code: 400, Msg: "Нельзя удалить значение: оно используется в карточках или учётных записях"}
			}
			return err
		}
		return tx.Audit(ctx, "Справочник", method+" "+Fields[in.Col]+" · "+in.Name)
	})
}
