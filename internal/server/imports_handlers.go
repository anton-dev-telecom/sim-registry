package server

import (
	"bytes"
	"io"
	"net/http"

	"github.com/anton-dev-telecom/sim-registry/internal/cards"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
	"github.com/anton-dev-telecom/sim-registry/internal/imports"
)

const (
	// importMultipartMemory — лимит памяти разбора multipart-формы /api/preview.
	importMultipartMemory = 20 << 20
	// importMaxFileSize — максимальный размер файла XLSX в запросе /api/preview.
	importMaxFileSize = 16 << 20
)

// ImportsHandlers содержит HTTP-обработчики маршрутов импорта Excel.
type ImportsHandlers struct {
	service ImportsService
}

// NewImportsHandlers создаёт обработчики импорта с сервисом svc.
// Если svc равен nil, используется imports.Service{}.
func NewImportsHandlers(svc ImportsService) *ImportsHandlers {
	if svc == nil {
		svc = imports.Service{}
	}
	return &ImportsHandlers{service: svc}
}

// Preview обрабатывает POST /api/preview: до разбора multipart проверяет право
// "import", разбирает форму с лимитом 20 МиБ, извлекает файл "file" (≤ 16 МБ)
// и поля stage, mapping, mode, вызывает сервис и возвращает заголовки либо
// результат проверки в JSON.
func (h *ImportsHandlers) Preview(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	if err := imports.RequireImportRight(actor); err != nil {
		return err
	}
	if err := r.ParseMultipartForm(importMultipartMemory); err != nil {
		return err
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		return core.Problem{Code: http.StatusBadRequest, Msg: "Нужен файл XLSX до 16 МБ"}
	}
	defer file.Close()
	if header.Size > importMaxFileSize {
		return core.Problem{Code: http.StatusBadRequest, Msg: "Файл больше 16 МБ"}
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return err
	}
	res, err := h.service.Preview(r.Context(), actor, sessionToken(r), imports.PreviewInput{
		FileName: header.Filename,
		FileSize: header.Size,
		FileData: data,
		Stage:    r.FormValue("stage"),
		Mapping:  r.FormValue("mapping"),
		Mode:     r.FormValue("mode"),
	})
	if err != nil {
		return err
	}
	if res.HeadersStage {
		return httpapi.WriteJSON(w, http.StatusOK, newImportPreviewHeadersResponse(res))
	}
	return httpapi.WriteJSON(w, http.StatusOK, newImportPreviewResponse(res))
}

// Report обрабатывает GET /api/report?id=...&type=duplicates|errors: проверяет
// право "import", получает данные отчёта через сервис, формирует книгу XLSX в
// буфер через cards.WriteExcel и отдаёт её вложением <Name>.xlsx. Заголовки
// ответа выставляются только после успешного формирования книги.
func (h *ImportsHandlers) Report(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	if err := imports.RequireImportRight(actor); err != nil {
		return err
	}
	query := r.URL.Query()
	res, err := h.service.Report(r.Context(), actor, sessionToken(r), imports.ReportInput{
		ID:   query.Get("id"),
		Type: query.Get("type"),
	})
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	issues := res.Issues
	if issues == nil {
		issues = []cards.Issue{}
	}
	if err := cards.WriteExcel(&buf, nil, issues); err != nil {
		return core.ToProblem(err)
	}
	w.Header().Set("Content-Type", cards.ExcelContentType)
	w.Header().Set("Content-Disposition", "attachment; filename="+res.Name+".xlsx")
	w.WriteHeader(http.StatusOK)
	_, err = w.Write(buf.Bytes())
	return err
}

// Apply обрабатывает POST /api/apply: разбирает JSON {"id": ...}, проверяет
// право "import", вызывает сервис подтверждения загрузки и возвращает {}.
func (h *ImportsHandlers) Apply(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	var req importIDRequest
	if err := httpapi.DecodeJSON(w, r, &req, 0); err != nil {
		return err
	}
	if err := imports.RequireImportRight(actor); err != nil {
		return err
	}
	if err := h.service.Apply(r.Context(), actor, sessionToken(r), imports.ApplyInput{ID: req.ID}); err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, struct{}{})
}

// Undo обрабатывает POST /api/undo: до разбора тела проверяет полный охват
// (dept == "") и права "import", "edit", "archive", "icc", разбирает JSON
// {"id": ...}, вызывает сервис отката загрузки и возвращает {}.
func (h *ImportsHandlers) Undo(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	if err := imports.RequireUndoRights(actor); err != nil {
		return err
	}
	var req importIDRequest
	if err := httpapi.DecodeJSON(w, r, &req, 0); err != nil {
		return err
	}
	if err := h.service.Undo(r.Context(), actor, imports.UndoInput{ID: req.ID}); err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, struct{}{})
}

// Batches обрабатывает GET /api/batches: проверяет право "import" и возвращает
// до 200 записей истории импорта в области подразделения актора.
func (h *ImportsHandlers) Batches(w http.ResponseWriter, r *http.Request) error {
	actor, err := requestActor(r)
	if err != nil {
		return err
	}
	if err := imports.RequireImportRight(actor); err != nil {
		return err
	}
	list, err := h.service.Batches(r.Context(), actor)
	if err != nil {
		return err
	}
	return httpapi.WriteJSON(w, http.StatusOK, newImportBatchDTOs(list))
}
