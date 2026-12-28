package server

import (
	"net/http"

	"github.com/anton-dev-telecom/sim-registry/internal/backups"
	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
)

// BackupsHandlers содержит HTTP-обработчик системного статуса.
type BackupsHandlers struct {
	service BackupsService
}

// NewBackupsHandlers создаёт обработчики backups с сервисом svc.
// Если svc равен nil, используется backups.Service{}.
func NewBackupsHandlers(svc BackupsService) *BackupsHandlers {
	if svc == nil {
		svc = backups.Service{}
	}
	return &BackupsHandlers{service: svc}
}

// System обрабатывает GET /api/system: извлекает актора, проверяет права
// администратора (RequireAdmin, 403), получает системный статус через сервис
// и возвращает JSON с версией приложения (appVersion), версией PostgreSQL
// (version), размером БД, списком копий, временем, счётчиками, аптаймом и числом
// открытых соединений.
func (h *BackupsHandlers) System(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	if err := backups.RequireAdmin(actor); err != nil {
		return err
	}
	status, err := h.service.System(r.Context(), actor)
	if err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, newSystemResponse(status))
}
