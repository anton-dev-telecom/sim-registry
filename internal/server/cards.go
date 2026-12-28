package server

import (
	"context"
	"strconv"
	"time"

	"github.com/anton-dev-telecom/sim-registry/internal/cards"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
)

// CardsService — интерфейс доменных операций чтения и изменения карточек,
// справочников, сводки и журнала аудита, используемый HTTP-обработчиками.
// Реализацией по умолчанию является cards.Service; в юнит-тестах подменяется
// заглушкой без обращения к БД.
type CardsService interface {
	// Summary возвращает сводку по статусам, операторам и тарифам и последние события аудита (при праве "audit").
	Summary(ctx context.Context, actor core.Actor) (cards.Summary, error)
	// Values возвращает до 200 различных значений столбца col, совпадающих с query.
	Values(ctx context.Context, actor core.Actor, col int, query string) ([]cards.ValueOption, error)
	// Query возвращает страницу карточек и общее число записей по условиям s.
	Query(ctx context.Context, actor core.Actor, s cards.Search) (cards.CardPage, error)
	// Export возвращает до 100 000 карточек по условиям s для выгрузки в Excel (требует право "export").
	Export(ctx context.Context, actor core.Actor, s cards.Search) ([]cards.Card, error)
	// Save создаёт (update == false, ID == 0) или изменяет (update == true) карточку с проверкой Clean, Allowed и версии.
	Save(ctx context.Context, actor core.Actor, c cards.Card, update bool) error
	// Bulk изменяет одно поле у 1..500 карточек (требует право "edit").
	Bulk(ctx context.Context, actor core.Actor, in cards.BulkInput) error
	// History возвращает историю привязок SIM и события аудита карточки id (события — при праве "audit").
	History(ctx context.Context, actor core.Actor, id int64) (cards.History, error)
	// Audit возвращает до 51 записи журнала аудита на странице page по подстроке query (требует право "audit").
	Audit(ctx context.Context, actor core.Actor, page int, query string) ([]cards.AuditEntry, error)
	// Catalog возвращает списки значений справочников, видимых актору.
	Catalog(ctx context.Context, actor core.Actor) (cards.Catalog, error)
	// CatalogMutate добавляет (method == "POST") или удаляет (method == "DELETE") значение справочника (требует глобальное право "catalog").
	CatalogMutate(ctx context.Context, actor core.Actor, method string, in cards.CatalogInput) error
}

// filterRequest — DTO условия фильтрации в теле POST /api/query и POST /api/export.
type filterRequest struct {
	Col    int      `json:"col"`
	Op     string   `json:"op"`
	Value  string   `json:"value"`
	Values []string `json:"values"`
}

// orderRequest — DTO ключа сортировки в теле POST /api/query и POST /api/export.
type orderRequest struct {
	Col  int  `json:"col"`
	Desc bool `json:"desc"`
}

// searchRequest — DTO тела запросов POST /api/query и POST /api/export.
type searchRequest struct {
	Text    string          `json:"text"`
	Filters []filterRequest `json:"filters"`
	Sort    []orderRequest  `json:"sort"`
	Page    int             `json:"page"`
	Size    int             `json:"size"`
}

// cardDTO — DTO карточки SIM в JSON-ответах (поля ID, Version, V).
type cardDTO struct {
	ID      int64      `json:"ID"`
	Version int64      `json:"Version"`
	V       [13]string `json:"V"`
}

// cardRequest — DTO тела запросов POST /api/cards и PUT /api/cards.
type cardRequest struct {
	ID      int64      `json:"ID"`
	Version int64      `json:"Version"`
	V       [13]string `json:"V"`
}

// toDomain преобразует DTO карточки в доменную структуру cards.Card.
func (r cardRequest) toDomain() cards.Card {
	return cards.Card{ID: r.ID, Version: r.Version, V: cards.Row(r.V)}
}

// bulkRequest — DTO тела запроса POST /api/bulk.
type bulkRequest struct {
	Cards []cardRequest `json:"cards"`
	Field int           `json:"field"`
	Value string        `json:"value"`
}

// toDomain преобразует DTO массовой правки в доменную структуру cards.BulkInput.
func (r bulkRequest) toDomain() cards.BulkInput {
	list := make([]cards.Card, len(r.Cards))
	for i, c := range r.Cards {
		list[i] = c.toDomain()
	}
	return cards.BulkInput{Cards: list, Field: r.Field, Value: r.Value}
}

// catalogRequest — DTO тела запросов POST /api/catalog и DELETE /api/catalog.
type catalogRequest struct {
	Col  int    `json:"col"`
	Name string `json:"name"`
}

// toDomain преобразует DTO изменения справочника в cards.CatalogInput.
func (r catalogRequest) toDomain() cards.CatalogInput {
	return cards.CatalogInput{Col: r.Col, Name: r.Name}
}

// cardsPageResponse — DTO ответа POST /api/query.
type cardsPageResponse struct {
	Items []cardDTO `json:"items"`
	Total int64     `json:"total"`
}

// labelCountDTO — DTO количества карточек по значению поля в сводке.
type labelCountDTO struct {
	Label string `json:"label"`
	N     int64  `json:"n"`
}

// summaryEventDTO — DTO краткой записи аудита в ответе GET /api/summary.
type summaryEventDTO struct {
	At     time.Time `json:"at"`
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	Detail string    `json:"detail"`
}

// summaryResponse — DTO ответа GET /api/summary. Поле events отсутствует,
// если у актора нет права "audit" (Events == nil).
type summaryResponse struct {
	Status   []labelCountDTO    `json:"status"`
	Carriers []labelCountDTO    `json:"carriers"`
	Tariffs  []labelCountDTO    `json:"tariffs"`
	Events   *[]summaryEventDTO `json:"events,omitempty"`
}

// valueOptionDTO — DTO элемента ответа GET /api/values.
type valueOptionDTO struct {
	V string `json:"v"`
}

// assignmentDTO — DTO записи привязки SIM в ответе GET /api/history.
type assignmentDTO struct {
	Phone    string     `json:"phone"`
	ICC      string     `json:"icc"`
	Assigned time.Time  `json:"assigned"`
	Released *time.Time `json:"released"`
	Actor    string     `json:"actor"`
}

// historyEventDTO — DTO события аудита карточки в ответе GET /api/history.
type historyEventDTO struct {
	At          time.Time `json:"at"`
	Actor       string    `json:"actor"`
	Action      string    `json:"action"`
	Previous    []string  `json:"previous"`
	CurrentVals []string  `json:"current_vals"`
}

// historyResponse — DTO ответа GET /api/history. Поле events отсутствует,
// если у актора нет права "audit" (Events == nil).
type historyResponse struct {
	Assignments []assignmentDTO    `json:"assignments"`
	Events      *[]historyEventDTO `json:"events,omitempty"`
}

// auditEntryDTO — DTO записи журнала аудита в ответе GET /api/audit.
type auditEntryDTO struct {
	ID          int64     `json:"id"`
	At          time.Time `json:"at"`
	Actor       string    `json:"actor"`
	IP          string    `json:"ip"`
	Action      string    `json:"action"`
	Detail      string    `json:"detail"`
	Previous    []string  `json:"previous"`
	CurrentVals []string  `json:"current_vals"`
	Batch       *string   `json:"batch"`
}

// catalogItemDTO — DTO элемента справочника в ответе GET /api/catalog.
type catalogItemDTO struct {
	Name string `json:"name"`
}

// toDomain преобразует DTO поискового запроса в доменную структуру cards.Search.
func (r searchRequest) toDomain() cards.Search {
	s := cards.Search{
		Text:    r.Text,
		Filters: make([]cards.Filter, len(r.Filters)),
		Sort:    make([]cards.Order, len(r.Sort)),
		Page:    r.Page,
		Size:    r.Size,
	}
	for i, f := range r.Filters {
		s.Filters[i] = cards.Filter{Col: f.Col, Op: f.Op, Value: f.Value, Values: f.Values}
	}
	for i, o := range r.Sort {
		s.Sort[i] = cards.Order{Col: o.Col, Desc: o.Desc}
	}
	return s
}

// newCardsPageResponse преобразует доменную страницу карточек в DTO ответа,
// гарантируя, что items сериализуется как [] (а не null) при пустой выборке.
func newCardsPageResponse(p cards.CardPage) cardsPageResponse {
	items := make([]cardDTO, len(p.Items))
	for i, c := range p.Items {
		items[i] = cardDTO{ID: c.ID, Version: c.Version, V: [13]string(c.V)}
	}
	return cardsPageResponse{Items: items, Total: p.Total}
}

// newLabelCountDTOs преобразует список счётчиков в DTO с не-nil срезом.
func newLabelCountDTOs(list []cards.LabelCount) []labelCountDTO {
	out := make([]labelCountDTO, len(list))
	for i, v := range list {
		out[i] = labelCountDTO{Label: v.Label, N: v.N}
	}
	return out
}

// newSummaryResponse преобразует доменную сводку в DTO ответа. Поле events
// заполняется только когда out.Events != nil (у актора есть право "audit").
func newSummaryResponse(out cards.Summary) summaryResponse {
	res := summaryResponse{
		Status:   newLabelCountDTOs(out.Status),
		Carriers: newLabelCountDTOs(out.Carriers),
		Tariffs:  newLabelCountDTOs(out.Tariffs),
	}
	if out.Events != nil {
		events := make([]summaryEventDTO, len(out.Events))
		for i, e := range out.Events {
			events[i] = summaryEventDTO{At: e.At, Actor: e.Actor, Action: e.Action, Detail: e.Detail}
		}
		res.Events = &events
	}
	return res
}

// newValueOptionDTOs преобразует список значений в DTO с не-nil срезом.
func newValueOptionDTOs(list []cards.ValueOption) []valueOptionDTO {
	out := make([]valueOptionDTO, len(list))
	for i, v := range list {
		out[i] = valueOptionDTO{V: v.V}
	}
	return out
}

// newHistoryResponse преобразует доменную историю карточки в DTO ответа,
// сохраняя null для скрытых/отсутствующих массивов и опуская events без права "audit".
func newHistoryResponse(h cards.History) historyResponse {
	assignments := make([]assignmentDTO, len(h.Assignments))
	for i, a := range h.Assignments {
		assignments[i] = assignmentDTO{
			Phone:    a.Phone,
			ICC:      a.ICC,
			Assigned: a.Assigned,
			Released: a.Released,
			Actor:    a.Actor,
		}
	}
	res := historyResponse{Assignments: assignments}
	if h.Events != nil {
		events := make([]historyEventDTO, len(h.Events))
		for i, e := range h.Events {
			events[i] = historyEventDTO{
				At:          e.At,
				Actor:       e.Actor,
				Action:      e.Action,
				Previous:    e.Previous,
				CurrentVals: e.CurrentVals,
			}
		}
		res.Events = &events
	}
	return res
}

// newAuditEntryDTOs преобразует список записей аудита в DTO с не-nil срезом.
func newAuditEntryDTOs(list []cards.AuditEntry) []auditEntryDTO {
	out := make([]auditEntryDTO, len(list))
	for i, e := range list {
		out[i] = auditEntryDTO{
			ID:          e.ID,
			At:          e.At,
			Actor:       e.Actor,
			IP:          e.IP,
			Action:      e.Action,
			Detail:      e.Detail,
			Previous:    e.Previous,
			CurrentVals: e.CurrentVals,
			Batch:       e.Batch,
		}
	}
	return out
}

// newCatalogResponse преобразует доменный справочник в DTO с строковыми ключами
// индексов полей ("4", "5", "6", "11", "12") и не-nil срезами значений.
func newCatalogResponse(cat cards.Catalog) map[string][]catalogItemDTO {
	out := make(map[string][]catalogItemDTO, 5)
	for _, col := range []int{4, 5, 6, 11, 12} {
		list := cat[col]
		items := make([]catalogItemDTO, len(list))
		for i, item := range list {
			items[i] = catalogItemDTO{Name: item.Name}
		}
		out[strconv.Itoa(col)] = items
	}
	return out
}
