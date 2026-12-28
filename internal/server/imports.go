package server

import (
	"context"
	"time"

	"github.com/anton-dev-telecom/sim-registry/internal/cards"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/imports"
)

// ImportsService — интерфейс доменных операций импорта Excel, используемый
// HTTP-обработчиками. Реализацией по умолчанию является imports.Service; в
// юнит-тестах подменяется заглушкой без обращения к БД.
type ImportsService interface {
	// Preview проверяет загруженный XLSX и возвращает заголовки либо сохранённый предпросмотр.
	Preview(ctx context.Context, actor core.Actor, token string, in imports.PreviewInput) (imports.PreviewResult, error)
	// Report загружает предпросмотр сеанса, пишет аудит и возвращает данные отчёта.
	Report(ctx context.Context, actor core.Actor, token string, in imports.ReportInput) (imports.ReportResult, error)
	// Apply подтверждает загрузку: создаёт резервную копию при необходимости и записывает изменения.
	Apply(ctx context.Context, actor core.Actor, token string, in imports.ApplyInput) error
	// Undo откатывает загрузку по идентификатору batch.
	Undo(ctx context.Context, actor core.Actor, in imports.UndoInput) error
	// Batches возвращает до 200 записей истории импорта в области видимости актора.
	Batches(ctx context.Context, actor core.Actor) ([]imports.Batch, error)
}

// importIDRequest — DTO тела запросов POST /api/apply и POST /api/undo.
type importIDRequest struct {
	ID string `json:"id"`
}

// importIssueDTO — DTO проблемной строки в ответе POST /api/preview.
type importIssueDTO struct {
	Line   int        `json:"Line"`
	Reason string     `json:"Reason"`
	V      [13]string `json:"V"`
}

// importCardDTO — DTO карточки в поле sample ответа POST /api/preview.
type importCardDTO struct {
	ID      int64      `json:"ID"`
	Version int64      `json:"Version"`
	V       [13]string `json:"V"`
}

// importPreviewHeadersResponse — DTO ответа POST /api/preview при stage=headers.
type importPreviewHeadersResponse struct {
	Headers []string `json:"headers"`
	Mapping []int    `json:"mapping"`
	Count   int      `json:"count"`
}

// importPreviewResponse — DTO ответа POST /api/preview после проверки файла.
type importPreviewResponse struct {
	ID         string           `json:"id"`
	Added      int              `json:"added"`
	Changed    int              `json:"changed"`
	Same       int              `json:"same"`
	Errors     int              `json:"errors"`
	Duplicates int              `json:"duplicates"`
	Fixed      int              `json:"fixed"`
	Issues     []importIssueDTO `json:"issues"`
	Sample     []importCardDTO  `json:"sample"`
}

// importBatchDTO — DTO записи истории импорта в ответе GET /api/batches.
type importBatchDTO struct {
	ID       string     `json:"id"`
	Actor    string     `json:"actor"`
	Dept     string     `json:"dept"`
	Created  time.Time  `json:"created"`
	Filename string     `json:"filename"`
	Mode     string     `json:"mode"`
	Added    int        `json:"added"`
	Changed  int        `json:"changed"`
	Skipped  int        `json:"skipped"`
	Fixed    int        `json:"fixed"`
	Undone   *time.Time `json:"undone"`
}

// newImportIssueDTOs преобразует проблемные строки в DTO с не-nil срезом.
func newImportIssueDTOs(list []cards.Issue) []importIssueDTO {
	out := make([]importIssueDTO, len(list))
	for i, v := range list {
		out[i] = importIssueDTO{Line: v.Line, Reason: v.Reason, V: [13]string(v.V)}
	}
	return out
}

// newImportCardDTOs преобразует карточки в DTO с не-nil срезом.
func newImportCardDTOs(list []cards.Card) []importCardDTO {
	out := make([]importCardDTO, len(list))
	for i, c := range list {
		out[i] = importCardDTO{ID: c.ID, Version: c.Version, V: [13]string(c.V)}
	}
	return out
}

// newImportPreviewHeadersResponse преобразует результат stage=headers в DTO ответа.
func newImportPreviewHeadersResponse(res imports.PreviewResult) importPreviewHeadersResponse {
	headers := res.Headers
	if headers == nil {
		headers = []string{}
	}
	mapping := res.Mapping
	if mapping == nil {
		mapping = []int{}
	}
	return importPreviewHeadersResponse{Headers: headers, Mapping: mapping, Count: res.Count}
}

// newImportPreviewResponse преобразует результат проверки файла в DTO ответа,
// гарантируя не-nil массивы issues и sample.
func newImportPreviewResponse(res imports.PreviewResult) importPreviewResponse {
	return importPreviewResponse{
		ID:         res.ID,
		Added:      res.Added,
		Changed:    res.Changed,
		Same:       res.Same,
		Errors:     res.Errors,
		Duplicates: res.Duplicates,
		Fixed:      res.Fixed,
		Issues:     newImportIssueDTOs(res.Issues),
		Sample:     newImportCardDTOs(res.Sample),
	}
}

// newImportBatchDTOs преобразует историю импорта в DTO с не-nil срезом.
func newImportBatchDTOs(list []imports.Batch) []importBatchDTO {
	out := make([]importBatchDTO, len(list))
	for i, b := range list {
		out[i] = importBatchDTO{
			ID:       b.ID,
			Actor:    b.Actor,
			Dept:     b.Dept,
			Created:  b.Created,
			Filename: b.Filename,
			Mode:     b.Mode,
			Added:    b.Added,
			Changed:  b.Changed,
			Skipped:  b.Skipped,
			Fixed:    b.Fixed,
			Undone:   b.Undone,
		}
	}
	return out
}
