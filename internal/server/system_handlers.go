package server

import (
	"net/http"

	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
	"github.com/anton-dev-telecom/sim-registry/internal/system"
)

// SystemHandlers содержит HTTP-обработчик системного статуса.
type SystemHandlers struct {
	service SystemService
}

// NewSystemHandlers создаёт обработчики системного статуса с сервисом svc.
// Если svc равен nil, используется system.Service{}.
func NewSystemHandlers(svc SystemService) *SystemHandlers {
	if svc == nil {
		svc = system.Service{}
	}
	return &SystemHandlers{service: svc}
}

// System обрабатывает GET /api/system: извлекает актора, проверяет права
// администратора (RequireAdmin, 403), получает системный статус через сервис
// и возвращает JSON с версией приложения (appVersion), версией PostgreSQL
// (version), размером БД, счётчиками, аптаймом и числом открытых соединений.
func (h *SystemHandlers) System(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	if err := system.RequireAdmin(actor); err != nil {
		return err
	}
	status, err := h.service.System(r.Context(), actor)
	if err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, newSystemResponse(status))
}
