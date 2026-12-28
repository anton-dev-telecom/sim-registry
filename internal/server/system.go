package server

import (
	"context"

	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/system"
)

// SystemService — интерфейс доменной операции системного статуса, используемый
// HTTP-обработчиками. Реализацией по умолчанию является system.Service; в
// юнит-тестах подменяется заглушкой без обращения к БД.
type SystemService interface {
	// System возвращает системный статус (требует прав администратора).
	System(ctx context.Context, actor core.Actor) (system.SystemStatus, error)
}

// systemResponse — DTO ответа GET /api/system: версия приложения (appVersion),
// версия PostgreSQL (version) и остальные показатели системы.
type systemResponse struct {
	AppVersion string `json:"appVersion"`
	Version    string `json:"version"`
	Size       int64  `json:"size"`
	Requests   int64  `json:"requests"`
	Errors     int64  `json:"errors"`
	Uptime     string `json:"uptime"`
	Pool       int    `json:"pool"`
}

// newSystemResponse преобразует доменный системный статус в DTO ответа.
func newSystemResponse(status system.SystemStatus) systemResponse {
	return systemResponse{
		AppVersion: status.AppVersion,
		Version:    status.Version,
		Size:       status.Size,
		Requests:   status.Requests,
		Errors:     status.Errors,
		Uptime:     status.Uptime,
		Pool:       status.Pool,
	}
}
