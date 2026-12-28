package server

import (
	"context"
	"time"

	"github.com/anton-dev-telecom/sim-registry/internal/backups"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
)

// BackupsService — интерфейс доменных операций резервного копирования и
// системного статуса, используемый HTTP-обработчиками. Реализацией по
// умолчанию является backups.Service; в юнит-тестах подменяется заглушкой без
// обращения к БД.
type BackupsService interface {
	// System возвращает системный статус и список резервных копий (требует глобальное право "backup").
	System(ctx context.Context, actor core.Actor) (backups.SystemStatus, error)
	// Backup создаёт немедленную резервную копию и возвращает её имя (требует глобальное право "backup").
	Backup(ctx context.Context, actor core.Actor) (backups.BackupResult, error)
}

// systemCopyDTO — DTO файла резервной копии в ответе GET /api/system.
type systemCopyDTO struct {
	Name  string    `json:"name"`
	Bytes int64     `json:"bytes"`
	Date  time.Time `json:"date"`
}

// systemResponse — DTO ответа GET /api/system: версия приложения (appVersion),
// версия PostgreSQL (version) и остальные показатели. Поле copies всегда
// сериализуется массивом (пустой список — []), а не null.
type systemResponse struct {
	AppVersion string          `json:"appVersion"`
	Version    string          `json:"version"`
	Size       int64           `json:"size"`
	Copies     []systemCopyDTO `json:"copies"`
	Time       string          `json:"time"`
	Requests   int64           `json:"requests"`
	Errors     int64           `json:"errors"`
	Uptime     string          `json:"uptime"`
	Pool       int             `json:"pool"`
}

// backupResponse — DTO ответа POST /api/backup: имя созданного файла копии.
type backupResponse struct {
	Name string `json:"name"`
}

// newSystemResponse преобразует доменный системный статус в DTO ответа,
// гарантируя не-nil срез copies.
func newSystemResponse(status backups.SystemStatus) systemResponse {
	copies := make([]systemCopyDTO, len(status.Copies))
	for i, c := range status.Copies {
		copies[i] = systemCopyDTO{Name: c.Name, Bytes: c.Bytes, Date: c.Date}
	}
	return systemResponse{
		AppVersion: status.AppVersion,
		Version:    status.Version,
		Size:       status.Size,
		Copies:     copies,
		Time:       status.Time,
		Requests:   status.Requests,
		Errors:     status.Errors,
		Uptime:     status.Uptime,
		Pool:       status.Pool,
	}
}
