package server

import (
	"bytes"
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/anton-dev-telecom/sim-registry/internal/cards"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
)

// stubCardsService — тестовая реализация CardsService без обращения к БД.
// Каждый метод делегирует вызов соответствующей функции или возвращает нулевой результат.
type stubCardsService struct {
	summaryFn       func(ctx context.Context, actor core.Actor) (cards.Summary, error)
	valuesFn        func(ctx context.Context, actor core.Actor, col int, query string) ([]cards.ValueOption, error)
	queryFn         func(ctx context.Context, actor core.Actor, s cards.Search) (cards.CardPage, error)
	exportFn        func(ctx context.Context, actor core.Actor, s cards.Search) ([]cards.Card, error)
	saveFn          func(ctx context.Context, actor core.Actor, c cards.Card, update bool) error
	bulkFn          func(ctx context.Context, actor core.Actor, in cards.BulkInput) error
	historyFn       func(ctx context.Context, actor core.Actor, id int64) (cards.History, error)
	auditFn         func(ctx context.Context, actor core.Actor, page int, query string) ([]cards.AuditEntry, error)
	catalogFn       func(ctx context.Context, actor core.Actor) (cards.Catalog, error)
	catalogMutateFn func(ctx context.Context, actor core.Actor, method string, in cards.CatalogInput) error
}

// Summary вызывает summaryFn заглушки.
func (s stubCardsService) Summary(ctx context.Context, actor core.Actor) (cards.Summary, error) {
	if s.summaryFn == nil {
		return cards.Summary{}, nil
	}
	return s.summaryFn(ctx, actor)
}

// Values вызывает valuesFn заглушки.
func (s stubCardsService) Values(ctx context.Context, actor core.Actor, col int, query string) ([]cards.ValueOption, error) {
	if s.valuesFn == nil {
		return nil, nil
	}
	return s.valuesFn(ctx, actor, col, query)
}

// Query вызывает queryFn заглушки.
func (s stubCardsService) Query(ctx context.Context, actor core.Actor, in cards.Search) (cards.CardPage, error) {
	if s.queryFn == nil {
		return cards.CardPage{}, nil
	}
	return s.queryFn(ctx, actor, in)
}

// Export вызывает exportFn заглушки.
func (s stubCardsService) Export(ctx context.Context, actor core.Actor, in cards.Search) ([]cards.Card, error) {
	if s.exportFn == nil {
		return nil, nil
	}
	return s.exportFn(ctx, actor, in)
}

// Save вызывает saveFn заглушки.
func (s stubCardsService) Save(ctx context.Context, actor core.Actor, c cards.Card, update bool) error {
	if s.saveFn == nil {
		return nil
	}
	return s.saveFn(ctx, actor, c, update)
}

// Bulk вызывает bulkFn заглушки.
func (s stubCardsService) Bulk(ctx context.Context, actor core.Actor, in cards.BulkInput) error {
	if s.bulkFn == nil {
		return nil
	}
	return s.bulkFn(ctx, actor, in)
}

// History вызывает historyFn заглушки.
func (s stubCardsService) History(ctx context.Context, actor core.Actor, id int64) (cards.History, error) {
	if s.historyFn == nil {
		return cards.History{}, nil
	}
	return s.historyFn(ctx, actor, id)
}

// Audit вызывает auditFn заглушки.
func (s stubCardsService) Audit(ctx context.Context, actor core.Actor, page int, query string) ([]cards.AuditEntry, error) {
	if s.auditFn == nil {
		return nil, nil
	}
	return s.auditFn(ctx, actor, page, query)
}

// Catalog вызывает catalogFn заглушки.
func (s stubCardsService) Catalog(ctx context.Context, actor core.Actor) (cards.Catalog, error) {
	if s.catalogFn == nil {
		return nil, nil
	}
	return s.catalogFn(ctx, actor)
}

// CatalogMutate вызывает catalogMutateFn заглушки.
func (s stubCardsService) CatalogMutate(ctx context.Context, actor core.Actor, method string, in cards.CatalogInput) error {
	if s.catalogMutateFn == nil {
		return nil
	}
	return s.catalogMutateFn(ctx, actor, method, in)
}

// serveCardsHandler выполняет HTTP-запрос через httpapi.Adapter с маппером
// core.MapError и, при не-nil actor, помещает актора в контекст запроса.
func serveCardsHandler(actor *core.Actor, h httpapi.HandlerFunc, req *http.Request) *httptest.ResponseRecorder {
	handler := httpapi.Adapter(h, httpapi.WithErrorMapper(core.MapError))
	if actor != nil {
		a := *actor
		next := handler
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(contextWithActor(r.Context(), a)))
		})
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// TestCardsSummaryHandler проверяет GET /api/summary: JSON-контракт сводки,
// наличие/отсутствие поля events в зависимости от права audit, пустые массивы
// и отказ 401 без актора.
func TestCardsSummaryHandler(t *testing.T) {
	at := time.Date(2026, 12, 18, 10, 20, 30, 0, time.UTC)

	t.Run("with audit right returns events array", func(t *testing.T) {
		var gotActor core.Actor
		svc := stubCardsService{
			summaryFn: func(_ context.Context, a core.Actor) (cards.Summary, error) {
				gotActor = a
				return cards.Summary{
					Status:   []cards.LabelCount{{Label: "Активна", N: 5}, {Label: "Резерв", N: 2}},
					Carriers: []cards.LabelCount{},
					Tariffs:  []cards.LabelCount{{Label: "Модем", N: 7}},
					Events:   []cards.SummaryEvent{},
				}, nil
			},
		}
		actor := core.Actor{Login: "root", Role: "Администратор", Rights: []string{"*"}}
		h := NewCardsHandlers(svc)
		req := httptest.NewRequest(http.MethodGet, "/api/summary", nil)
		req.RemoteAddr = "203.0.113.9:1234"
		rec := serveCardsHandler(&actor, h.Summary, req)

		want := "{\"status\":[{\"label\":\"Активна\",\"n\":5},{\"label\":\"Резерв\",\"n\":2}],\"carriers\":[],\"tariffs\":[{\"label\":\"Модем\",\"n\":7}],\"events\":[]}\n"
		if rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Fatalf("status=%d body=%q, want %q", rec.Code, rec.Body.String(), want)
		}
		if gotActor.Login != "root" || gotActor.IP != "203.0.113.9" {
			t.Fatalf("actor = %#v", gotActor)
		}
	})

	t.Run("with audit right and events serializes timestamps", func(t *testing.T) {
		svc := stubCardsService{
			summaryFn: func(_ context.Context, _ core.Actor) (cards.Summary, error) {
				return cards.Summary{
					Status:   []cards.LabelCount{},
					Carriers: []cards.LabelCount{},
					Tariffs:  []cards.LabelCount{},
					Events:   []cards.SummaryEvent{{At: at, Actor: "ivanov", Action: "Изменение", Detail: "9011111111"}},
				}, nil
			},
		}
		actor := core.Actor{Login: "ivanov", Rights: []string{"audit"}}
		rec := serveCardsHandler(&actor, NewCardsHandlers(svc).Summary, httptest.NewRequest(http.MethodGet, "/api/summary", nil))
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		events, ok := got["events"].([]any)
		if !ok || len(events) != 1 {
			t.Fatalf("events = %v", got["events"])
		}
		e := events[0].(map[string]any)
		if e["at"] != "2026-12-18T10:20:30Z" || e["actor"] != "ivanov" || e["action"] != "Изменение" || e["detail"] != "9011111111" {
			t.Fatalf("unexpected event json: %v", e)
		}
	})

	t.Run("without audit right omits events", func(t *testing.T) {
		svc := stubCardsService{
			summaryFn: func(_ context.Context, a core.Actor) (cards.Summary, error) {
				if cards.Can(a, "audit") {
					t.Fatal("actor must not have audit right")
				}
				return cards.Summary{Status: []cards.LabelCount{}, Carriers: []cards.LabelCount{}, Tariffs: []cards.LabelCount{}}, nil
			},
		}
		actor := core.Actor{Login: "viewer", Role: "Наблюдатель"}
		rec := serveCardsHandler(&actor, NewCardsHandlers(svc).Summary, httptest.NewRequest(http.MethodGet, "/api/summary", nil))
		want := "{\"status\":[],\"carriers\":[],\"tariffs\":[]}\n"
		if rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Fatalf("status=%d body=%q, want %q", rec.Code, rec.Body.String(), want)
		}
	})

	t.Run("nil slices normalized to empty arrays", func(t *testing.T) {
		actor := core.Actor{Login: "root", Rights: []string{"*"}}
		svc := stubCardsService{
			summaryFn: func(_ context.Context, _ core.Actor) (cards.Summary, error) {
				return cards.Summary{Events: []cards.SummaryEvent{}}, nil
			},
		}
		rec := serveCardsHandler(&actor, NewCardsHandlers(svc).Summary, httptest.NewRequest(http.MethodGet, "/api/summary", nil))
		want := "{\"status\":[],\"carriers\":[],\"tariffs\":[],\"events\":[]}\n"
		if rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Fatalf("status=%d body=%q, want %q", rec.Code, rec.Body.String(), want)
		}
	})

	t.Run("missing actor returns 401 and service error mapped", func(t *testing.T) {
		h := NewCardsHandlers(stubCardsService{})
		rec := serveCardsHandler(nil, h.Summary, httptest.NewRequest(http.MethodGet, "/api/summary", nil))
		assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")

		silenceLogs(t)
		failing := NewCardsHandlers(stubCardsService{
			summaryFn: func(_ context.Context, _ core.Actor) (cards.Summary, error) {
				return cards.Summary{}, errors.New("secret sql")
			},
		})
		rec = serveCardsHandler(&core.Actor{Login: "root"}, failing.Summary, httptest.NewRequest(http.MethodGet, "/api/summary", nil))
		assertPlainError(t, rec, http.StatusInternalServerError, core.ErrMsgInternal+"\n")
	})
}

// TestCardsValuesHandler проверяет GET /api/values: разбор col и q, ошибку 400
// «Нужен столбец» при нечисловом col, ошибки сервиса и JSON-контракт [{v}].
func TestCardsValuesHandler(t *testing.T) {
	actor := core.Actor{Login: "ivanov", Dept: "Запад", Rights: []string{"edit"}}

	t.Run("parses col and q", func(t *testing.T) {
		var gotCol int
		var gotQuery string
		svc := stubCardsService{
			valuesFn: func(_ context.Context, a core.Actor, col int, q string) ([]cards.ValueOption, error) {
				if a.Login != "ivanov" || a.Dept != "Запад" {
					t.Fatalf("actor = %#v", a)
				}
				gotCol, gotQuery = col, q
				return []cards.ValueOption{{V: "9011111111"}, {V: ""}}, nil
			},
		}
		req := httptest.NewRequest(http.MethodGet, "/api/values?col=1&q=90%25_+", nil)
		rec := serveCardsHandler(&actor, NewCardsHandlers(svc).Values, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "[{\"v\":\"9011111111\"},{\"v\":\"\"}]\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if gotCol != 1 || gotQuery != "90%_ " {
			t.Fatalf("col=%d q=%q", gotCol, gotQuery)
		}
	})

	t.Run("invalid col rejected before service", func(t *testing.T) {
		for _, raw := range []string{"", "abc", "1.5"} {
			called := false
			svc := stubCardsService{
				valuesFn: func(_ context.Context, _ core.Actor, _ int, _ string) ([]cards.ValueOption, error) {
					called = true
					return nil, nil
				},
			}
			req := httptest.NewRequest(http.MethodGet, "/api/values?col="+raw, nil)
			rec := serveCardsHandler(&actor, NewCardsHandlers(svc).Values, req)
			if called {
				t.Fatalf("service called for col=%q", raw)
			}
			assertPlainError(t, rec, http.StatusBadRequest, "Нужен столбец\n")
		}
	})

	t.Run("out of range col and empty list", func(t *testing.T) {
		svc := stubCardsService{
			valuesFn: func(_ context.Context, _ core.Actor, col int, _ string) ([]cards.ValueOption, error) {
				if col != 0 && col != 12 {
					return nil, core.Problem{Code: 400, Msg: "Неизвестный столбец"}
				}
				return []cards.ValueOption{}, nil
			},
		}
		h := NewCardsHandlers(svc)
		rec := serveCardsHandler(&actor, h.Values, httptest.NewRequest(http.MethodGet, "/api/values?col=13", nil))
		assertPlainError(t, rec, http.StatusBadRequest, "Неизвестный столбец\n")

		rec = serveCardsHandler(&actor, h.Values, httptest.NewRequest(http.MethodGet, "/api/values?col=12", nil))
		if rec.Code != http.StatusOK || rec.Body.String() != "[]\n" {
			t.Fatalf("empty values: status=%d body=%q", rec.Code, rec.Body.String())
		}
	})
}

// TestCardsQueryHandler проверяет POST /api/query: разбор JSON в cards.Search,
// ошибки формата и валидации, права и JSON-контракт {items, total}.
func TestCardsQueryHandler(t *testing.T) {
	actor := core.Actor{Login: "ivanov", Dept: "Запад", Rights: []string{"edit"}}

	t.Run("maps search request to domain", func(t *testing.T) {
		var got cards.Search
		svc := stubCardsService{
			queryFn: func(_ context.Context, a core.Actor, s cards.Search) (cards.CardPage, error) {
				if a.Login != "ivanov" || a.Dept != "Запад" {
					t.Fatalf("actor = %#v", a)
				}
				got = s
				return cards.CardPage{
					Items: []cards.Card{{ID: 7, Version: 3, V: cards.Row{"Связь", "9011111111", "ICC", "10.0.0.1", "МТС", "Модем", "Офис", "", "Заметка", "", "Активна", "Запад", "Трекер"}}},
					Total: 42,
				}, nil
			},
		}
		body := `{"text":"связь","filters":[{"col":10,"op":"list","values":["Активна","Резерв"]},{"col":1,"op":"contains","value":"901"}],"sort":[{"col":3,"desc":true}],"page":2,"size":25}`
		rec := serveCardsHandler(&actor, NewCardsHandlers(svc).Query, httptest.NewRequest(http.MethodPost, "/api/query", strings.NewReader(body)))
		wantSearch := cards.Search{
			Text: "связь",
			Filters: []cards.Filter{
				{Col: 10, Op: "list", Values: []string{"Активна", "Резерв"}},
				{Col: 1, Op: "contains", Value: "901"},
			},
			Sort: []cards.Order{{Col: 3, Desc: true}},
			Page: 2,
			Size: 25,
		}
		if !reflect.DeepEqual(got, wantSearch) {
			t.Fatalf("Search = %#v, want %#v", got, wantSearch)
		}
		var resp struct {
			Total int64 `json:"total"`
			Items []struct {
				ID      int64    `json:"ID"`
				Version int64    `json:"Version"`
				V       []string `json:"V"`
			} `json:"items"`
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if resp.Total != 42 || len(resp.Items) != 1 || resp.Items[0].ID != 7 || resp.Items[0].Version != 3 || len(resp.Items[0].V) != 13 || resp.Items[0].V[1] != "9011111111" || resp.Items[0].V[8] != "Заметка" {
			t.Fatalf("unexpected response: %+v", resp)
		}
	})

	t.Run("empty page returns items array", func(t *testing.T) {
		svc := stubCardsService{
			queryFn: func(_ context.Context, _ core.Actor, _ cards.Search) (cards.CardPage, error) {
				return cards.CardPage{}, nil
			},
		}
		rec := serveCardsHandler(&actor, NewCardsHandlers(svc).Query, httptest.NewRequest(http.MethodPost, "/api/query", strings.NewReader("{}")))
		if rec.Code != http.StatusOK || rec.Body.String() != "{\"items\":[],\"total\":0}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
	})

	t.Run("invalid json rejected before service", func(t *testing.T) {
		cases := []struct {
			name string
			body string
			want string
		}{
			{name: "syntax", body: "{", want: "Неверный формат запроса\n"},
			{name: "wrong field type", body: `{"page":"abc"}`, want: "Неверный формат запроса\n"},
			{name: "wrong filters type", body: `{"filters":"x"}`, want: "Неверный формат запроса\n"},
			{name: "empty body", body: "", want: httpapi.ErrMsgEmptyBody + "\n"},
			{name: "trailing data", body: "{} {}", want: httpapi.ErrMsgTrailingData + "\n"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				called := false
				svc := stubCardsService{
					queryFn: func(_ context.Context, _ core.Actor, _ cards.Search) (cards.CardPage, error) {
						called = true
						return cards.CardPage{}, nil
					},
				}
				rec := serveCardsHandler(&actor, NewCardsHandlers(svc).Query, httptest.NewRequest(http.MethodPost, "/api/query", strings.NewReader(tc.body)))
				if called {
					t.Fatal("service must not be called for invalid JSON")
				}
				assertPlainError(t, rec, http.StatusBadRequest, tc.want)
			})
		}
	})

	t.Run("validation errors mapped", func(t *testing.T) {
		for _, msg := range []string{"Слишком много условий", "Неизвестный столбец", "Неизвестный фильтр"} {
			svc := stubCardsService{
				queryFn: func(_ context.Context, _ core.Actor, _ cards.Search) (cards.CardPage, error) {
					return cards.CardPage{}, core.Problem{Code: 400, Msg: msg}
				},
			}
			rec := serveCardsHandler(&actor, NewCardsHandlers(svc).Query, httptest.NewRequest(http.MethodPost, "/api/query", strings.NewReader("{}")))
			assertPlainError(t, rec, http.StatusBadRequest, msg+"\n")
		}
	})
}

// TestCardsExportHandler проверяет POST /api/export: заголовки XLSX-ответа,
// валидность книги, ошибку 403 без права export и отсутствие файловых заголовков при ошибке.
func TestCardsExportHandler(t *testing.T) {
	exporter := core.Actor{Login: "manager", Role: "Руководитель", Rights: []string{"export"}}

	t.Run("success writes xlsx attachment", func(t *testing.T) {
		var got cards.Search
		svc := stubCardsService{
			exportFn: func(_ context.Context, a core.Actor, s cards.Search) ([]cards.Card, error) {
				if !cards.Can(a, "export") {
					t.Fatal("expected export right")
				}
				got = s
				return []cards.Card{
					{ID: 1, Version: 1, V: cards.Row{"Связь", "9011111111", "89000000000000111111", "10.0.0.1", "МТС", "Модем", "Офис", "", "", "", "Активна", "Запад", "Трекер"}},
				}, nil
			},
		}
		req := httptest.NewRequest(http.MethodPost, "/api/export", strings.NewReader(`{"text":"901","page":4,"size":100}`))
		rec := serveCardsHandler(&exporter, NewCardsHandlers(svc).Export, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if got.Text != "901" || got.Page != 4 || got.Size != 100 {
			t.Fatalf("Search = %#v", got)
		}
		if ct := rec.Header().Get("Content-Type"); ct != cards.ExcelContentType {
			t.Fatalf("Content-Type = %q, want %q", ct, cards.ExcelContentType)
		}
		if cd := rec.Header().Get("Content-Disposition"); cd != "attachment; filename=SIM.xlsx" {
			t.Fatalf("Content-Disposition = %q", cd)
		}
		f, err := excelize.OpenReader(bytes.NewReader(rec.Body.Bytes()))
		if err != nil {
			t.Fatalf("response is not a valid xlsx: %v", err)
		}
		defer f.Close()
		if gotSheets := f.GetSheetList(); !reflect.DeepEqual(gotSheets, []string{"SIM"}) {
			t.Fatalf("sheets = %v", gotSheets)
		}
		rows, err := f.GetRows("SIM")
		if err != nil {
			t.Fatalf("GetRows: %v", err)
		}
		if len(rows) != 2 || !reflect.DeepEqual(rows[0], cards.Fields) || rows[1][1] != "9011111111" {
			t.Fatalf("unexpected xlsx rows: %v", rows)
		}
	})

	t.Run("forbidden without export right", func(t *testing.T) {
		svc := stubCardsService{
			exportFn: func(_ context.Context, a core.Actor, _ cards.Search) ([]cards.Card, error) {
				if !cards.Can(a, "export") {
					return nil, core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
				}
				return nil, nil
			},
		}
		rec := serveCardsHandler(&core.Actor{Login: "guest"}, NewCardsHandlers(svc).Export, httptest.NewRequest(http.MethodPost, "/api/export", strings.NewReader("{}")))
		assertPlainError(t, rec, http.StatusForbidden, "Нет доступа к этой операции\n")
		if rec.Header().Get("Content-Disposition") != "" {
			t.Fatal("error response must not set Content-Disposition")
		}
	})

	t.Run("invalid json and limit error", func(t *testing.T) {
		called := false
		svc := stubCardsService{
			exportFn: func(_ context.Context, _ core.Actor, _ cards.Search) ([]cards.Card, error) {
				called = true
				return nil, core.Problem{Code: 400, Msg: "Уточните фильтр до 100 000 строк"}
			},
		}
		h := NewCardsHandlers(svc)
		rec := serveCardsHandler(&exporter, h.Export, httptest.NewRequest(http.MethodPost, "/api/export", strings.NewReader("{")))
		if called {
			t.Fatal("service must not be called for invalid JSON")
		}
		assertPlainError(t, rec, http.StatusBadRequest, "Неверный формат запроса\n")

		rec = serveCardsHandler(&exporter, h.Export, httptest.NewRequest(http.MethodPost, "/api/export", strings.NewReader("{}")))
		assertPlainError(t, rec, http.StatusBadRequest, "Уточните фильтр до 100 000 строк\n")
		if rec.Header().Get("Content-Disposition") != "" {
			t.Fatal("limit error must not set Content-Disposition")
		}
	})
}

// TestCardsHistoryHandler проверяет GET /api/history: разбор id, видимость карточки,
// привязки SIM, маскирование previous и опциональность поля events.
func TestCardsHistoryHandler(t *testing.T) {
	assigned := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	released := time.Date(2026, 12, 18, 11, 30, 0, 0, time.UTC)

	t.Run("with audit right returns assignments and masked events", func(t *testing.T) {
		var gotID int64
		svc := stubCardsService{
			historyFn: func(_ context.Context, _ core.Actor, id int64) (cards.History, error) {
				gotID = id
				return cards.History{
					Assignments: []cards.Assignment{
						{Phone: "9011111111", ICC: "89000000000000222222", Assigned: released, Released: nil, Actor: "ivanov"},
						{Phone: "9011111111", ICC: "89000000000000111111", Assigned: assigned, Released: &released, Actor: "admin"},
					},
					Events: []cards.HistoryEvent{
						{At: released, Actor: "ivanov", Action: "Изменение", Previous: nil, CurrentVals: []string{"Связь", "9011111111"}},
						{At: assigned, Actor: "admin", Action: "Добавление", Previous: []string{}, CurrentVals: nil},
					},
				}, nil
			},
		}
		actor := core.Actor{Login: "viewer", Dept: "Восток", Rights: []string{"audit"}}
		rec := serveCardsHandler(&actor, NewCardsHandlers(svc).History, httptest.NewRequest(http.MethodGet, "/api/history?id=15", nil))
		if rec.Code != http.StatusOK || gotID != 15 {
			t.Fatalf("status=%d id=%d body=%q", rec.Code, gotID, rec.Body.String())
		}
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		assignments := got["assignments"].([]any)
		if len(assignments) != 2 {
			t.Fatalf("assignments = %v", assignments)
		}
		a0 := assignments[0].(map[string]any)
		if a0["phone"] != "9011111111" || a0["icc"] != "89000000000000222222" || a0["assigned"] != "2026-12-18T11:30:00Z" || a0["released"] != nil || a0["actor"] != "ivanov" {
			t.Fatalf("unexpected active assignment: %v", a0)
		}
		a1 := assignments[1].(map[string]any)
		if a1["released"] != "2026-12-18T11:30:00Z" || a1["assigned"] != "2026-12-17T09:00:00Z" {
			t.Fatalf("unexpected released assignment: %v", a1)
		}
		events := got["events"].([]any)
		e0 := events[0].(map[string]any)
		if e0["previous"] != nil {
			t.Fatalf("masked previous must be null, got %v", e0["previous"])
		}
		if !reflect.DeepEqual(e0["current_vals"], []any{"Связь", "9011111111"}) {
			t.Fatalf("current_vals = %v", e0["current_vals"])
		}
		e1 := events[1].(map[string]any)
		if !reflect.DeepEqual(e1["previous"], []any{}) || e1["current_vals"] != nil {
			t.Fatalf("unexpected second event: %v", e1)
		}
	})

	t.Run("without audit right omits events and empty slices are arrays", func(t *testing.T) {
		svc := stubCardsService{
			historyFn: func(_ context.Context, _ core.Actor, _ int64) (cards.History, error) {
				return cards.History{}, nil
			},
		}
		actor := core.Actor{Login: "viewer"}
		rec := serveCardsHandler(&actor, NewCardsHandlers(svc).History, httptest.NewRequest(http.MethodGet, "/api/history?id=1", nil))
		if rec.Code != http.StatusOK || rec.Body.String() != "{\"assignments\":[]}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}

		withAudit := stubCardsService{
			historyFn: func(_ context.Context, _ core.Actor, _ int64) (cards.History, error) {
				return cards.History{Events: []cards.HistoryEvent{}}, nil
			},
		}
		rec = serveCardsHandler(&core.Actor{Login: "root", Rights: []string{"audit"}}, NewCardsHandlers(withAudit).History, httptest.NewRequest(http.MethodGet, "/api/history?id=1", nil))
		if rec.Code != http.StatusOK || rec.Body.String() != "{\"assignments\":[],\"events\":[]}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
	})

	t.Run("invalid id rejected before service", func(t *testing.T) {
		for _, raw := range []string{"", "abc", "1.5", "99999999999999999999"} {
			called := false
			svc := stubCardsService{
				historyFn: func(_ context.Context, _ core.Actor, _ int64) (cards.History, error) {
					called = true
					return cards.History{}, nil
				},
			}
			rec := serveCardsHandler(&core.Actor{Login: "viewer"}, NewCardsHandlers(svc).History, httptest.NewRequest(http.MethodGet, "/api/history?id="+raw, nil))
			if called {
				t.Fatalf("service called for id=%q", raw)
			}
			assertPlainError(t, rec, http.StatusBadRequest, "Выберите номер\n")
		}
	})

	t.Run("invisible card returns 403", func(t *testing.T) {
		svc := stubCardsService{
			historyFn: func(_ context.Context, _ core.Actor, _ int64) (cards.History, error) {
				return cards.History{}, core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
			},
		}
		rec := serveCardsHandler(&core.Actor{Login: "viewer", Dept: "Восток"}, NewCardsHandlers(svc).History, httptest.NewRequest(http.MethodGet, "/api/history?id=1", nil))
		assertPlainError(t, rec, http.StatusForbidden, "Нет доступа к этой операции\n")
	})
}

// TestCardsAuditHandler проверяет GET /api/audit: разбор page и q, право audit,
// пустой массив и JSON-контракт записей журнала (previous, current_vals, batch).
func TestCardsAuditHandler(t *testing.T) {
	at := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

	t.Run("parses page and q and returns entries", func(t *testing.T) {
		var gotPage int
		var gotQuery string
		batch := "batch-1"
		svc := stubCardsService{
			auditFn: func(_ context.Context, a core.Actor, page int, q string) ([]cards.AuditEntry, error) {
				if !cards.Can(a, "audit") {
					return nil, core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
				}
				gotPage, gotQuery = page, q
				return []cards.AuditEntry{
					{ID: 9, At: at, Actor: "admin", IP: "127.0.0.1", Action: "Импорт", Detail: "9011111111", Previous: nil, CurrentVals: []string{"Связь"}, Batch: &batch},
					{ID: 8, At: at, Actor: "admin", IP: "127.0.0.1", Action: "Справочник", Detail: "Оператор · МТС", Previous: nil, CurrentVals: nil, Batch: nil},
				}, nil
			},
		}
		actor := core.Actor{Login: "admin", Rights: []string{"audit"}}
		rec := serveCardsHandler(&actor, NewCardsHandlers(svc).Audit, httptest.NewRequest(http.MethodGet, "/api/audit?page=2&q=901%25", nil))
		if rec.Code != http.StatusOK || gotPage != 2 || gotQuery != "901%" {
			t.Fatalf("status=%d page=%d q=%q", rec.Code, gotPage, gotQuery)
		}
		var got []map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("entries = %v", got)
		}
		if got[0]["id"] != float64(9) || got[0]["at"] != "2026-12-18T12:00:00Z" || got[0]["batch"] != "batch-1" || got[0]["previous"] != nil || !reflect.DeepEqual(got[0]["current_vals"], []any{"Связь"}) {
			t.Fatalf("unexpected first entry: %v", got[0])
		}
		if got[1]["batch"] != nil || got[1]["current_vals"] != nil {
			t.Fatalf("unexpected second entry: %v", got[1])
		}
	})

	t.Run("non-numeric page defaults to zero", func(t *testing.T) {
		var gotPage int
		svc := stubCardsService{
			auditFn: func(_ context.Context, _ core.Actor, page int, _ string) ([]cards.AuditEntry, error) {
				gotPage = page
				return nil, nil
			},
		}
		rec := serveCardsHandler(&core.Actor{Login: "admin", Rights: []string{"audit"}}, NewCardsHandlers(svc).Audit, httptest.NewRequest(http.MethodGet, "/api/audit?page=abc", nil))
		if rec.Code != http.StatusOK || gotPage != 0 || rec.Body.String() != "[]\n" {
			t.Fatalf("status=%d page=%d body=%q", rec.Code, gotPage, rec.Body.String())
		}
	})

	t.Run("forbidden without audit right", func(t *testing.T) {
		svc := stubCardsService{
			auditFn: func(_ context.Context, a core.Actor, _ int, _ string) ([]cards.AuditEntry, error) {
				if !cards.Can(a, "audit") {
					return nil, core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
				}
				return nil, nil
			},
		}
		rec := serveCardsHandler(&core.Actor{Login: "viewer"}, NewCardsHandlers(svc).Audit, httptest.NewRequest(http.MethodGet, "/api/audit", nil))
		assertPlainError(t, rec, http.StatusForbidden, "Нет доступа к этой операции\n")
	})
}

// TestCardsCatalogHandler проверяет GET /api/catalog: строковые ключи справочников,
// пустые массивы даже при неполной карте и ошибки сервиса.
func TestCardsCatalogHandler(t *testing.T) {
	actor := core.Actor{Login: "ivanov", Dept: "Запад"}

	t.Run("returns string keys and arrays", func(t *testing.T) {
		svc := stubCardsService{
			catalogFn: func(_ context.Context, a core.Actor) (cards.Catalog, error) {
				return cards.Catalog{
					4:  {{Name: "МТС"}, {Name: "Теле2"}},
					5:  {},
					6:  {{Name: "Офис"}},
					11: nil,
					12: {{Name: "Трекер"}},
				}, nil
			},
		}
		rec := serveCardsHandler(&actor, NewCardsHandlers(svc).Catalog, httptest.NewRequest(http.MethodGet, "/api/catalog", nil))
		want := "{\"11\":[],\"12\":[{\"name\":\"Трекер\"}],\"4\":[{\"name\":\"МТС\"},{\"name\":\"Теле2\"}],\"5\":[],\"6\":[{\"name\":\"Офис\"}]}\n"
		if rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Fatalf("status=%d body=%q, want %q", rec.Code, rec.Body.String(), want)
		}
	})

	t.Run("nil catalog still returns all keys as empty arrays", func(t *testing.T) {
		svc := stubCardsService{
			catalogFn: func(_ context.Context, _ core.Actor) (cards.Catalog, error) {
				return nil, nil
			},
		}
		rec := serveCardsHandler(&actor, NewCardsHandlers(svc).Catalog, httptest.NewRequest(http.MethodGet, "/api/catalog", nil))
		want := "{\"11\":[],\"12\":[],\"4\":[],\"5\":[],\"6\":[]}\n"
		if rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Fatalf("status=%d body=%q, want %q", rec.Code, rec.Body.String(), want)
		}
	})
}

// TestCardsRoutesWithStubService проверяет сквозную маршрутизацию всех 7 read-маршрутов
// cards: requireAuth загружает актора, а новые HTTP-обработчики вызывают подменённый
// CardsService с актором и IP клиента; без сеанса возвращается 401 до вызова сервиса.
func TestCardsRoutesWithStubService(t *testing.T) {
	sessionRow := [][]driver.Value{{"operator", "Оператор", "Запад", "{edit}", false}}
	useStubDB(t, &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
		"UPDATE sessions SET seen=now()": sessionRow,
	}})

	var gotActors []core.Actor
	record := func(a core.Actor) {
		gotActors = append(gotActors, a)
	}
	svc := stubCardsService{
		summaryFn: func(_ context.Context, a core.Actor) (cards.Summary, error) {
			record(a)
			return cards.Summary{Status: []cards.LabelCount{}, Carriers: []cards.LabelCount{}, Tariffs: []cards.LabelCount{}}, nil
		},
		valuesFn: func(_ context.Context, a core.Actor, _ int, _ string) ([]cards.ValueOption, error) {
			record(a)
			return []cards.ValueOption{}, nil
		},
		queryFn: func(_ context.Context, a core.Actor, _ cards.Search) (cards.CardPage, error) {
			record(a)
			return cards.CardPage{Items: []cards.Card{}}, nil
		},
		exportFn: func(_ context.Context, a core.Actor, _ cards.Search) ([]cards.Card, error) {
			record(a)
			return []cards.Card{}, nil
		},
		historyFn: func(_ context.Context, a core.Actor, _ int64) (cards.History, error) {
			record(a)
			return cards.History{Assignments: []cards.Assignment{}}, nil
		},
		auditFn: func(_ context.Context, a core.Actor, _ int, _ string) ([]cards.AuditEntry, error) {
			record(a)
			return []cards.AuditEntry{}, nil
		},
		catalogFn: func(_ context.Context, a core.Actor) (cards.Catalog, error) {
			record(a)
			return cards.Catalog{}, nil
		},
	}
	h := httpapi.Chain(newMux(testAssets(), apiRoutesWithServices(nil, svc, nil, nil)),
		httpapi.SecurityHeaders,
		httpapi.RecoverPanicsWith(httpapi.WithErrorMapper(core.MapError)),
	)

	endpoints := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/summary", ""},
		{http.MethodGet, "/api/values?col=1&q=90", ""},
		{http.MethodPost, "/api/query", `{}`},
		{http.MethodPost, "/api/export", `{}`},
		{http.MethodGet, "/api/history?id=1", ""},
		{http.MethodGet, "/api/audit?page=0", ""},
		{http.MethodGet, "/api/catalog", ""},
	}
	for _, ep := range endpoints {
		t.Run(ep.method+" "+ep.path, func(t *testing.T) {
			gotActors = nil
			req := newAuthTestRequest(ep.method, ep.path, ep.body, "session-raw")
			req.RemoteAddr = "198.51.100.77:4321"
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
			}
			if len(gotActors) != 1 || gotActors[0].Login != "operator" || gotActors[0].Dept != "Запад" || gotActors[0].IP != "198.51.100.77" {
				t.Fatalf("actors = %#v", gotActors)
			}

			unauth := newAuthTestRequest(ep.method, ep.path, ep.body, "")
			rec = httptest.NewRecorder()
			h.ServeHTTP(rec, unauth)
			assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
			if len(gotActors) != 1 {
				t.Fatal("service must not be called without a session")
			}
		})
	}
}

// TestCardsServiceQueryAndExportFlows проверяет реальный cards.Service через HTTP-стек
// с БД-заглушкой: нормализацию пагинации, SQL и аргументы, лимит 100 000 строк и аудит экспорта.
func TestCardsServiceQueryAndExportFlows(t *testing.T) {
	sessionRow := [][]driver.Value{{"manager", "Руководитель", "Запад", "{export}", false}}
	vals := pgTextArray("Связь", "9011111111", "89000000000000111111", "10.0.0.1", "МТС", "Модем", "Офис", "", "", "", "Активна", "Запад", "Трекер")

	t.Run("query normalizes pagination and binds filters", func(t *testing.T) {
		cases := []struct {
			name       string
			body       string
			wantLimit  string
			wantDept   string
			wantLike   string
			wantOffset string
		}{
			{name: "zero defaults", body: `{"text":" 90%_ "}`, wantLimit: "LIMIT 50 OFFSET 0", wantDept: "Запад", wantLike: "%90\\%\\_%"},
			{name: "custom size and page", body: `{"page":3,"size":25}`, wantLimit: "LIMIT 25 OFFSET 75", wantDept: "Запад"},
			{name: "out of range reset", body: `{"page":-4,"size":500}`, wantLimit: "LIMIT 50 OFFSET 0", wantDept: "Запад"},
			{name: "page too large reset", body: `{"page":200001,"size":200}`, wantLimit: "LIMIT 200 OFFSET 0", wantDept: "Запад"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
					"UPDATE sessions SET seen=now()":            sessionRow,
					"SELECT count(*) FROM phone_numbers":        {{int64(1)}},
					"SELECT id,version,vals FROM phone_numbers": {{int64(11), int64(4), vals}},
				}}
				useStubDB(t, cfg)
				req := newAuthTestRequest(http.MethodPost, "/api/query", tc.body, "tok")
				rec := httptest.NewRecorder()
				Handler(testAssets()).ServeHTTP(rec, req)
				if rec.Code != http.StatusOK {
					t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
				}
				var page struct {
					Total int64 `json:"total"`
					Items []struct {
						ID      int64    `json:"ID"`
						Version int64    `json:"Version"`
						V       []string `json:"V"`
					} `json:"items"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
					t.Fatalf("unmarshal: %v", err)
				}
				if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != 11 || page.Items[0].Version != 4 || !reflect.DeepEqual(page.Items[0].V[1], "9011111111") {
					t.Fatalf("unexpected page: %+v", page)
				}
				queries := cfg.recordedQueries()
				var countCall, selectCall *stubCall
				for i := range queries {
					q := &queries[i]
					if strings.Contains(q.query, "SELECT count(*)") {
						countCall = q
					}
					if strings.Contains(q.query, "SELECT id,version,vals") {
						selectCall = q
					}
				}
				if countCall == nil || selectCall == nil {
					t.Fatalf("missing queries: %+v", queries)
				}
				if !strings.Contains(selectCall.query, tc.wantLimit) {
					t.Errorf("select query = %q, want %q", selectCall.query, tc.wantLimit)
				}
				if len(selectCall.args) == 0 || selectCall.args[0] != tc.wantDept {
					t.Errorf("dept arg = %v, want %q", selectCall.args, tc.wantDept)
				}
				if tc.wantLike != "" {
					if len(selectCall.args) != 2 || selectCall.args[1] != tc.wantLike || !strings.Contains(selectCall.query, "sim_search(vals) LIKE lower($2)") {
						t.Errorf("search args = %v, query = %q", selectCall.args, selectCall.query)
					}
				}
				if !reflect.DeepEqual(countCall.args, selectCall.args) {
					t.Errorf("count args %v != select args %v", countCall.args, selectCall.args)
				}
			})
		}
	})

	t.Run("query rejects invalid filter requests", func(t *testing.T) {
		useStubDB(t, &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
			"UPDATE sessions SET seen=now()": sessionRow,
		}})
		cases := []struct {
			body string
			want string
		}{
			{`{"filters":[{"col":13,"op":"eq","value":"x"}]}`, "Неизвестный столбец\n"},
			{`{"filters":[{"col":1,"op":"unknown"}]}`, "Неизвестный фильтр\n"},
			{`{"sort":[{"col":-1}]}`, "Неизвестный столбец\n"},
			{`{"sort":[{"col":1},{"col":1},{"col":1},{"col":1},{"col":1},{"col":1},{"col":1},{"col":1},{"col":1},{"col":1},{"col":1},{"col":1},{"col":1},{"col":1}]}`, "Слишком много условий\n"},
		}
		for _, tc := range cases {
			rec := httptest.NewRecorder()
			Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPost, "/api/query", tc.body, "tok"))
			assertPlainError(t, rec, http.StatusBadRequest, tc.want)
		}
	})

	t.Run("export over limit does not select or audit", func(t *testing.T) {
		cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
			"UPDATE sessions SET seen=now()":     sessionRow,
			"SELECT count(*) FROM phone_numbers": {{int64(100001)}},
		}}
		useStubDB(t, cfg)
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPost, "/api/export", `{}`, "tok"))
		assertPlainError(t, rec, http.StatusBadRequest, "Уточните фильтр до 100 000 строк\n")
		for _, q := range cfg.recordedQueries() {
			if strings.Contains(q.query, "SELECT id,version,vals") {
				t.Fatal("must not select rows when total > 100000")
			}
		}
		if len(cfg.recordedExecs()) != 0 {
			t.Fatalf("must not audit rejected export: %+v", cfg.recordedExecs())
		}
	})

	t.Run("export within limit selects without offset and audits", func(t *testing.T) {
		cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
			"UPDATE sessions SET seen=now()":            sessionRow,
			"SELECT count(*) FROM phone_numbers":        {{int64(1)}},
			"SELECT id,version,vals FROM phone_numbers": {{int64(11), int64(4), vals}},
		}}
		useStubDB(t, cfg)
		req := newAuthTestRequest(http.MethodPost, "/api/export", `{"page":5,"size":10}`, "tok")
		req.RemoteAddr = "203.0.113.40:5555"
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Disposition") != "attachment; filename=SIM.xlsx" {
			t.Fatalf("status=%d headers=%v", rec.Code, rec.Header())
		}
		queries := cfg.recordedQueries()
		foundSelect := false
		for _, q := range queries {
			if strings.Contains(q.query, "SELECT id,version,vals") {
				foundSelect = true
				if !strings.Contains(q.query, "ORDER BY id DESC LIMIT 100000") || strings.Contains(q.query, "OFFSET") {
					t.Errorf("export query = %q", q.query)
				}
			}
		}
		if !foundSelect {
			t.Fatal("export select not executed")
		}
		execs := cfg.recordedExecs()
		if len(execs) != 1 || !strings.Contains(execs[0].query, "INSERT INTO audit_log") {
			t.Fatalf("expected 1 audit insert, got %+v", execs)
		}
		wantArgs := []any{"manager", "203.0.113.40", "Экспорт Excel", "1", "Запад"}
		if !reflect.DeepEqual(execs[0].args, wantArgs) {
			t.Fatalf("audit args = %v, want %v", execs[0].args, wantArgs)
		}
	})

	t.Run("export without right returns 403", func(t *testing.T) {
		cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
			"UPDATE sessions SET seen=now()": {{"viewer", "Наблюдатель", "", "{}", false}},
		}}
		useStubDB(t, cfg)
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPost, "/api/export", `{}`, "tok"))
		assertPlainError(t, rec, http.StatusForbidden, "Нет доступа к этой операции\n")
	})
}

// TestCardsServiceSummaryValuesCatalogFlows проверяет реальные Summary, Values и Catalog
// через HTTP-стек с БД-заглушкой: области видимости и опциональность аудита.
func TestCardsServiceSummaryValuesCatalogFlows(t *testing.T) {
	t.Run("summary skips audit without right and includes with right", func(t *testing.T) {
		at := time.Date(2026, 12, 18, 8, 0, 0, 0, time.UTC)
		for _, tc := range []struct {
			name       string
			rights     string
			wantEvents bool
		}{
			{name: "viewer", rights: "{}", wantEvents: false},
			{name: "auditor", rights: "{audit}", wantEvents: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
					"UPDATE sessions SET seen=now()": {{"user", "Роль", "Запад", tc.rights, false}},
					"SELECT status AS label":         {{"Активна", int64(3)}},
					"SELECT carrier AS label":        {},
					"SELECT tariff AS label":         {{"Модем", int64(3)}},
					"FROM audit_log":                 {{at, "admin", "Вход", ""}},
				}}
				useStubDB(t, cfg)
				rec := httptest.NewRecorder()
				Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodGet, "/api/summary", "", "tok"))
				if rec.Code != http.StatusOK {
					t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
				}
				var got map[string]any
				if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
					t.Fatalf("unmarshal: %v", err)
				}
				if !reflect.DeepEqual(got["carriers"], []any{}) {
					t.Fatalf("carriers = %v, want []", got["carriers"])
				}
				_, hasEvents := got["events"]
				if hasEvents != tc.wantEvents {
					t.Fatalf("events presence = %t, want %t (body=%s)", hasEvents, tc.wantEvents, rec.Body.String())
				}
				auditQueried := false
				for _, q := range cfg.recordedQueries() {
					if strings.Contains(q.query, "SELECT status AS label") && (len(q.args) != 1 || q.args[0] != "Запад") {
						t.Errorf("summary dept arg = %v", q.args)
					}
					if strings.Contains(q.query, "FROM audit_log") {
						auditQueried = true
					}
				}
				if auditQueried != tc.wantEvents {
					t.Fatalf("audit queried = %t, want %t", auditQueried, tc.wantEvents)
				}
			})
		}
	})

	t.Run("values binds dept and escaped pattern", func(t *testing.T) {
		cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
			"UPDATE sessions SET seen=now()": {{"user", "Роль", "Запад", "{}", false}},
			"SELECT DISTINCT coalesce(phone": {{"9011111111"}},
		}}
		useStubDB(t, cfg)
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodGet, "/api/values?col=1&q=90%25_5c%5C", "", "tok"))
		if rec.Code != http.StatusOK || rec.Body.String() != "[{\"v\":\"9011111111\"}]\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		queries := cfg.recordedQueries()
		last := queries[len(queries)-1]
		if len(last.args) != 2 || last.args[0] != "Запад" || last.args[1] != `%90\%\_5c\\%` {
			t.Fatalf("values args = %v", last.args)
		}
	})

	t.Run("catalog global reads tables and scoped reads phone_numbers", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			dept      string
			wantTable string
		}{
			{name: "global", dept: "", wantTable: "FROM operators WHERE name<>''"},
			{name: "scoped", dept: "Запад", wantTable: "SELECT DISTINCT carrier AS name FROM phone_numbers WHERE dept=$1"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
					"UPDATE sessions SET seen=now()": {{"user", "Роль", tc.dept, "{}", false}},
				}}
				useStubDB(t, cfg)
				rec := httptest.NewRecorder()
				Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodGet, "/api/catalog", "", "tok"))
				if rec.Code != http.StatusOK || rec.Body.String() != "{\"11\":[],\"12\":[],\"4\":[],\"5\":[],\"6\":[]}\n" {
					t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
				}
				queries := cfg.recordedQueries()
				if len(queries) != 6 {
					t.Fatalf("expected 1 session + 5 catalog queries, got %d", len(queries))
				}
				found := false
				for _, q := range queries[1:] {
					if strings.Contains(q.query, tc.wantTable) {
						found = true
					}
				}
				if !found {
					t.Fatalf("expected catalog query containing %q, got %+v", tc.wantTable, queries[1:])
				}
			})
		}
	})
}

// TestCardsServiceHistoryAndAuditFlows проверяет реальные History и Audit через HTTP-стек
// с БД-заглушкой: проверку видимости, маскирование previous и пагинацию LIMIT 51.
func TestCardsServiceHistoryAndAuditFlows(t *testing.T) {
	at := time.Date(2026, 12, 18, 9, 30, 0, 0, time.UTC)
	vals := pgTextArray("Связь", "9011111111", "", "", "", "", "", "", "", "", "Активна", "Восток", "")

	t.Run("history invisible card returns 403 without loading rows", func(t *testing.T) {
		cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
			"UPDATE sessions SET seen=now()":            {{"viewer", "Наблюдатель", "Запад", "{}", false}},
			"SELECT EXISTS(SELECT 1 FROM phone_numbers": {{false}},
		}}
		useStubDB(t, cfg)
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodGet, "/api/history?id=5", "", "tok"))
		assertPlainError(t, rec, http.StatusForbidden, "Нет доступа к этой операции\n")
		if len(cfg.recordedQueries()) != 2 {
			t.Fatalf("unexpected extra queries: %+v", cfg.recordedQueries())
		}
	})

	t.Run("history masks previous for other department", func(t *testing.T) {
		cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
			"UPDATE sessions SET seen=now()":            {{"viewer", "Наблюдатель", "Восток", "{audit}", false}},
			"SELECT EXISTS(SELECT 1 FROM phone_numbers": {{true}},
			"FROM sim_assignments": {
				{"9011111111", "89000000000000222222", at, nil, "admin"},
				{"9011111111", "89000000000000111111", at, at, "admin"},
			},
			"FROM audit_log WHERE number_id=$1": {
				{at, "admin", "Изменение", nil, vals},
				{at, "admin", "Добавление", vals, vals},
			},
		}}
		useStubDB(t, cfg)
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodGet, "/api/history?id=5", "", "tok"))
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		var got struct {
			Assignments []map[string]any `json:"assignments"`
			Events      []map[string]any `json:"events"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if len(got.Assignments) != 2 || got.Assignments[0]["released"] != nil || got.Assignments[1]["released"] != "2026-12-18T09:30:00Z" {
			t.Fatalf("assignments = %v", got.Assignments)
		}
		if len(got.Events) != 2 || got.Events[0]["previous"] != nil || got.Events[1]["previous"] == nil {
			t.Fatalf("events = %v", got.Events)
		}
		for _, q := range cfg.recordedQueries()[1:] {
			if len(q.args) != 2 || q.args[0] != int64(5) || q.args[1] != "Восток" {
				t.Errorf("history args = %v", q.args)
			}
		}
	})

	t.Run("audit requires right and paginates by 50 with limit 51", func(t *testing.T) {
		batch := "b-1"
		for _, tc := range []struct {
			name      string
			rawPage   string
			wantOff   int64
			wantRight string
		}{
			{name: "negative page reset", rawPage: "-3", wantOff: 0, wantRight: "{audit}"},
			{name: "second page", rawPage: "1", wantOff: 50, wantRight: "{audit}"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
					"UPDATE sessions SET seen=now()": {{"admin", "Администратор", "", tc.wantRight, false}},
					"FROM (SELECT id,at,actor": {
						{int64(12), at, "admin", "127.0.0.1", "Импорт", "9011111111", nil, vals, batch},
						{int64(11), at, "admin", "127.0.0.1", "Вход", "", nil, nil, nil},
					},
				}}
				useStubDB(t, cfg)
				rec := httptest.NewRecorder()
				Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodGet, "/api/audit?page="+tc.rawPage+"&q=90%25", "", "tok"))
				if rec.Code != http.StatusOK {
					t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
				}
				queries := cfg.recordedQueries()
				last := queries[len(queries)-1]
				if !strings.Contains(last.query, "LIMIT 51 OFFSET $3") || !strings.Contains(last.query, "CASE WHEN $1='' OR previous[12]=$1 THEN previous END") {
					t.Errorf("audit query = %q", last.query)
				}
				if len(last.args) != 3 || last.args[0] != "" || last.args[1] != "%90\\%%" || last.args[2] != tc.wantOff {
					t.Errorf("audit args = %v", last.args)
				}
				var got []map[string]any
				if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
					t.Fatalf("unmarshal: %v", err)
				}
				if len(got) != 2 || got[0]["batch"] != "b-1" || got[1]["batch"] != nil || got[0]["previous"] != nil {
					t.Fatalf("audit json = %v", got)
				}
			})
		}

		useStubDB(t, &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
			"UPDATE sessions SET seen=now()": {{"viewer", "Наблюдатель", "", "{}", false}},
		}})
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodGet, "/api/audit", "", "tok"))
		assertPlainError(t, rec, http.StatusForbidden, "Нет доступа к этой операции\n")
	})
}

// pgTextArray кодирует строки в литерал PostgreSQL text[] для тестового драйвера
// database/sql, чтобы pq.Array корректно разобрал значения при Scan.
func pgTextArray(vals ...string) string {
	var b strings.Builder
	b.WriteByte('{')
	for i, v := range vals {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('"')
		for _, r := range v {
			if r == '"' || r == '\\' {
				b.WriteByte('\\')
			}
			b.WriteRune(r)
		}
		b.WriteByte('"')
	}
	b.WriteByte('}')
	return b.String()
}

// Проверка соответствия stubCardsService интерфейсу CardsService на этапе компиляции.
var _ CardsService = stubCardsService{}
