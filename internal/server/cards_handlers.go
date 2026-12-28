package server

import (
	"bytes"
	"net/http"
	"strconv"

	"github.com/anton-dev-telecom/sim-registry/internal/cards"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
)

// CardsHandlers содержит HTTP-обработчики маршрутов чтения карточек, сводки,
// справочников и журнала аудита.
type CardsHandlers struct {
	service CardsService
}

// NewCardsHandlers создаёт обработчики операций чтения карточек с сервисом svc.
// Если svc равен nil, используется cards.Service{}.
func NewCardsHandlers(svc CardsService) *CardsHandlers {
	if svc == nil {
		svc = cards.Service{}
	}
	return &CardsHandlers{service: svc}
}

// Summary обрабатывает GET /api/summary: возвращает сводку по статусам,
// операторам и тарифам в области видимости актора, а при наличии права "audit" —
// поле events с последними 6 событиями журнала.
func (h *CardsHandlers) Summary(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	out, err := h.service.Summary(r.Context(), actor)
	if err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, newSummaryResponse(out))
}

// Values обрабатывает GET /api/values?col=...&q=...: разбирает индекс столбца
// (при нечисловом значении возвращает 400 «Нужен столбец») и возвращает до 200
// различных значений столбца, совпадающих с q.
func (h *CardsHandlers) Values(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	col, err := strconv.Atoi(r.URL.Query().Get("col"))
	if err != nil {
		return core.Problem{Code: http.StatusBadRequest, Msg: "Нужен столбец"}
	}
	list, err := h.service.Values(r.Context(), actor, col, r.URL.Query().Get("q"))
	if err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, newValueOptionDTOs(list))
}

// Query обрабатывает POST /api/query: разбирает JSON-параметры поиска, фильтров,
// сортировки и пагинации и возвращает {"items": [...], "total": N}.
func (h *CardsHandlers) Query(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	var req searchRequest
	if err := httpapi.DecodeJSON(w, r, &req, 0); err != nil {
		return err
	}
	page, err := h.service.Query(r.Context(), actor, req.toDomain())
	if err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, newCardsPageResponse(page))
}

// Export обрабатывает POST /api/export: разбирает JSON-параметры поиска,
// получает через сервис до 100 000 карточек (с проверкой права "export" и записью
// в аудит), формирует книгу XLSX в буфер и отдаёт её как вложение SIM.xlsx.
// Заголовки ответа выставляются только после успешного формирования книги.
func (h *CardsHandlers) Export(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	var req searchRequest
	if err := httpapi.DecodeJSON(w, r, &req, 0); err != nil {
		return err
	}
	items, err := h.service.Export(r.Context(), actor, req.toDomain())
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := cards.WriteExcel(&buf, items, nil); err != nil {
		return core.ToProblem(err)
	}
	w.Header().Set("Content-Type", cards.ExcelContentType)
	w.Header().Set("Content-Disposition", "attachment; filename=SIM.xlsx")
	w.WriteHeader(http.StatusOK)
	_, err = w.Write(buf.Bytes())
	return err
}

// History обрабатывает GET /api/history?id=...: разбирает идентификатор карточки
// (400 «Выберите номер» при ошибке разбора) и возвращает историю привязок SIM,
// а при наличии права "audit" — поле events с событиями аудита карточки.
func (h *CardsHandlers) History(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil {
		return core.Problem{Code: http.StatusBadRequest, Msg: "Выберите номер"}
	}
	hist, err := h.service.History(r.Context(), actor, id)
	if err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, newHistoryResponse(hist))
}

// Audit обрабатывает GET /api/audit?page=...&q=...: разбирает номер страницы
// (некорректное значение заменяется на 0) и возвращает до 51 записи журнала
// аудита. Проверка права "audit" выполняется сервисом.
func (h *CardsHandlers) Audit(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	list, err := h.service.Audit(r.Context(), actor, page, r.URL.Query().Get("q"))
	if err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, newAuditEntryDTOs(list))
}

// Catalog обрабатывает GET /api/catalog: возвращает списки значений справочников
// с ключами "4", "5", "6", "11", "12" в области видимости актора.
func (h *CardsHandlers) Catalog(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	cat, err := h.service.Catalog(r.Context(), actor)
	if err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, newCatalogResponse(cat))
}

// Save обрабатывает POST /api/cards (создание, ID == 0) и PUT /api/cards
// (изменение с оптимистичной проверкой версии): разбирает JSON карточки,
// вызывает сервис с признаком изменения по методу запроса и возвращает {}.
func (h *CardsHandlers) Save(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	var req cardRequest
	if err := httpapi.DecodeJSON(w, r, &req, 0); err != nil {
		return err
	}
	update := r.Method == http.MethodPut
	if err := h.service.Save(r.Context(), actor, req.toDomain(), update); err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, struct{}{})
}

// Bulk обрабатывает POST /api/bulk: разбирает JSON массовой правки, вызывает
// сервис (право "edit" и ограничения поля/количества проверяет сервис) и
// возвращает {} при успехе.
func (h *CardsHandlers) Bulk(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	var req bulkRequest
	if err := httpapi.DecodeJSON(w, r, &req, 0); err != nil {
		return err
	}
	if err := h.service.Bulk(r.Context(), actor, req.toDomain()); err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, struct{}{})
}

// CatalogMutate обрабатывает POST /api/catalog и DELETE /api/catalog: до
// разбора тела проверяет глобальное право "catalog", затем передаёт метод
// запроса и DTO справочника в сервис и возвращает {} при успехе.
func (h *CardsHandlers) CatalogMutate(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	if err := cards.RequireGlobal(actor, "catalog"); err != nil {
		return err
	}
	var req catalogRequest
	if err := httpapi.DecodeJSON(w, r, &req, 0); err != nil {
		return err
	}
	if err := h.service.CatalogMutate(r.Context(), actor, r.Method, req.toDomain()); err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, struct{}{})
}
