package server

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anton-dev-telecom/sim-registry/internal/cards"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
)

// writeTestRow возвращает корректную строку карточки для HTTP-тестов записи.
func writeTestRow(dept string) cards.Row {
	return cards.Row{
		"Связь", "9011111111", "89000000000000111111", "10.0.0.1",
		"МТС", "Модем", "Офис", "", "Примечание", "", "Активна", dept, "Трекер",
	}
}

// cardRequestBody кодирует карточку в JSON-тело запросов POST/PUT /api/cards.
func cardRequestBody(t *testing.T, id, version int64, row cards.Row) string {
	t.Helper()
	body, err := json.Marshal(struct {
		ID      int64     `json:"ID"`
		Version int64     `json:"Version"`
		V       cards.Row `json:"V"`
	}{ID: id, Version: version, V: row})
	if err != nil {
		t.Fatalf("marshal card: %v", err)
	}
	return string(body)
}

// bulkRequestBody кодирует параметры массовой правки в JSON-тело POST /api/bulk.
func bulkRequestBody(t *testing.T, list []cards.Card, field int, value string) string {
	t.Helper()
	body, err := json.Marshal(struct {
		Cards []cards.Card `json:"cards"`
		Field int          `json:"field"`
		Value string       `json:"value"`
	}{Cards: list, Field: field, Value: value})
	if err != nil {
		t.Fatalf("marshal bulk: %v", err)
	}
	return string(body)
}

// TestCardsSaveHandler проверяет POST/PUT /api/cards с заглушкой сервиса:
// разбор DTO, признак создания/изменения, ошибки JSON/прав/данных/версии и
// JSON-ответ {}.
func TestCardsSaveHandler(t *testing.T) {
	actor := core.Actor{Login: "ivanov", Dept: "Запад", Rights: []string{"create", "edit"}}
	row := writeTestRow("Запад")

	t.Run("post creates card", func(t *testing.T) {
		var got cards.Card
		var gotActor core.Actor
		var gotUpdate bool
		svc := stubCardsService{saveFn: func(_ context.Context, a core.Actor, c cards.Card, update bool) error {
			gotActor, got, gotUpdate = a, c, update
			return nil
		}}
		req := httptest.NewRequest(http.MethodPost, "/api/cards", strings.NewReader(cardRequestBody(t, 0, 0, row)))
		req.RemoteAddr = "203.0.113.5:1234"
		rec := serveCardsHandler(&actor, NewCardsHandlers(svc).Save, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
			t.Fatalf("Content-Type = %q", ct)
		}
		if gotActor.Login != "ivanov" || gotActor.Dept != "Запад" || gotActor.IP != "203.0.113.5" {
			t.Fatalf("actor = %#v", gotActor)
		}
		if gotUpdate || got.ID != 0 || got.Version != 0 || got.V != row {
			t.Fatalf("card = %#v update=%t", got, gotUpdate)
		}
	})

	t.Run("put updates card", func(t *testing.T) {
		var got cards.Card
		var gotUpdate bool
		svc := stubCardsService{saveFn: func(_ context.Context, _ core.Actor, c cards.Card, update bool) error {
			got, gotUpdate = c, update
			return nil
		}}
		rec := serveCardsHandler(&actor, NewCardsHandlers(svc).Save,
			httptest.NewRequest(http.MethodPut, "/api/cards", strings.NewReader(cardRequestBody(t, 7, 3, row))))
		if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if !gotUpdate || got.ID != 7 || got.Version != 3 || got.V != row {
			t.Fatalf("card = %#v update=%t", got, gotUpdate)
		}
	})

	t.Run("invalid json rejected before service", func(t *testing.T) {
		for _, body := range []string{"{", `{"ID":"abc"}`} {
			called := false
			svc := stubCardsService{saveFn: func(_ context.Context, _ core.Actor, _ cards.Card, _ bool) error {
				called = true
				return nil
			}}
			rec := serveCardsHandler(&actor, NewCardsHandlers(svc).Save,
				httptest.NewRequest(http.MethodPost, "/api/cards", strings.NewReader(body)))
			if called {
				t.Fatalf("service called for invalid json %q", body)
			}
			assertPlainError(t, rec, http.StatusBadRequest, "Неверный формат запроса\n")
		}
	})

	t.Run("service errors mapped", func(t *testing.T) {
		cases := []struct {
			name       string
			err        error
			wantStatus int
			wantBody   string
		}{
			{"version conflict", core.Problem{Code: 409, Msg: "Карточка изменилась или недоступна. Обновите список."}, http.StatusConflict, "Карточка изменилась или недоступна. Обновите список.\n"},
			{"row count conflict", core.Problem{Code: 409, Msg: "Карточки изменились. Обновите список, изменения не сохранены."}, http.StatusConflict, "Карточки изменились. Обновите список, изменения не сохранены.\n"},
			{"clean error", core.Problem{Code: 400, Msg: "Проверьте статус"}, http.StatusBadRequest, "Проверьте статус\n"},
			{"forbidden", core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}, http.StatusForbidden, "Нет доступа к этой операции\n"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				svc := stubCardsService{saveFn: func(_ context.Context, _ core.Actor, _ cards.Card, _ bool) error {
					return tc.err
				}}
				rec := serveCardsHandler(&actor, NewCardsHandlers(svc).Save,
					httptest.NewRequest(http.MethodPut, "/api/cards", strings.NewReader(cardRequestBody(t, 7, 3, row))))
				assertPlainError(t, rec, tc.wantStatus, tc.wantBody)
			})
		}
	})

	t.Run("missing actor returns 401", func(t *testing.T) {
		called := false
		svc := stubCardsService{saveFn: func(_ context.Context, _ core.Actor, _ cards.Card, _ bool) error {
			called = true
			return nil
		}}
		rec := serveCardsHandler(nil, NewCardsHandlers(svc).Save,
			httptest.NewRequest(http.MethodPost, "/api/cards", strings.NewReader(cardRequestBody(t, 0, 0, row))))
		if called {
			t.Fatal("service must not be called without actor")
		}
		assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
	})
}

// TestCardsBulkHandler проверяет POST /api/bulk с заглушкой сервиса: разбор
// DTO, ответ {}, ошибки JSON, прав и валидации.
func TestCardsBulkHandler(t *testing.T) {
	actor := core.Actor{Login: "ivanov", Dept: "Запад", Rights: []string{"edit"}}
	row := writeTestRow("Запад")
	body := bulkRequestBody(t, []cards.Card{{ID: 7, Version: 3, V: row}}, 4, "МТС")

	t.Run("maps request to bulk input", func(t *testing.T) {
		var got cards.BulkInput
		var gotActor core.Actor
		svc := stubCardsService{bulkFn: func(_ context.Context, a core.Actor, in cards.BulkInput) error {
			gotActor, got = a, in
			return nil
		}}
		rec := serveCardsHandler(&actor, NewCardsHandlers(svc).Bulk,
			httptest.NewRequest(http.MethodPost, "/api/bulk", strings.NewReader(body)))
		if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if gotActor.Login != "ivanov" || gotActor.Dept != "Запад" {
			t.Fatalf("actor = %#v", gotActor)
		}
		if len(got.Cards) != 1 || got.Cards[0].ID != 7 || got.Cards[0].Version != 3 || got.Cards[0].V != row || got.Field != 4 || got.Value != "МТС" {
			t.Fatalf("bulk input = %#v", got)
		}
	})

	t.Run("invalid json rejected before service", func(t *testing.T) {
		called := false
		svc := stubCardsService{bulkFn: func(_ context.Context, _ core.Actor, _ cards.BulkInput) error {
			called = true
			return nil
		}}
		rec := serveCardsHandler(&actor, NewCardsHandlers(svc).Bulk,
			httptest.NewRequest(http.MethodPost, "/api/bulk", strings.NewReader("{")))
		if called {
			t.Fatal("service must not be called for invalid json")
		}
		assertPlainError(t, rec, http.StatusBadRequest, "Неверный формат запроса\n")
	})

	t.Run("service errors mapped", func(t *testing.T) {
		cases := []struct {
			name       string
			err        error
			wantStatus int
			wantBody   string
		}{
			{"forbidden", core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}, http.StatusForbidden, "Нет доступа к этой операции\n"},
			{"invalid field or count", core.Problem{Code: 400, Msg: "Выберите от 1 до 500 строк и допустимое поле"}, http.StatusBadRequest, "Выберите от 1 до 500 строк и допустимое поле\n"},
			{"version conflict", core.Problem{Code: 409, Msg: "Карточка изменилась или недоступна. Обновите список."}, http.StatusConflict, "Карточка изменилась или недоступна. Обновите список.\n"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				svc := stubCardsService{bulkFn: func(_ context.Context, _ core.Actor, _ cards.BulkInput) error {
					return tc.err
				}}
				rec := serveCardsHandler(&actor, NewCardsHandlers(svc).Bulk,
					httptest.NewRequest(http.MethodPost, "/api/bulk", strings.NewReader(body)))
				assertPlainError(t, rec, tc.wantStatus, tc.wantBody)
			})
		}
	})

	t.Run("missing actor returns 401", func(t *testing.T) {
		called := false
		svc := stubCardsService{bulkFn: func(_ context.Context, _ core.Actor, _ cards.BulkInput) error {
			called = true
			return nil
		}}
		rec := serveCardsHandler(nil, NewCardsHandlers(svc).Bulk,
			httptest.NewRequest(http.MethodPost, "/api/bulk", strings.NewReader(body)))
		if called {
			t.Fatal("service must not be called without actor")
		}
		assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
	})
}

// TestCardsCatalogMutateHandler проверяет POST/DELETE /api/catalog с заглушкой
// сервиса: проверку глобального права до разбора тела, передачу метода и DTO,
// ответ {} и маппинг ошибок.
func TestCardsCatalogMutateHandler(t *testing.T) {
	actor := core.Actor{Login: "admin", Rights: []string{"catalog"}}

	t.Run("post and delete pass method and input", func(t *testing.T) {
		for _, method := range []string{http.MethodPost, http.MethodDelete} {
			t.Run(method, func(t *testing.T) {
				var gotMethod string
				var gotInput cards.CatalogInput
				var gotActor core.Actor
				svc := stubCardsService{catalogMutateFn: func(_ context.Context, a core.Actor, m string, in cards.CatalogInput) error {
					gotActor, gotMethod, gotInput = a, m, in
					return nil
				}}
				req := httptest.NewRequest(method, "/api/catalog", strings.NewReader(`{"col":4,"name":" МТС "}`))
				rec := serveCardsHandler(&actor, NewCardsHandlers(svc).CatalogMutate, req)
				if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
					t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
				}
				if gotActor.Login != "admin" || gotMethod != method || gotInput.Col != 4 || gotInput.Name != " МТС " {
					t.Fatalf("actor=%#v method=%q input=%#v", gotActor, gotMethod, gotInput)
				}
			})
		}
	})

	t.Run("global right checked before body decoding", func(t *testing.T) {
		cases := []struct {
			name  string
			actor core.Actor
		}{
			{"missing right", core.Actor{Login: "user"}},
			{"department scoped with right", core.Actor{Login: "operator", Dept: "Запад", Rights: []string{"catalog"}}},
			{"department scoped with wildcard", core.Actor{Login: "operator", Dept: "Запад", Rights: []string{"*"}}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				called := false
				svc := stubCardsService{catalogMutateFn: func(_ context.Context, _ core.Actor, _ string, _ cards.CatalogInput) error {
					called = true
					return nil
				}}
				rec := serveCardsHandler(&tc.actor, NewCardsHandlers(svc).CatalogMutate,
					httptest.NewRequest(http.MethodPost, "/api/catalog", strings.NewReader("{")))
				if called {
					t.Fatal("service must not be called without global catalog right")
				}
				assertPlainError(t, rec, http.StatusForbidden, "Нет доступа к этой операции\n")
			})
		}
	})

	t.Run("invalid json and service errors mapped", func(t *testing.T) {
		called := false
		svc := stubCardsService{catalogMutateFn: func(_ context.Context, _ core.Actor, _ string, _ cards.CatalogInput) error {
			called = true
			return nil
		}}
		rec := serveCardsHandler(&actor, NewCardsHandlers(svc).CatalogMutate,
			httptest.NewRequest(http.MethodPost, "/api/catalog", strings.NewReader("{")))
		if called {
			t.Fatal("service must not be called for invalid json")
		}
		assertPlainError(t, rec, http.StatusBadRequest, "Неверный формат запроса\n")

		for _, tc := range []struct {
			name       string
			err        error
			wantStatus int
			wantBody   string
		}{
			{"invalid catalog input", core.Problem{Code: 400, Msg: "Проверьте название"}, http.StatusBadRequest, "Проверьте название\n"},
			{"forbidden", core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}, http.StatusForbidden, "Нет доступа к этой операции\n"},
			{"conflict", core.Problem{Code: 409, Msg: core.ErrMsgConflict}, http.StatusConflict, core.ErrMsgConflict + "\n"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				failing := stubCardsService{catalogMutateFn: func(_ context.Context, _ core.Actor, _ string, _ cards.CatalogInput) error {
					return tc.err
				}}
				rec := serveCardsHandler(&actor, NewCardsHandlers(failing).CatalogMutate,
					httptest.NewRequest(http.MethodDelete, "/api/catalog", strings.NewReader(`{"col":4,"name":"МТС"}`)))
				assertPlainError(t, rec, tc.wantStatus, tc.wantBody)
			})
		}
	})

	t.Run("missing actor returns 401", func(t *testing.T) {
		called := false
		svc := stubCardsService{catalogMutateFn: func(_ context.Context, _ core.Actor, _ string, _ cards.CatalogInput) error {
			called = true
			return nil
		}}
		rec := serveCardsHandler(nil, NewCardsHandlers(svc).CatalogMutate,
			httptest.NewRequest(http.MethodPost, "/api/catalog", strings.NewReader(`{"col":4,"name":"МТС"}`)))
		if called {
			t.Fatal("service must not be called without actor")
		}
		assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
	})
}

// TestCardsWriteRoutesWithStubService проверяет сквозную маршрутизацию 5
// write-маршрутов cards/catalog: requireAuth загружает актора, новые обработчики
// вызывают подменённый CardsService с актором и IP клиента, без сеанса — 401.
func TestCardsWriteRoutesWithStubService(t *testing.T) {
	sessionRow := [][]driver.Value{{"operator", "Оператор", "", "{edit,catalog}", false}}
	useStubDB(t, &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
		"UPDATE sessions SET seen=now()": sessionRow,
	}})

	var calls []string
	var gotActors []core.Actor
	record := func(label string, a core.Actor) {
		calls = append(calls, label)
		gotActors = append(gotActors, a)
	}
	svc := stubCardsService{
		saveFn: func(_ context.Context, a core.Actor, _ cards.Card, update bool) error {
			label := "POST /api/cards"
			if update {
				label = "PUT /api/cards"
			}
			record(label, a)
			return nil
		},
		bulkFn: func(_ context.Context, a core.Actor, _ cards.BulkInput) error {
			record("POST /api/bulk", a)
			return nil
		},
		catalogMutateFn: func(_ context.Context, a core.Actor, method string, _ cards.CatalogInput) error {
			record(method+" /api/catalog", a)
			return nil
		},
	}
	h := httpapi.Chain(newMux(testAssets(), apiRoutesWithServices(nil, svc, nil, nil)),
		httpapi.SecurityHeaders,
		httpapi.RecoverPanicsWith(httpapi.WithErrorMapper(core.MapError)),
	)

	row := writeTestRow("")
	cardBody := cardRequestBody(t, 0, 0, row)
	updateBody := cardRequestBody(t, 7, 3, row)
	bulkBody := bulkRequestBody(t, []cards.Card{{ID: 7, Version: 3, V: row}}, 0, "x")
	catalogBody := `{"col":4,"name":"МТС"}`
	endpoints := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/cards", cardBody},
		{http.MethodPut, "/api/cards", updateBody},
		{http.MethodPost, "/api/bulk", bulkBody},
		{http.MethodPost, "/api/catalog", catalogBody},
		{http.MethodDelete, "/api/catalog", catalogBody},
	}
	for _, ep := range endpoints {
		t.Run(ep.method+" "+ep.path, func(t *testing.T) {
			calls, gotActors = nil, nil
			req := newAuthTestRequest(ep.method, ep.path, ep.body, "session-raw")
			req.RemoteAddr = "198.51.100.77:4321"
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
				t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
			}
			key := ep.method + " " + ep.path
			if len(calls) != 1 || calls[0] != key || len(gotActors) != 1 {
				t.Fatalf("calls=%v actors=%v, want [%s]", calls, gotActors, key)
			}
			if a := gotActors[0]; a.Login != "operator" || a.Dept != "" || a.IP != "198.51.100.77" {
				t.Fatalf("actor = %#v", a)
			}

			unauth := newAuthTestRequest(ep.method, ep.path, ep.body, "")
			rec = httptest.NewRecorder()
			h.ServeHTTP(rec, unauth)
			assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
			if len(calls) != 1 {
				t.Fatal("service must not be called without a session")
			}
		})
	}
}

// TestCardsServiceWriteFlows проверяет реальный cards.Service через HTTP-стек
// с БД-заглушкой: создание, изменение, конфликты версии/количества, очистку,
// права, массовую правку и мутации справочников с транзакциями и аудитом.
func TestCardsServiceWriteFlows(t *testing.T) {
	oldRow := writeTestRow("Запад")
	vals := pgTextArray(oldRow[:]...)

	t.Run("create card sets actor and action and inserts directories without temp table", func(t *testing.T) {
		sessionRow := [][]driver.Value{{"operator", "Оператор", "Запад", "{create}", false}}
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"UPDATE sessions SET seen=now()": sessionRow,
			},
			execRowsByMatch: map[string]int64{
				"INSERT INTO phone_numbers(": 1,
			},
		}
		useStubDB(t, cfg)
		bodyRow := writeTestRow("Запад")
		bodyRow[0] = "  Связь  "
		bodyRow[10] = ""
		req := newAuthTestRequest(http.MethodPost, "/api/cards", cardRequestBody(t, 0, 0, bodyRow), "tok")
		req.RemoteAddr = "203.0.113.11:1234"
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if cfg.commits.Load() != 1 || cfg.rollbacks.Load() != 0 {
			t.Fatalf("commits=%d rollbacks=%d", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		var actorSet, actionSet, inserted bool
		directories := map[string]string{}
		for _, ex := range cfg.recordedExecs() {
			switch {
			case strings.Contains(ex.query, "CREATE TEMP TABLE pending"):
				t.Fatalf("save must not create temp table: %q", ex.query)
			case strings.Contains(ex.query, "set_config('app.actor'"):
				actorSet = true
				if len(ex.args) != 2 || ex.args[0] != "operator" || ex.args[1] != "203.0.113.11" {
					t.Fatalf("actor set_config args = %v", ex.args)
				}
			case strings.Contains(ex.query, "set_config('app.action'"):
				actionSet = true
				if len(ex.args) != 2 || ex.args[0] != "Добавление" || ex.args[1] != "" {
					t.Fatalf("action set_config args = %v", ex.args)
				}
			case strings.HasPrefix(ex.query, "INSERT INTO ") && strings.Contains(ex.query, "ON CONFLICT DO NOTHING"):
				if len(ex.args) != 1 {
					t.Fatalf("directory insert args = %v", ex.args)
				}
				table := strings.Fields(ex.query)[2]
				directories[table] = ex.args[0].(string)
			case strings.Contains(ex.query, "INSERT INTO phone_numbers("):
				inserted = true
				if strings.Contains(ex.query, "pending") || !strings.Contains(ex.query, "nullif($3,'')") {
					t.Fatalf("unexpected insert query: %q", ex.query)
				}
				if len(ex.args) != len(cards.Row{}) {
					t.Fatalf("insert args = %v", ex.args)
				}
				if ex.args[0] != "Связь" || ex.args[2] != "89000000000000111111" || ex.args[10] != "Активна" || ex.args[11] != "Запад" {
					t.Fatalf("insert args = %v", ex.args)
				}
			}
		}
		wantDirectories := map[string]string{
			"operators(name)":    "МТС",
			"tariffs(name)":      "Модем",
			"locations(name)":    "Офис",
			"departments(name)":  "Запад",
			"devices(name)":      "Трекер",
			"physical_sims(icc)": "89000000000000111111",
		}
		if !actorSet || !actionSet || !inserted {
			t.Fatalf("execs missing calls: actor=%t action=%t inserted=%t", actorSet, actionSet, inserted)
		}
		for table, want := range wantDirectories {
			if got := directories[table]; got != want {
				t.Fatalf("directory %s = %q, want %q (all=%v)", table, got, want, directories)
			}
		}
	})

	t.Run("create guards reject without starting transaction", func(t *testing.T) {
		badPhone := writeTestRow("Запад")
		badPhone[1] = "123"
		archived := writeTestRow("Запад")
		archived[10] = "Архив"
		cases := []struct {
			name       string
			rights     string
			dept       string
			id         int64
			row        cards.Row
			wantStatus int
			wantBody   string
		}{
			{"nonzero id", "{create}", "Запад", 1, writeTestRow("Запад"), http.StatusForbidden, "Нет доступа к этой операции\n"},
			{"invalid phone", "{create}", "Запад", 0, badPhone, http.StatusBadRequest, "Телефон должен содержать ровно 10 цифр без кода страны, пробелов и знаков\n"},
			{"no create right", "{}", "", 0, writeTestRow("Запад"), http.StatusForbidden, "Нет доступа к этой операции\n"},
			{"archived without archive right", "{create}", "Запад", 0, archived, http.StatusForbidden, "Нет доступа к этой операции\n"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
					"UPDATE sessions SET seen=now()": {{"user", "Роль", tc.dept, tc.rights, false}},
				}}
				useStubDB(t, cfg)
				rec := httptest.NewRecorder()
				Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPost, "/api/cards", cardRequestBody(t, tc.id, 0, tc.row), "tok"))
				assertPlainError(t, rec, tc.wantStatus, tc.wantBody)
				if execs := cfg.recordedExecs(); len(execs) != 0 {
					t.Fatalf("guarded create executed SQL: %+v", execs)
				}
			})
		}
	})

	t.Run("create row count conflict rolls back with 409", func(t *testing.T) {
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"UPDATE sessions SET seen=now()": {{"operator", "Оператор", "Запад", "{create}", false}},
			},
			execRowsByMatch: map[string]int64{
				"INSERT INTO phone_numbers(": 0,
			},
		}
		useStubDB(t, cfg)
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPost, "/api/cards", cardRequestBody(t, 0, 0, writeTestRow("Запад")), "tok"))
		assertPlainError(t, rec, http.StatusConflict, "Карточки изменились. Обновите список, изменения не сохранены.\n")
		if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
			t.Fatalf("commits=%d rollbacks=%d", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		for _, ex := range cfg.recordedExecs() {
			if strings.Contains(ex.query, "CREATE TEMP TABLE pending") {
				t.Fatalf("create conflict must not create temp table: %q", ex.query)
			}
		}
	})

	t.Run("update card checks version and writes with action change", func(t *testing.T) {
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"UPDATE sessions SET seen=now()":             {{"operator", "Оператор", "Запад", "{edit,icc,archive}", false}},
				"SELECT vals FROM phone_numbers WHERE id=$1": {{vals}},
			},
			execRowsByMatch: map[string]int64{
				"UPDATE phone_numbers n SET version": 1,
			},
		}
		useStubDB(t, cfg)
		newRow := oldRow
		newRow[0] = "Изменено"
		newRow[2] = ""
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPut, "/api/cards", cardRequestBody(t, 7, 3, newRow), "tok"))
		if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if cfg.commits.Load() != 1 || cfg.rollbacks.Load() != 0 {
			t.Fatalf("commits=%d rollbacks=%d", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		var checkedVersion, actionSet, updated bool
		directories := map[string]string{}
		for _, q := range cfg.recordedQueries() {
			if strings.Contains(q.query, "SELECT vals FROM phone_numbers WHERE id=$1") {
				checkedVersion = true
				if len(q.args) != 3 || q.args[0] != int64(7) || q.args[1] != int64(3) || q.args[2] != "Запад" {
					t.Fatalf("existing query args = %v", q.args)
				}
			}
		}
		for _, ex := range cfg.recordedExecs() {
			switch {
			case strings.Contains(ex.query, "CREATE TEMP TABLE pending"):
				t.Fatalf("update save must not create temp table: %q", ex.query)
			case strings.Contains(ex.query, "set_config('app.action'"):
				actionSet = true
				if len(ex.args) != 2 || ex.args[0] != "Изменение" || ex.args[1] != "" {
					t.Fatalf("action set_config args = %v", ex.args)
				}
			case strings.HasPrefix(ex.query, "INSERT INTO ") && strings.Contains(ex.query, "ON CONFLICT DO NOTHING"):
				if len(ex.args) != 1 {
					t.Fatalf("directory insert args = %v", ex.args)
				}
				table := strings.Fields(ex.query)[2]
				directories[table] = ex.args[0].(string)
			case strings.Contains(ex.query, "UPDATE phone_numbers n SET version"):
				updated = true
				if !strings.Contains(ex.query, "NOT n.removed") || !strings.Contains(ex.query, "n.dept=$16") || !strings.Contains(ex.query, "nullif($3,'')") {
					t.Fatalf("unexpected update query: %q", ex.query)
				}
				if len(ex.args) != 16 || ex.args[0] != "Изменено" || ex.args[13] != int64(7) || ex.args[14] != int64(3) || ex.args[15] != "Запад" {
					t.Fatalf("update args = %v", ex.args)
				}
			}
		}
		if !checkedVersion || !actionSet || !updated {
			t.Fatalf("missing calls: version=%t action=%t updated=%t", checkedVersion, actionSet, updated)
		}
		if got := directories["operators(name)"]; got != "МТС" {
			t.Fatalf("operators directory = %q, want МТС (all=%v)", got, directories)
		}
		if _, ok := directories["physical_sims(icc)"]; ok {
			t.Fatalf("empty ICC must not insert physical_sims: %v", directories)
		}
	})

	t.Run("update row count conflict rolls back with 409", func(t *testing.T) {
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"UPDATE sessions SET seen=now()":             {{"operator", "Оператор", "Запад", "{edit,icc,archive}", false}},
				"SELECT vals FROM phone_numbers WHERE id=$1": {{vals}},
			},
			execRowsByMatch: map[string]int64{
				"UPDATE phone_numbers n SET version": 0,
			},
		}
		useStubDB(t, cfg)
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPut, "/api/cards", cardRequestBody(t, 7, 3, oldRow), "tok"))
		assertPlainError(t, rec, http.StatusConflict, "Карточка изменилась или недоступна. Обновите список.\n")
		if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
			t.Fatalf("commits=%d rollbacks=%d", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		for _, ex := range cfg.recordedExecs() {
			if strings.Contains(ex.query, "CREATE TEMP TABLE pending") {
				t.Fatalf("update conflict must not create temp table: %q", ex.query)
			}
		}
	})

	t.Run("update database error returns 500 and rolls back", func(t *testing.T) {
		silenceLogs(t)
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"UPDATE sessions SET seen=now()": {{"operator", "Оператор", "Запад", "{edit}", false}},
			},
			queryErrByMatch: map[string]error{
				"SELECT vals FROM phone_numbers WHERE id=$1": &fakeSQLError{state: "08006"},
			},
		}
		useStubDB(t, cfg)
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPut, "/api/cards", cardRequestBody(t, 7, 3, oldRow), "tok"))
		assertPlainError(t, rec, http.StatusInternalServerError, core.ErrMsgInternal+"\n")
		if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
			t.Fatalf("commits=%d rollbacks=%d", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		for _, ex := range cfg.recordedExecs() {
			if strings.Contains(ex.query, "CREATE TEMP TABLE pending") {
				t.Fatalf("write must not run after database error: %q", ex.query)
			}
		}
	})

	t.Run("update rejects missing version, clean errors and forbidden rows", func(t *testing.T) {
		cases := []struct {
			name       string
			rights     string
			row        cards.Row
			withOld    bool
			wantStatus int
			wantBody   string
		}{
			{"version conflict", "{edit,icc,archive}", oldRow, false, http.StatusConflict, "Карточка изменилась или недоступна. Обновите список.\n"},
			{"clean error", "{edit,icc,archive}", func() cards.Row { r := oldRow; r[10] = "Неизвестно"; return r }(), true, http.StatusBadRequest, "Проверьте статус\n"},
			{"icc change without icc right", "{edit}", func() cards.Row { r := oldRow; r[2] = "89000000000000222222"; return r }(), true, http.StatusForbidden, "Нет доступа к этой операции\n"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				rows := map[string][][]driver.Value{
					"UPDATE sessions SET seen=now()": {{"operator", "Оператор", "Запад", tc.rights, false}},
				}
				if tc.withOld {
					rows["SELECT vals FROM phone_numbers WHERE id=$1"] = [][]driver.Value{{vals}}
				}
				cfg := &stubDBConfig{queryRowsByMatch: rows}
				useStubDB(t, cfg)
				rec := httptest.NewRecorder()
				Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPut, "/api/cards", cardRequestBody(t, 7, 3, tc.row), "tok"))
				assertPlainError(t, rec, tc.wantStatus, tc.wantBody)
				if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
					t.Fatalf("commits=%d rollbacks=%d", cfg.commits.Load(), cfg.rollbacks.Load())
				}
				for _, ex := range cfg.recordedExecs() {
					if strings.Contains(ex.query, "CREATE TEMP TABLE pending") {
						t.Fatalf("write must not run after rejected update: %q", ex.query)
					}
				}
			})
		}
	})

	t.Run("bulk edit updates field with action bulk change", func(t *testing.T) {
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"UPDATE sessions SET seen=now()":                             {{"operator", "Оператор", "Запад", "{edit}", false}},
				"SELECT id,version,vals FROM phone_numbers WHERE id=ANY($1)": {{int64(7), int64(3), vals}},
			},
			execRowsByMatch: map[string]int64{
				"UPDATE phone_numbers n SET version": 1,
				"INSERT INTO phone_numbers(":         0,
			},
		}
		useStubDB(t, cfg)
		list := []cards.Card{{ID: 7, Version: 3, V: oldRow}}
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPost, "/api/bulk", bulkRequestBody(t, list, 0, "  Новое  "), "tok"))
		if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if cfg.commits.Load() != 1 || cfg.rollbacks.Load() != 0 {
			t.Fatalf("commits=%d rollbacks=%d", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		var actionSet, staged, updated bool
		for _, ex := range cfg.recordedExecs() {
			if strings.Contains(ex.query, "set_config('app.action'") {
				actionSet = true
				if len(ex.args) != 2 || ex.args[0] != "Массовое изменение" || ex.args[1] != "" {
					t.Fatalf("action set_config args = %v", ex.args)
				}
			}
			if strings.Contains(ex.query, "CREATE TEMP TABLE pending") {
				staged = true
				payload, _ := ex.args[0].(string)
				if !strings.Contains(payload, `"Новое"`) || strings.Contains(payload, "  Новое  ") {
					t.Fatalf("staged payload not cleaned: %q", payload)
				}
			}
			if strings.Contains(ex.query, "UPDATE phone_numbers n SET version") {
				updated = true
			}
		}
		if !actionSet || !staged || !updated {
			t.Fatalf("missing calls: action=%t staged=%t updated=%t", actionSet, staged, updated)
		}
	})

	t.Run("bulk edit loads two cards with one query", func(t *testing.T) {
		row2 := oldRow
		row2[1] = "9022222222"
		vals2 := pgTextArray(row2[:]...)
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"UPDATE sessions SET seen=now()": {{"operator", "Оператор", "Запад", "{edit}", false}},
				"SELECT id,version,vals FROM phone_numbers WHERE id=ANY($1)": {
					{int64(7), int64(3), vals},
					{int64(8), int64(4), vals2},
				},
			},
			execRowsByMatch: map[string]int64{
				"UPDATE phone_numbers n SET version": 2,
				"INSERT INTO phone_numbers(":         0,
			},
		}
		useStubDB(t, cfg)
		list := []cards.Card{
			{ID: 7, Version: 3, V: oldRow},
			{ID: 8, Version: 4, V: row2},
		}
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPost, "/api/bulk", bulkRequestBody(t, list, 6, "  Новый  "), "tok"))
		if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if cfg.commits.Load() != 1 || cfg.rollbacks.Load() != 0 {
			t.Fatalf("commits=%d rollbacks=%d", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		reads := 0
		for _, q := range cfg.recordedQueries() {
			if !strings.Contains(q.query, "SELECT id,version,vals FROM phone_numbers WHERE id=ANY($1)") {
				continue
			}
			reads++
			if len(q.args) != 2 || q.args[1] != "Запад" {
				t.Fatalf("load query args = %v", q.args)
			}
			var gotIDs string
			switch v := q.args[0].(type) {
			case []byte:
				gotIDs = string(v)
			case string:
				gotIDs = v
			default:
				t.Fatalf("load ids arg type = %T", q.args[0])
			}
			if gotIDs != "{7,8}" {
				t.Fatalf("load ids = %q, want {7,8}", gotIDs)
			}
		}
		if reads != 1 {
			t.Fatalf("card read queries = %d, want 1", reads)
		}
		var actionSet, staged, updated int
		for _, ex := range cfg.recordedExecs() {
			switch {
			case strings.Contains(ex.query, "set_config('app.action'"):
				actionSet++
				if len(ex.args) != 2 || ex.args[0] != "Массовое изменение" || ex.args[1] != "" {
					t.Fatalf("action set_config args = %v", ex.args)
				}
			case strings.Contains(ex.query, "CREATE TEMP TABLE pending"):
				staged++
				payload, _ := ex.args[0].(string)
				if !strings.Contains(payload, `"Новый"`) {
					t.Fatalf("staged payload not cleaned: %q", payload)
				}
			case strings.Contains(ex.query, "UPDATE phone_numbers n SET version"):
				updated++
			}
		}
		if actionSet != 1 || staged != 1 || updated != 1 {
			t.Fatalf("action=%d staged=%d updated=%d, want 1 each", actionSet, staged, updated)
		}
	})

	t.Run("bulk edit rolls back on missing card or wrong version", func(t *testing.T) {
		row2 := oldRow
		row2[1] = "9022222222"
		vals2 := pgTextArray(row2[:]...)
		cases := []struct {
			name string
			rows [][]driver.Value
		}{
			{"missing card", [][]driver.Value{{int64(7), int64(3), vals}}},
			{"wrong version", [][]driver.Value{
				{int64(7), int64(3), vals},
				{int64(8), int64(5), vals2},
			}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
					"UPDATE sessions SET seen=now()":                             {{"operator", "Оператор", "Запад", "{edit}", false}},
					"SELECT id,version,vals FROM phone_numbers WHERE id=ANY($1)": tc.rows,
				}}
				useStubDB(t, cfg)
				list := []cards.Card{
					{ID: 7, Version: 3, V: oldRow},
					{ID: 8, Version: 4, V: row2},
				}
				rec := httptest.NewRecorder()
				Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPost, "/api/bulk", bulkRequestBody(t, list, 6, "Новый"), "tok"))
				assertPlainError(t, rec, http.StatusConflict, "Карточка изменилась или недоступна. Обновите список.\n")
				if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
					t.Fatalf("commits=%d rollbacks=%d", cfg.commits.Load(), cfg.rollbacks.Load())
				}
				reads := 0
				for _, q := range cfg.recordedQueries() {
					if strings.Contains(q.query, "SELECT id,version,vals FROM phone_numbers WHERE id=ANY($1)") {
						reads++
					}
				}
				if reads != 1 {
					t.Fatalf("card read queries = %d, want 1", reads)
				}
				for _, ex := range cfg.recordedExecs() {
					if strings.Contains(ex.query, "CREATE TEMP TABLE pending") {
						t.Fatalf("write must not run after rejected bulk: %q", ex.query)
					}
				}
			})
		}
	})

	t.Run("bulk guards validate rights, field and count before transaction", func(t *testing.T) {
		validList := []cards.Card{{ID: 7, Version: 3, V: oldRow}}
		tooMany := make([]cards.Card, 501)
		cases := []struct {
			name       string
			rights     string
			list       []cards.Card
			field      int
			wantStatus int
			wantBody   string
		}{
			{"no edit right", "{}", validList, 0, http.StatusForbidden, "Нет доступа к этой операции\n"},
			{"negative field", "{edit}", validList, -1, http.StatusBadRequest, "Выберите от 1 до 500 строк и допустимое поле\n"},
			{"too large field", "{edit}", validList, 13, http.StatusBadRequest, "Выберите от 1 до 500 строк и допустимое поле\n"},
			{"phone field", "{edit}", validList, 1, http.StatusBadRequest, "Выберите от 1 до 500 строк и допустимое поле\n"},
			{"icc field", "{edit}", validList, 2, http.StatusBadRequest, "Выберите от 1 до 500 строк и допустимое поле\n"},
			{"empty cards", "{edit}", nil, 0, http.StatusBadRequest, "Выберите от 1 до 500 строк и допустимое поле\n"},
			{"too many cards", "{edit}", tooMany, 0, http.StatusBadRequest, "Выберите от 1 до 500 строк и допустимое поле\n"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
					"UPDATE sessions SET seen=now()": {{"operator", "Оператор", "Запад", tc.rights, false}},
				}}
				useStubDB(t, cfg)
				rec := httptest.NewRecorder()
				Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPost, "/api/bulk", bulkRequestBody(t, tc.list, tc.field, "x"), "tok"))
				assertPlainError(t, rec, tc.wantStatus, tc.wantBody)
				if execs := cfg.recordedExecs(); len(execs) != 0 {
					t.Fatalf("guarded bulk executed SQL: %+v", execs)
				}
			})
		}
	})

	t.Run("bulk rejects conflict, clean error and forbidden row inside transaction", func(t *testing.T) {
		cases := []struct {
			name       string
			withOld    bool
			rights     string
			field      int
			value      string
			wantStatus int
			wantBody   string
		}{
			{"version conflict", false, "{edit}", 0, "Новое", http.StatusConflict, "Карточка изменилась или недоступна. Обновите список.\n"},
			{"clean error", true, "{edit}", 10, "Неизвестно", http.StatusBadRequest, "Проверьте статус\n"},
			{"archive without archive right", true, "{edit}", 10, "Архив", http.StatusForbidden, "Нет доступа к этой операции\n"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				rows := map[string][][]driver.Value{
					"UPDATE sessions SET seen=now()": {{"operator", "Оператор", "Запад", tc.rights, false}},
				}
				if tc.withOld {
					rows["SELECT id,version,vals FROM phone_numbers WHERE id=ANY($1)"] = [][]driver.Value{{int64(7), int64(3), vals}}
				}
				cfg := &stubDBConfig{queryRowsByMatch: rows}
				useStubDB(t, cfg)
				rec := httptest.NewRecorder()
				list := []cards.Card{{ID: 7, Version: 3, V: oldRow}}
				Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPost, "/api/bulk", bulkRequestBody(t, list, tc.field, tc.value), "tok"))
				assertPlainError(t, rec, tc.wantStatus, tc.wantBody)
				if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
					t.Fatalf("commits=%d rollbacks=%d", cfg.commits.Load(), cfg.rollbacks.Load())
				}
				for _, ex := range cfg.recordedExecs() {
					if strings.Contains(ex.query, "CREATE TEMP TABLE pending") {
						t.Fatalf("write must not run after rejected bulk: %q", ex.query)
					}
				}
			})
		}
	})

	t.Run("catalog post and delete trim name and audit detail", func(t *testing.T) {
		cases := []struct {
			name       string
			method     string
			body       string
			wantQuery  string
			wantArg    string
			wantDetail string
		}{
			{"post", http.MethodPost, `{"col":4,"name":"  МТС  "}`, "INSERT INTO operators VALUES($1)", "МТС", "POST Оператор · МТС"},
			{"delete", http.MethodDelete, `{"col":4,"name":"МТС"}`, "DELETE FROM operators WHERE name=$1", "МТС", "DELETE Оператор · МТС"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
					"UPDATE sessions SET seen=now()": {{"admin", "Администратор", "", "{catalog}", false}},
				}}
				useStubDB(t, cfg)
				req := newAuthTestRequest(tc.method, "/api/catalog", tc.body, "tok")
				req.RemoteAddr = "203.0.113.20:5555"
				rec := httptest.NewRecorder()
				Handler(testAssets()).ServeHTTP(rec, req)
				if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
					t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
				}
				if cfg.commits.Load() != 1 || cfg.rollbacks.Load() != 0 {
					t.Fatalf("commits=%d rollbacks=%d", cfg.commits.Load(), cfg.rollbacks.Load())
				}
				var mutated, audited bool
				for _, ex := range cfg.recordedExecs() {
					if ex.query == tc.wantQuery {
						mutated = true
						if len(ex.args) != 1 || ex.args[0] != tc.wantArg {
							t.Fatalf("catalog exec args = %v", ex.args)
						}
					}
					if strings.Contains(ex.query, "INSERT INTO audit_log") {
						audited = true
						wantArgs := []any{"admin", "203.0.113.20", "Справочник", tc.wantDetail, ""}
						if len(ex.args) != len(wantArgs) {
							t.Fatalf("audit args = %v, want %v", ex.args, wantArgs)
						}
						for i := range wantArgs {
							if ex.args[i] != wantArgs[i] {
								t.Fatalf("audit args = %v, want %v", ex.args, wantArgs)
							}
						}
					}
				}
				if !mutated || !audited {
					t.Fatalf("missing calls: mutated=%t audited=%t", mutated, audited)
				}
			})
		}
	})

	t.Run("catalog guards validate rights and input without transaction", func(t *testing.T) {
		cases := []struct {
			name       string
			dept       string
			rights     string
			body       string
			wantStatus int
			wantBody   string
		}{
			{"no catalog right", "", "{}", `{"col":4,"name":"МТС"}`, http.StatusForbidden, "Нет доступа к этой операции\n"},
			{"department scoped", "Запад", "{catalog}", `{"col":4,"name":"МТС"}`, http.StatusForbidden, "Нет доступа к этой операции\n"},
			{"right before invalid json", "", "{}", "{", http.StatusForbidden, "Нет доступа к этой операции\n"},
			{"invalid json", "", "{catalog}", "{", http.StatusBadRequest, "Неверный формат запроса\n"},
			{"bad column", "", "{catalog}", `{"col":13,"name":"МТС"}`, http.StatusBadRequest, "Проверьте название\n"},
			{"empty name", "", "{catalog}", `{"col":4,"name":"   "}`, http.StatusBadRequest, "Проверьте название\n"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				cfg := &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
					"UPDATE sessions SET seen=now()": {{"admin", "Администратор", tc.dept, tc.rights, false}},
				}}
				useStubDB(t, cfg)
				rec := httptest.NewRecorder()
				Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPost, "/api/catalog", tc.body, "tok"))
				assertPlainError(t, rec, tc.wantStatus, tc.wantBody)
				if execs := cfg.recordedExecs(); len(execs) != 0 {
					t.Fatalf("guarded catalog mutation executed SQL: %+v", execs)
				}
			})
		}
	})

	t.Run("catalog database conflict maps to 409 and rolls back", func(t *testing.T) {
		silenceLogs(t)
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"UPDATE sessions SET seen=now()": {{"admin", "Администратор", "", "{catalog}", false}},
			},
			execErrByMatch: map[string]error{
				"INSERT INTO operators": &fakeSQLError{state: "23505"},
			},
		}
		useStubDB(t, cfg)
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodPost, "/api/catalog", `{"col":4,"name":"МТС"}`, "tok"))
		assertPlainError(t, rec, http.StatusConflict, core.ErrMsgConflict+"\n")
		if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
			t.Fatalf("commits=%d rollbacks=%d", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		for _, ex := range cfg.recordedExecs() {
			if strings.Contains(ex.query, "INSERT INTO audit_log") {
				t.Fatalf("audit must not run after failed catalog mutation: %q", ex.query)
			}
		}
	})

	t.Run("catalog delete foreign key violation returns 400 and rolls back", func(t *testing.T) {
		silenceLogs(t)
		cfg := &stubDBConfig{
			queryRowsByMatch: map[string][][]driver.Value{
				"UPDATE sessions SET seen=now()": {{"admin", "Администратор", "", "{catalog}", false}},
			},
			execErrByMatch: map[string]error{
				"DELETE FROM operators WHERE name=$1": &fakeSQLError{state: "23503"},
			},
		}
		useStubDB(t, cfg)
		rec := httptest.NewRecorder()
		Handler(testAssets()).ServeHTTP(rec, newAuthTestRequest(http.MethodDelete, "/api/catalog", `{"col":4,"name":"МТС"}`, "tok"))
		assertPlainError(t, rec, http.StatusBadRequest, "Нельзя удалить значение: оно используется в карточках или учётных записях\n")
		if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
			t.Fatalf("commits=%d rollbacks=%d", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		for _, ex := range cfg.recordedExecs() {
			if strings.Contains(ex.query, "INSERT INTO audit_log") {
				t.Fatalf("audit must not run after failed catalog deletion: %q", ex.query)
			}
		}
	})
}
