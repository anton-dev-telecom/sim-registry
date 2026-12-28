package cards

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/anton-dev-telecom/sim-registry/internal/core"
)

// Service реализует доменные операции чтения карточек, сводки, справочников
// и журнала аудита. Методы не зависят от HTTP: принимают контекст и актора,
// возвращают типизированные результаты и ошибки (core.Problem либо
// нормализованные через core.ToProblem ошибки БД).
type Service struct {
	DB *sql.DB
}

// db возвращает пул БД сервиса или общий core.DB, если поле DB не задано.
func (svc Service) db() *sql.DB {
	if svc.DB != nil {
		return svc.DB
	}
	return core.DB
}

// Filter описывает условие фильтрации по столбцу карточки (индекс 0..12).
type Filter struct {
	Col    int
	Op     string
	Value  string
	Values []string
}

// Order описывает ключ сортировки по столбцу карточки (индекс 0..12).
type Order struct {
	Col  int
	Desc bool
}

// Search — параметры текстового поиска, фильтров, сортировки и пагинации.
type Search struct {
	Text       string
	Filters    []Filter
	Sort       []Order
	Page, Size int
}

// CardPage — страница карточек и общее число записей, удовлетворяющих условиям.
type CardPage struct {
	Items []Card
	Total int64
}

// LabelCount — количество карточек по значению поля (статус, оператор, тариф).
type LabelCount struct {
	Label string
	N     int64
}

// SummaryEvent — краткая запись журнала аудита для сводки реестра.
type SummaryEvent struct {
	At     time.Time
	Actor  string
	Action string
	Detail string
}

// Summary — сводка по статусам, операторам и тарифам. Events равен nil, если
// у актора нет права "audit"; иначе содержит последние 6 событий (или пустой срез).
type Summary struct {
	Status   []LabelCount
	Carriers []LabelCount
	Tariffs  []LabelCount
	Events   []SummaryEvent
}

// ValueOption — одно различное значение столбца карточки.
type ValueOption struct {
	V string
}

// Assignment — запись истории привязки SIM-карты к номеру.
type Assignment struct {
	Phone    string
	ICC      string
	Assigned time.Time
	Released *time.Time
	Actor    string
}

// HistoryEvent — событие аудита карточки. Previous и CurrentVals равны nil при
// SQL NULL; Previous также равен nil, если прежние значения скрыты из-за
// нахождения карточки в другом подразделении.
type HistoryEvent struct {
	At          time.Time
	Actor       string
	Action      string
	Previous    []string
	CurrentVals []string
}

// History — история привязок SIM и события аудита карточки. Events равен nil,
// если у актора нет права "audit"; иначе содержит события (возможно, пустой срез).
type History struct {
	Assignments []Assignment
	Events      []HistoryEvent
}

// AuditEntry — запись журнала аудита. Previous и CurrentVals равны nil при
// SQL NULL (в том числе когда Previous скрыт вне подразделения); Batch равен
// nil, если событие не связано с загрузкой.
type AuditEntry struct {
	ID          int64
	At          time.Time
	Actor       string
	IP          string
	Action      string
	Detail      string
	Previous    []string
	CurrentVals []string
	Batch       *string
}

// CatalogItem — элемент справочника.
type CatalogItem struct {
	Name string
}

// Catalog — списки значений справочников по индексам полей карточки
// (4, 5, 6, 11, 12). Для каждого присутствующего ключа срез не равен nil.
type Catalog map[int][]CatalogItem

// Can сообщает, обладает ли актор указанным правом s или шаблоном "*".
func Can(actor core.Actor, s string) bool {
	for _, v := range actor.Rights {
		if v == "*" || v == s {
			return true
		}
	}
	return false
}

// Summary возвращает до 8 самых частых значений статуса, оператора и тарифа
// в области видимости актора, а при наличии права "audit" — 6 последних событий аудита.
func (svc Service) Summary(ctx context.Context, actor core.Actor) (Summary, error) {
	s := " FROM phone_numbers WHERE NOT removed AND ($1='' OR dept=$1)"
	group := func(col string) ([]LabelCount, error) {
		return selectRows(ctx, svc.db(), "SELECT "+col+" AS label,count(*) AS n"+s+" GROUP BY 1 ORDER BY 2 DESC,1 LIMIT 8", []any{actor.Dept}, func(rows *sql.Rows) (LabelCount, error) {
			var v LabelCount
			err := rows.Scan(&v.Label, &v.N)
			return v, err
		})
	}
	status, err := group("status")
	if err != nil {
		return Summary{}, err
	}
	carriers, err := group("carrier")
	if err != nil {
		return Summary{}, err
	}
	tariffs, err := group("tariff")
	if err != nil {
		return Summary{}, err
	}
	out := Summary{Status: status, Carriers: carriers, Tariffs: tariffs}
	if Can(actor, "audit") {
		out.Events, err = selectRows(ctx, svc.db(), "SELECT at,actor,action,detail FROM audit_log WHERE ($1='' OR dept=$1) ORDER BY id DESC LIMIT 6", []any{actor.Dept}, func(rows *sql.Rows) (SummaryEvent, error) {
			var v SummaryEvent
			err := rows.Scan(&v.At, &v.Actor, &v.Action, &v.Detail)
			return v, err
		})
		if err != nil {
			return Summary{}, err
		}
	}
	return out, nil
}

// Values возвращает до 200 различных значений столбца col (0..12) в области
// видимости актора, совпадающих с query без учёта регистра.
// При col вне 0..12 возвращает ошибку 400 «Неизвестный столбец».
func (svc Service) Values(ctx context.Context, actor core.Actor, col int, query string) ([]ValueOption, error) {
	c, err := column(col)
	if err != nil {
		return nil, err
	}
	return selectRows(ctx, svc.db(), "SELECT DISTINCT coalesce("+c+",'') AS v FROM phone_numbers WHERE NOT removed AND ($1='' OR dept=$1) AND coalesce("+c+",'') ILIKE $2 ORDER BY 1 LIMIT 200", []any{actor.Dept, "%" + like(query) + "%"}, func(rows *sql.Rows) (ValueOption, error) {
		var v ValueOption
		err := rows.Scan(&v.V)
		return v, err
	})
}

// Query возвращает страницу карточек и общее число записей по условиям s
// в области видимости актора. Некорректные размер и номер страницы
// нормализуются (size 1..200, иначе 50; page 0..200000, иначе 0).
func (svc Service) Query(ctx context.Context, actor core.Actor, s Search) (CardPage, error) {
	s = normalizeSearch(s)
	w, o, args, err := criteria(actor.Dept, s)
	if err != nil {
		return CardPage{}, err
	}
	stmt := " FROM phone_numbers WHERE " + w
	var total int64
	if err := svc.db().QueryRowContext(ctx, "SELECT count(*)"+stmt, args...).Scan(&total); err != nil {
		return CardPage{}, core.ToProblem(err)
	}
	limit := fmt.Sprintf(" LIMIT %d OFFSET %d", s.Size, s.Page*s.Size)
	items, err := selectCards(ctx, svc.db(), "SELECT id,version,vals"+stmt+" ORDER BY "+o+limit, args)
	if err != nil {
		return CardPage{}, err
	}
	return CardPage{Items: items, Total: total}, nil
}

// Export возвращает до 100 000 карточек по условиям s для выгрузки в Excel
// и записывает событие «Экспорт Excel» в аудит. Требует право "export" (403),
// при числе совпадений больше 100 000 возвращает 400 «Уточните фильтр до 100 000 строк».
func (svc Service) Export(ctx context.Context, actor core.Actor, s Search) ([]Card, error) {
	if !Can(actor, "export") {
		return nil, core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
	}
	s = normalizeSearch(s)
	w, o, args, err := criteria(actor.Dept, s)
	if err != nil {
		return nil, err
	}
	stmt := " FROM phone_numbers WHERE " + w
	var total int64
	if err := svc.db().QueryRowContext(ctx, "SELECT count(*)"+stmt, args...).Scan(&total); err != nil {
		return nil, core.ToProblem(err)
	}
	if total > 100000 {
		return nil, core.Problem{Code: 400, Msg: "Уточните фильтр до 100 000 строк"}
	}
	items, err := selectCards(ctx, svc.db(), "SELECT id,version,vals"+stmt+" ORDER BY "+o+" LIMIT 100000", args)
	if err != nil {
		return nil, err
	}
	if err := core.WriteAudit(ctx, svc.db(), actor, "Экспорт Excel", fmt.Sprint(len(items))); err != nil {
		return nil, core.ToProblem(err)
	}
	return items, nil
}

// History проверяет видимость карточки id в подразделении актора (403 при
// отсутствии или чужом подразделении) и возвращает историю привязок SIM,
// а при наличии права "audit" — события аудита с маскированием previous
// для записей, где карточка находилась в другом подразделении.
func (svc Service) History(ctx context.Context, actor core.Actor, id int64) (History, error) {
	var ok bool
	if err := svc.db().QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM phone_numbers WHERE id=$1 AND NOT removed AND ($2='' OR dept=$2))", id, actor.Dept).Scan(&ok); err != nil {
		return History{}, core.ToProblem(err)
	}
	if !ok {
		return History{}, core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
	}
	assignments, err := selectRows(ctx, svc.db(), "SELECT phone,icc,assigned,released,actor FROM sim_assignments WHERE number_id=$1 AND ($2='' OR dept=$2) ORDER BY id DESC", []any{id, actor.Dept}, func(rows *sql.Rows) (Assignment, error) {
		var v Assignment
		err := rows.Scan(&v.Phone, &v.ICC, &v.Assigned, &v.Released, &v.Actor)
		return v, err
	})
	if err != nil {
		return History{}, err
	}
	out := History{Assignments: assignments}
	if Can(actor, "audit") {
		out.Events, err = selectRows(ctx, svc.db(), "SELECT at,actor,action,CASE WHEN $2='' OR previous[12]=$2 THEN previous END AS previous,current_vals FROM audit_log WHERE number_id=$1 AND ($2='' OR dept=$2) ORDER BY id DESC", []any{id, actor.Dept}, func(rows *sql.Rows) (HistoryEvent, error) {
			var v HistoryEvent
			var prev, cur []string
			if err := rows.Scan(&v.At, &v.Actor, &v.Action, pq.Array(&prev), pq.Array(&cur)); err != nil {
				return v, err
			}
			v.Previous = prev
			v.CurrentVals = cur
			return v, nil
		})
		if err != nil {
			return History{}, err
		}
	}
	return out, nil
}

// Audit возвращает до 51 записи журнала аудита (50 на страницу плюс одна для
// проверки продолжения) в области видимости актора с фильтром подстроки query.
// Требует право "audit" (403); отрицательный номер страницы заменяется на 0.
// Прежние значения вне подразделения актора маскируются (previous = null).
func (svc Service) Audit(ctx context.Context, actor core.Actor, page int, query string) ([]AuditEntry, error) {
	if !Can(actor, "audit") {
		return nil, core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
	}
	if page < 0 {
		page = 0
	}
	return selectRows(ctx, svc.db(), "SELECT id,at,actor,ip,action,detail,previous,current_vals,batch FROM (SELECT id,at,actor,ip,action,detail,dept,CASE WHEN $1='' OR previous[12]=$1 THEN previous END AS previous,current_vals,batch FROM audit_log) scoped WHERE ($1='' OR dept=$1) AND ($2='%%' OR concat_ws(' ',actor,ip,action,detail,previous,current_vals) ILIKE $2) ORDER BY id DESC LIMIT 51 OFFSET $3", []any{actor.Dept, "%" + like(query) + "%", page * 50}, func(rows *sql.Rows) (AuditEntry, error) {
		var v AuditEntry
		var prev, cur []string
		if err := rows.Scan(&v.ID, &v.At, &v.Actor, &v.IP, &v.Action, &v.Detail, pq.Array(&prev), pq.Array(&cur), &v.Batch); err != nil {
			return v, err
		}
		v.Previous = prev
		v.CurrentVals = cur
		return v, nil
	})
}

// Catalog возвращает списки значений справочников (операторы, тарифы, места,
// подразделения, устройства). Для актора с подразделением возвращаются только
// значения, реально используемые в неудалённых карточках его подразделения.
func (svc Service) Catalog(ctx context.Context, actor core.Actor) (Catalog, error) {
	out := make(Catalog, len(directories))
	for i, t := range directories {
		query := "SELECT name FROM " + t + " WHERE name<>'' ORDER BY 1"
		var args []any
		if actor.Dept != "" {
			query = "SELECT DISTINCT " + cols[i] + " AS name FROM phone_numbers WHERE dept=$1 AND NOT removed AND " + cols[i] + "<>'' ORDER BY 1"
			args = []any{actor.Dept}
		}
		list, err := selectRows(ctx, svc.db(), query, args, func(rows *sql.Rows) (CatalogItem, error) {
			var v CatalogItem
			err := rows.Scan(&v.Name)
			return v, err
		})
		if err != nil {
			return nil, err
		}
		out[i] = list
	}
	return out, nil
}

// like экранирует обратные слеши, знаки процента и подчёркивания для SQL LIKE/ILIKE.
func like(s string) string {
	return strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(s)
}

// column сопоставляет индекс поля карточки (0..12) имени столбца БД.
// При индексе вне диапазона возвращает ошибку 400 «Неизвестный столбец».
func column(j int) (string, error) {
	if j < 0 || j >= len(cols) {
		return "", core.Problem{Code: 400, Msg: "Неизвестный столбец"}
	}
	return cols[j], nil
}

// normalizeSearch приводит пагинацию Search к допустимым значениям:
// размер страницы 1..200 (иначе 50), номер страницы 0..200000 (иначе 0).
func normalizeSearch(s Search) Search {
	if s.Size < 1 || s.Size > 200 {
		s.Size = 50
	}
	if s.Page < 0 || s.Page > 200000 {
		s.Page = 0
	}
	return s
}

// criteria строит параметризованные выражения WHERE и ORDER BY (и аргументы)
// для Search в области видимости подразделения dept. Исключает удалённые записи,
// ограничивает число фильтров 25 и ключей сортировки 13, сортирует IP численно
// через inet и всегда добавляет id DESC. Возвращает ошибку 400 при неизвестном
// столбце, неизвестном операторе или слишком большом числе условий.
func criteria(dept string, s Search) (string, string, []any, error) {
	var where = []string{"NOT removed"}
	var args []any
	arg := func(v any) string { args = append(args, v); return "$" + strconv.Itoa(len(args)) }
	if dept != "" {
		where = append(where, "dept="+arg(dept))
	}
	if t := strings.TrimSpace(s.Text); t != "" {
		where = append(where, "sim_search(vals) LIKE lower("+arg("%"+like(t)+"%")+")")
	}
	if len(s.Filters) > 25 || len(s.Sort) > 13 {
		return "", "", nil, core.Problem{Code: 400, Msg: "Слишком много условий"}
	}
	for _, f := range s.Filters {
		c, err := column(f.Col)
		if err != nil {
			return "", "", nil, err
		}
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
			return "", "", nil, core.Problem{Code: 400, Msg: "Неизвестный фильтр"}
		}
		where = append(where, x)
	}
	order := []string{}
	for _, o := range s.Sort {
		col, err := column(o.Col)
		if err != nil {
			return "", "", nil, err
		}
		c := "lower(nullif(" + col + ",''))"
		if o.Col == 3 {
			c = "nullif(ip,'')::inet"
		}
		if o.Desc {
			c += " DESC"
		}
		order = append(order, c+" NULLS LAST")
	}
	order = append(order, "id DESC")
	return strings.Join(where, " AND "), strings.Join(order, ","), args, nil
}

// selectCards выполняет запрос выборки карточек (id, version, vals) и возвращает
// не-nil срез карточек, нормализуя ошибки БД через core.ToProblem.
func selectCards(ctx context.Context, db *sql.DB, query string, args []any) ([]Card, error) {
	return selectRows(ctx, db, query, args, func(rows *sql.Rows) (Card, error) {
		var c Card
		var a []string
		if err := rows.Scan(&c.ID, &c.Version, pq.Array(&a)); err != nil {
			return c, err
		}
		c.V = Row(a)
		return c, nil
	})
}

// selectRows выполняет запрос через db, вызывает scan для каждой строки
// и возвращает не-nil срез результатов (пустой срез, если строк нет).
// Ошибки запроса, сканирования и обхода строк нормализуются через core.ToProblem.
func selectRows[T any](ctx context.Context, db *sql.DB, query string, args []any, scan func(*sql.Rows) (T, error)) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, core.ToProblem(err)
	}
	defer rows.Close()
	list := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, core.ToProblem(err)
		}
		list = append(list, v)
	}
	if err := rows.Err(); err != nil {
		return nil, core.ToProblem(err)
	}
	return list, nil
}
