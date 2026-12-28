package server

import (
	"bytes"
	"context"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/anton-dev-telecom/sim-registry/internal/auth"
	"github.com/anton-dev-telecom/sim-registry/internal/cards"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
	"github.com/anton-dev-telecom/sim-registry/internal/httpapi"
	"github.com/anton-dev-telecom/sim-registry/internal/imports"
)

// stubImportsService — тестовая реализация ImportsService без обращения к БД.
// Каждый метод делегирует вызов соответствующей функции или возвращает нулевой результат.
type stubImportsService struct {
	previewFn func(ctx context.Context, actor core.Actor, token string, in imports.PreviewInput) (imports.PreviewResult, error)
	reportFn  func(ctx context.Context, actor core.Actor, token string, in imports.ReportInput) (imports.ReportResult, error)
	applyFn   func(ctx context.Context, actor core.Actor, token string, in imports.ApplyInput) error
	undoFn    func(ctx context.Context, actor core.Actor, in imports.UndoInput) error
	batchesFn func(ctx context.Context, actor core.Actor) ([]imports.Batch, error)
}

// Preview вызывает previewFn заглушки.
func (s stubImportsService) Preview(ctx context.Context, actor core.Actor, token string, in imports.PreviewInput) (imports.PreviewResult, error) {
	if s.previewFn == nil {
		return imports.PreviewResult{}, nil
	}
	return s.previewFn(ctx, actor, token, in)
}

// Report вызывает reportFn заглушки.
func (s stubImportsService) Report(ctx context.Context, actor core.Actor, token string, in imports.ReportInput) (imports.ReportResult, error) {
	if s.reportFn == nil {
		return imports.ReportResult{}, nil
	}
	return s.reportFn(ctx, actor, token, in)
}

// Apply вызывает applyFn заглушки.
func (s stubImportsService) Apply(ctx context.Context, actor core.Actor, token string, in imports.ApplyInput) error {
	if s.applyFn == nil {
		return nil
	}
	return s.applyFn(ctx, actor, token, in)
}

// Undo вызывает undoFn заглушки.
func (s stubImportsService) Undo(ctx context.Context, actor core.Actor, in imports.UndoInput) error {
	if s.undoFn == nil {
		return nil
	}
	return s.undoFn(ctx, actor, in)
}

// Batches вызывает batchesFn заглушки.
func (s stubImportsService) Batches(ctx context.Context, actor core.Actor) ([]imports.Batch, error) {
	if s.batchesFn == nil {
		return nil, nil
	}
	return s.batchesFn(ctx, actor)
}

// serveImportsHandler выполняет HTTP-запрос через httpapi.Adapter с маппером
// core.MapError и, при не-nil actor, помещает актора в контекст запроса.
func serveImportsHandler(actor *core.Actor, h httpapi.HandlerFunc, req *http.Request) *httptest.ResponseRecorder {
	return serveCardsHandler(actor, h, req)
}

// makePreviewXLSX формирует книгу XLSX в памяти с указанными строками на первом
// листе для HTTP-тестов импорта.
func makePreviewXLSX(t *testing.T, rows [][]string) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	sw, err := f.NewStreamWriter("Sheet1")
	if err != nil {
		t.Fatalf("NewStreamWriter: %v", err)
	}
	for i, row := range rows {
		cells := make([]any, len(row))
		for j, s := range row {
			cells[j] = s
		}
		if err := sw.SetRow(fmt.Sprintf("A%d", i+1), cells); err != nil {
			t.Fatalf("SetRow %d: %v", i+1, err)
		}
	}
	if err := sw.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatalf("Write: %v", err)
	}
	return buf.Bytes()
}

// newPreviewMultipartRequest создаёт multipart-запрос с полями fields и, если
// filename не пуст, файлом "file" с содержимым data.
func newPreviewMultipartRequest(t *testing.T, method, path string, fields map[string]string, filename string, data []byte) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatalf("WriteField %s: %v", k, err)
		}
	}
	if filename != "" {
		part, err := mw.CreateFormFile("file", filename)
		if err != nil {
			t.Fatalf("CreateFormFile: %v", err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatalf("write file part: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("multipart close: %v", err)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Registry", "sim")
	return req
}

// TestImportsPreviewHandler проверяет POST /api/preview: разбор multipart и
// передачу полей в сервис, JSON-контракт headers и обычного предпросмотра,
// ошибки отсутствующего/большого файла, права и реальные ошибки валидации XLSX.
func TestImportsPreviewHandler(t *testing.T) {
	actor := core.Actor{Login: "operator", Dept: "Запад", Rights: []string{"import"}}

	t.Run("headers stage maps multipart fields and response", func(t *testing.T) {
		var gotActor core.Actor
		var gotToken string
		var gotInput imports.PreviewInput
		svc := stubImportsService{
			previewFn: func(_ context.Context, a core.Actor, token string, in imports.PreviewInput) (imports.PreviewResult, error) {
				gotActor, gotToken, gotInput = a, token, in
				return imports.PreviewResult{
					HeadersStage: true,
					Headers:      []string{"Назначение", "№ телефона"},
					Mapping:      []int{0, 1, -1},
					Count:        3,
				}, nil
			},
		}
		req := newPreviewMultipartRequest(t, http.MethodPost, "/api/preview", map[string]string{
			"stage":   "headers",
			"mapping": "[0,1]",
			"mode":    "update",
		}, "list.xlsx", []byte("xlsx-bytes"))
		req.RemoteAddr = "203.0.113.7:1234"
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "raw-token"})
		rec := serveImportsHandler(&actor, NewImportsHandlers(svc).Preview, req)
		want := "{\"headers\":[\"Назначение\",\"№ телефона\"],\"mapping\":[0,1,-1],\"count\":3}\n"
		if rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Fatalf("status=%d body=%q, want %q", rec.Code, rec.Body.String(), want)
		}
		if ct := rec.Header().Get("Content-Type"); ct != httpapi.ContentTypeJSON {
			t.Fatalf("Content-Type = %q", ct)
		}
		if gotActor.Login != "operator" || gotActor.Dept != "Запад" || gotActor.IP != "203.0.113.7" {
			t.Fatalf("actor = %#v", gotActor)
		}
		if gotToken != auth.HashToken("raw-token") {
			t.Fatalf("token = %q, want %q", gotToken, auth.HashToken("raw-token"))
		}
		if gotInput.FileName != "list.xlsx" || gotInput.FileSize != int64(len("xlsx-bytes")) || string(gotInput.FileData) != "xlsx-bytes" ||
			gotInput.Stage != "headers" || gotInput.Mapping != "[0,1]" || gotInput.Mode != "update" {
			t.Fatalf("PreviewInput = %#v", gotInput)
		}
	})

	t.Run("preview response keeps issue and sample field names", func(t *testing.T) {
		row := cards.Row{1: "9011111111"}
		svc := stubImportsService{
			previewFn: func(_ context.Context, _ core.Actor, _ string, _ imports.PreviewInput) (imports.PreviewResult, error) {
				return imports.PreviewResult{
					ID:         "preview-1",
					Added:      2,
					Changed:    1,
					Same:       4,
					Fixed:      1,
					Errors:     1,
					Duplicates: 2,
					Issues:     []cards.Issue{{Line: 5, Reason: "Телефон в базе", V: row}},
					Sample:     []cards.Card{{ID: 7, Version: 3, V: row}},
				}, nil
			},
		}
		req := newPreviewMultipartRequest(t, http.MethodPost, "/api/preview", map[string]string{"mode": "add", "mapping": "[0,1]"}, "list.xlsx", []byte("x"))
		rec := serveImportsHandler(&actor, NewImportsHandlers(svc).Preview, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if got["id"] != "preview-1" || got["added"] != float64(2) || got["changed"] != float64(1) ||
			got["same"] != float64(4) || got["errors"] != float64(1) || got["duplicates"] != float64(2) || got["fixed"] != float64(1) {
			t.Fatalf("unexpected response: %v", got)
		}
		issues, ok := got["issues"].([]any)
		if !ok || len(issues) != 1 {
			t.Fatalf("issues = %v", got["issues"])
		}
		issue := issues[0].(map[string]any)
		if len(issue) != 3 || issue["Line"] != float64(5) || issue["Reason"] != "Телефон в базе" {
			t.Fatalf("issue = %v", issue)
		}
		values, ok := issue["V"].([]any)
		if !ok || len(values) != 13 || values[1] != "9011111111" {
			t.Fatalf("issue V = %v", issue["V"])
		}
		sample, ok := got["sample"].([]any)
		if !ok || len(sample) != 1 {
			t.Fatalf("sample = %v", got["sample"])
		}
		card := sample[0].(map[string]any)
		if len(card) != 3 || card["ID"] != float64(7) || card["Version"] != float64(3) {
			t.Fatalf("sample card = %v", card)
		}
	})

	t.Run("empty issues and sample serialize as arrays", func(t *testing.T) {
		svc := stubImportsService{
			previewFn: func(_ context.Context, _ core.Actor, _ string, _ imports.PreviewInput) (imports.PreviewResult, error) {
				return imports.PreviewResult{ID: "preview-2"}, nil
			},
		}
		req := newPreviewMultipartRequest(t, http.MethodPost, "/api/preview", map[string]string{"mode": "add"}, "list.xlsx", []byte("x"))
		rec := serveImportsHandler(&actor, NewImportsHandlers(svc).Preview, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"issues":[]`) || !strings.Contains(rec.Body.String(), `"sample":[]`) {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
	})

	t.Run("missing file rejected before service", func(t *testing.T) {
		called := false
		svc := stubImportsService{
			previewFn: func(_ context.Context, _ core.Actor, _ string, _ imports.PreviewInput) (imports.PreviewResult, error) {
				called = true
				return imports.PreviewResult{}, nil
			},
		}
		req := newPreviewMultipartRequest(t, http.MethodPost, "/api/preview", map[string]string{"mode": "add"}, "", nil)
		rec := serveImportsHandler(&actor, NewImportsHandlers(svc).Preview, req)
		if called {
			t.Fatal("service must not be called without file")
		}
		assertPlainError(t, rec, http.StatusBadRequest, "Нужен файл XLSX до 16 МБ\n")
	})

	t.Run("missing import right checked before multipart parsing", func(t *testing.T) {
		called := false
		svc := stubImportsService{
			previewFn: func(_ context.Context, _ core.Actor, _ string, _ imports.PreviewInput) (imports.PreviewResult, error) {
				called = true
				return imports.PreviewResult{}, nil
			},
		}
		req := httptest.NewRequest(http.MethodPost, "/api/preview", strings.NewReader("not multipart"))
		rec := serveImportsHandler(&core.Actor{Login: "guest"}, NewImportsHandlers(svc).Preview, req)
		if called {
			t.Fatal("service must not be called without import right")
		}
		assertPlainError(t, rec, http.StatusForbidden, "Нет доступа к этой операции\n")
	})

	t.Run("oversize file rejected before service", func(t *testing.T) {
		called := false
		svc := stubImportsService{
			previewFn: func(_ context.Context, _ core.Actor, _ string, _ imports.PreviewInput) (imports.PreviewResult, error) {
				called = true
				return imports.PreviewResult{}, nil
			},
		}
		big := make([]byte, importMaxFileSize+1)
		req := newPreviewMultipartRequest(t, http.MethodPost, "/api/preview", map[string]string{"mode": "add"}, "big.xlsx", big)
		rec := serveImportsHandler(&actor, NewImportsHandlers(svc).Preview, req)
		if called {
			t.Fatal("service must not be called for oversize file")
		}
		assertPlainError(t, rec, http.StatusBadRequest, "Файл больше 16 МБ\n")
	})

	t.Run("real service validation errors over multipart", func(t *testing.T) {
		h := NewImportsHandlers(nil)
		header := []string{"Назначение", "№ телефона"}
		validData := makePreviewXLSX(t, [][]string{header, {"Связь", "9011111111"}})
		validMapping := `[0,1,-1,-1,-1,-1,-1,-1,-1,-1,-1,-1,-1]`
		wideHeader := make([]string, 201)
		for i := range wideHeader {
			wideHeader[i] = fmt.Sprintf("c%d", i)
		}
		cases := []struct {
			name     string
			fields   map[string]string
			filename string
			data     []byte
			status   int
			body     string
		}{
			{
				name:     "invalid xlsx",
				fields:   map[string]string{"mode": "add", "mapping": validMapping},
				filename: "bad.xlsx",
				data:     []byte("not a zip"),
				status:   http.StatusBadRequest,
				body:     "Проверьте файл XLSX\n",
			},
			{
				name:     "no data",
				fields:   map[string]string{"mode": "add", "mapping": validMapping},
				filename: "empty.xlsx",
				data:     makePreviewXLSX(t, [][]string{header}),
				status:   http.StatusBadRequest,
				body:     "Нет данных на первом листе\n",
			},
			{
				name:     "invalid mapping",
				fields:   map[string]string{"mode": "add", "mapping": "{"},
				filename: "list.xlsx",
				data:     validData,
				status:   http.StatusBadRequest,
				body:     "Укажите столбец номера телефона\n",
			},
			{
				name:     "mapping column mismatch",
				fields:   map[string]string{"mode": "add", "mapping": "[0,1,0,-1,-1,-1,-1,-1,-1,-1,-1,-1,-1]"},
				filename: "list.xlsx",
				data:     validData,
				status:   http.StatusBadRequest,
				body:     "Проверьте соответствие столбцов\n",
			},
			{
				name:     "invalid mode",
				fields:   map[string]string{"mode": "replace", "mapping": validMapping},
				filename: "list.xlsx",
				data:     validData,
				status:   http.StatusBadRequest,
				body:     "Проверьте режим\n",
			},
			{
				name:     "too many columns",
				fields:   map[string]string{"mode": "add", "mapping": validMapping},
				filename: "wide.xlsx",
				data:     makePreviewXLSX(t, [][]string{wideHeader, {"x"}}),
				status:   http.StatusBadRequest,
				body:     "Максимум 20 000 строк и 200 столбцов\n",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				req := newPreviewMultipartRequest(t, http.MethodPost, "/api/preview", tc.fields, tc.filename, tc.data)
				rec := serveImportsHandler(&actor, h.Preview, req)
				assertPlainError(t, rec, tc.status, tc.body)
			})
		}

		t.Run("headers stage succeeds over multipart", func(t *testing.T) {
			fieldsHeader := append([]string{}, cards.Fields...)
			data := makePreviewXLSX(t, [][]string{fieldsHeader, {"x"}})
			req := newPreviewMultipartRequest(t, http.MethodPost, "/api/preview", map[string]string{"stage": "headers", "mode": "bad"}, "list.xlsx", data)
			rec := serveImportsHandler(&actor, h.Preview, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
			}
			var got importPreviewHeadersResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			wantMapping := make([]int, len(cards.Fields))
			for i := range wantMapping {
				wantMapping[i] = i
			}
			if got.Count != 1 || !reflect.DeepEqual(got.Headers, fieldsHeader) || !reflect.DeepEqual(got.Mapping, wantMapping) {
				t.Fatalf("headers response = %#v", got)
			}
		})
	})

	t.Run("missing actor returns 401", func(t *testing.T) {
		called := false
		svc := stubImportsService{
			previewFn: func(_ context.Context, _ core.Actor, _ string, _ imports.PreviewInput) (imports.PreviewResult, error) {
				called = true
				return imports.PreviewResult{}, nil
			},
		}
		req := newPreviewMultipartRequest(t, http.MethodPost, "/api/preview", nil, "list.xlsx", []byte("x"))
		rec := serveImportsHandler(nil, NewImportsHandlers(svc).Preview, req)
		if called {
			t.Fatal("service must not be called without actor")
		}
		assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
	})
}

// TestImportsServicePreviewTransaction проверяет реальный imports.Service.Preview:
// удаление старых предпросмотров, вставка нового и аудит идут одной транзакцией,
// а ошибка аудита откатывает замену и сохраняет прежний предпросмотр.
func TestImportsServicePreviewTransaction(t *testing.T) {
	actor := core.Actor{Login: "operator", Dept: "Запад", Rights: []string{"import", "create"}}
	owner := auth.HashToken("preview-session")
	oldPayload := `{"ID":"old-preview","File":"old.xlsx"}`
	mapping := `[0,1,-1,-1,-1,-1,-1,-1,-1,-1,-1,-1,-1]`
	data := makePreviewXLSX(t, [][]string{{"Назначение", "№ телефона"}, {"Связь", "9011111111"}})
	makeRequest := func() *http.Request {
		req := newPreviewMultipartRequest(t, http.MethodPost, "/api/preview",
			map[string]string{"mode": "add", "mapping": mapping}, "list.xlsx", data)
		req.RemoteAddr = "203.0.113.9:1234"
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "preview-session"})
		return req
	}

	t.Run("delete insert and audit commit in one transaction", func(t *testing.T) {
		cfg := &stubDBConfig{previewRows: map[string]string{owner: oldPayload}}
		useStubDB(t, cfg)
		rec := serveImportsHandler(&actor, NewImportsHandlers(imports.Service{}).Preview, makeRequest())

		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		var res importPreviewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if res.ID == "" || res.Added != 1 {
			t.Fatalf("preview response = %#v", res)
		}
		if cfg.commits.Load() != 1 || cfg.rollbacks.Load() != 0 {
			t.Fatalf("commits=%d rollbacks=%d, want 1 and 0", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		execs := cfg.recordedExecs()
		assertExecQuery(t, execs, "DELETE FROM previews")
		assertExecQuery(t, execs, "INSERT INTO previews")
		assertAuditAction(t, execs, "Проверка импорта", "operator")
		payload, ok := cfg.previewPayload(owner)
		if !ok || payload == oldPayload || !strings.Contains(payload, res.ID) {
			t.Fatalf("preview payload = %q (ok=%v), want new preview %q", payload, ok, res.ID)
		}
	})

	t.Run("audit error rolls back and keeps previous preview", func(t *testing.T) {
		silenceLogs(t)
		cfg := &stubDBConfig{
			previewRows: map[string]string{owner: oldPayload},
			execErrByMatch: map[string]error{
				"INSERT INTO audit_log": &fakeSQLError{state: "08006"},
			},
		}
		useStubDB(t, cfg)
		rec := serveImportsHandler(&actor, NewImportsHandlers(imports.Service{}).Preview, makeRequest())

		assertPlainError(t, rec, http.StatusInternalServerError, core.ErrMsgInternal+"\n")
		if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
			t.Fatalf("commits=%d rollbacks=%d, want 0 and 1", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		execs := cfg.recordedExecs()
		assertExecQuery(t, execs, "DELETE FROM previews")
		assertExecQuery(t, execs, "INSERT INTO previews")
		assertExecQuery(t, execs, "INSERT INTO audit_log")
		payload, ok := cfg.previewPayload(owner)
		if !ok || payload != oldPayload {
			t.Fatalf("preview payload = %q (ok=%v), want previous %q", payload, ok, oldPayload)
		}
	})
}

// TestImportsServiceApplyDeletesPreview проверяет реальный imports.Service.Apply:
// удаление предпросмотра по id и owner_hash входит в транзакцию, ошибка
// удаления или нулевое число строк откатывает загрузку, а повторный Apply
// возвращает 400 до создания новой резервной копии.
func TestImportsServiceApplyDeletesPreview(t *testing.T) {
	actor := core.Actor{Login: "operator", Dept: "Запад", Rights: []string{"import"}}
	owner := auth.HashToken("apply-session")
	plan := imports.Plan{
		ID:      "preview-1",
		File:    "list.xlsx",
		Mode:    "add",
		Added:   1,
		Changes: []cards.Card{{ID: 0, Version: 0, V: writeTestRow("Запад")}},
	}
	payloadBytes, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	payload := string(payloadBytes)
	makeRequest := func() *http.Request {
		req := newAuthTestRequest(http.MethodPost, "/api/apply", `{"id":"preview-1"}`, "apply-session")
		req.RemoteAddr = "203.0.113.9:1234"
		return req
	}
	newConfig := func() *stubDBConfig {
		return &stubDBConfig{
			previewRows: map[string]string{owner: payload},
			execRowsByMatch: map[string]int64{
				"UPDATE phone_numbers n SET": 0,
				"INSERT INTO phone_numbers(": 1,
			},
		}
	}
	execIndex := func(execs []stubCall, fragment string) int {
		for i, call := range execs {
			if strings.Contains(call.query, fragment) {
				return i
			}
		}
		t.Fatalf("query %q not found in execs: %+v", fragment, execs)
		return -1
	}
	dumpCount := func(dir string) int {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".dump") {
				n++
			}
		}
		return n
	}

	t.Run("successful apply deletes preview after cards write", func(t *testing.T) {
		t.Setenv("PRE_IMPORT_BACKUP", "0")
		cfg := newConfig()
		useStubDB(t, cfg)
		rec := serveImportsHandler(&actor, NewImportsHandlers(imports.Service{}).Apply, makeRequest())

		if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if cfg.commits.Load() != 1 || cfg.rollbacks.Load() != 0 {
			t.Fatalf("commits=%d rollbacks=%d, want 1 and 0", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		execs := cfg.recordedExecs()
		del := assertExecQuery(t, execs, "DELETE FROM previews WHERE id=$1 AND owner_hash=$2")
		if len(del.args) != 2 || del.args[0] != "preview-1" || del.args[1] != owner {
			t.Fatalf("delete args = %v, want preview-1 and %q", del.args, owner)
		}
		sessionIndex := execIndex(execs, "INSERT INTO import_sessions")
		writeIndex := execIndex(execs, "INSERT INTO phone_numbers(")
		deleteIndex := execIndex(execs, "DELETE FROM previews WHERE id=$1 AND owner_hash=$2")
		if sessionIndex >= writeIndex || writeIndex >= deleteIndex {
			t.Fatalf("exec order session=%d write=%d delete=%d, want session < write < delete", sessionIndex, writeIndex, deleteIndex)
		}
		if _, ok := cfg.previewPayload(owner); ok {
			t.Fatal("preview still exists after successful apply")
		}
	})

	t.Run("delete error rolls back card writes and keeps preview", func(t *testing.T) {
		silenceLogs(t)
		t.Setenv("PRE_IMPORT_BACKUP", "0")
		cfg := newConfig()
		cfg.execErrByMatch = map[string]error{
			"DELETE FROM previews": &fakeSQLError{state: "08006"},
		}
		useStubDB(t, cfg)
		rec := serveImportsHandler(&actor, NewImportsHandlers(imports.Service{}).Apply, makeRequest())

		assertPlainError(t, rec, http.StatusInternalServerError, core.ErrMsgInternal+"\n")
		if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
			t.Fatalf("commits=%d rollbacks=%d, want 0 and 1", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		execs := cfg.recordedExecs()
		assertExecQuery(t, execs, "INSERT INTO import_sessions")
		assertExecQuery(t, execs, "INSERT INTO phone_numbers(")
		assertExecQuery(t, execs, "DELETE FROM previews WHERE id=$1 AND owner_hash=$2")
		if got, ok := cfg.previewPayload(owner); !ok || got != payload {
			t.Fatalf("preview payload = %q (ok=%v), want %q", got, ok, payload)
		}
	})

	t.Run("zero deleted rows rolls back and returns stale error", func(t *testing.T) {
		t.Setenv("PRE_IMPORT_BACKUP", "0")
		cfg := newConfig()
		cfg.execRowsByMatch["DELETE FROM previews"] = 0
		useStubDB(t, cfg)
		rec := serveImportsHandler(&actor, NewImportsHandlers(imports.Service{}).Apply, makeRequest())

		assertPlainError(t, rec, http.StatusBadRequest, "Проверьте файл заново. Предпросмотр устарел\n")
		if cfg.commits.Load() != 0 || cfg.rollbacks.Load() != 1 {
			t.Fatalf("commits=%d rollbacks=%d, want 0 and 1", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		if got, ok := cfg.previewPayload(owner); !ok || got != payload {
			t.Fatalf("preview payload = %q (ok=%v), want %q", got, ok, payload)
		}
	})

	t.Run("repeat apply returns 400 without new backup", func(t *testing.T) {
		t.Setenv("PRE_IMPORT_BACKUP", "1")
		backupDir := t.TempDir()
		t.Setenv("BACKUP_DIR", backupDir)
		installFakePGDump(t)
		cfg := newConfig()
		useStubDB(t, cfg)

		rec := serveImportsHandler(&actor, NewImportsHandlers(imports.Service{}).Apply, makeRequest())
		if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
			t.Fatalf("first apply: status=%d body=%q", rec.Code, rec.Body.String())
		}
		if got := dumpCount(backupDir); got != 1 {
			t.Fatalf("backup files after first apply = %d, want 1", got)
		}

		rec = serveImportsHandler(&actor, NewImportsHandlers(imports.Service{}).Apply, makeRequest())
		assertPlainError(t, rec, http.StatusBadRequest, "Проверьте файл заново. Предпросмотр устарел\n")
		if got := dumpCount(backupDir); got != 1 {
			t.Fatalf("backup files after repeat apply = %d, want 1", got)
		}
		if cfg.commits.Load() != 1 || cfg.rollbacks.Load() != 0 {
			t.Fatalf("commits=%d rollbacks=%d, want 1 and 0", cfg.commits.Load(), cfg.rollbacks.Load())
		}
		backupAudits := 0
		for _, call := range cfg.recordedExecs() {
			if strings.Contains(call.query, "INSERT INTO audit_log(actor,ip,action,detail)") {
				backupAudits++
			}
		}
		if backupAudits != 1 {
			t.Fatalf("backup audit entries = %d, want 1", backupAudits)
		}
	})
}

// TestImportsApplyHandler проверяет POST /api/apply: регистронезависимый
// разбор id, передачу токена/актора, ответ {} и ошибки JSON, прав и сервиса.
func TestImportsApplyHandler(t *testing.T) {
	actor := core.Actor{Login: "operator", Dept: "Запад", Rights: []string{"import"}}

	t.Run("applies lowercase and uppercase id", func(t *testing.T) {
		for _, body := range []string{`{"id":"batch-1"}`, `{"ID":"batch-1"}`} {
			var gotActor core.Actor
			var gotToken string
			var gotInput imports.ApplyInput
			svc := stubImportsService{
				applyFn: func(_ context.Context, a core.Actor, token string, in imports.ApplyInput) error {
					gotActor, gotToken, gotInput = a, token, in
					return nil
				},
			}
			req := httptest.NewRequest(http.MethodPost, "/api/apply", strings.NewReader(body))
			req.RemoteAddr = "203.0.113.9:1234"
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "raw-token"})
			rec := serveImportsHandler(&actor, NewImportsHandlers(svc).Apply, req)
			if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
				t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
			}
			if gotActor.Login != "operator" || gotActor.Dept != "Запад" || gotActor.IP != "203.0.113.9" {
				t.Fatalf("actor = %#v", gotActor)
			}
			if gotToken != auth.HashToken("raw-token") || gotInput.ID != "batch-1" {
				t.Fatalf("token=%q input=%#v", gotToken, gotInput)
			}
		}
	})

	t.Run("invalid json rejected before rights and service", func(t *testing.T) {
		called := false
		svc := stubImportsService{
			applyFn: func(_ context.Context, _ core.Actor, _ string, _ imports.ApplyInput) error {
				called = true
				return nil
			},
		}
		rec := serveImportsHandler(&core.Actor{Login: "guest"}, NewImportsHandlers(svc).Apply,
			httptest.NewRequest(http.MethodPost, "/api/apply", strings.NewReader("{")))
		if called {
			t.Fatal("service must not be called for invalid json")
		}
		assertPlainError(t, rec, http.StatusBadRequest, "Неверный формат запроса\n")
	})

	t.Run("missing import right returns 403", func(t *testing.T) {
		called := false
		svc := stubImportsService{
			applyFn: func(_ context.Context, _ core.Actor, _ string, _ imports.ApplyInput) error {
				called = true
				return nil
			},
		}
		rec := serveImportsHandler(&core.Actor{Login: "guest"}, NewImportsHandlers(svc).Apply,
			httptest.NewRequest(http.MethodPost, "/api/apply", strings.NewReader(`{"id":"batch-1"}`)))
		if called {
			t.Fatal("service must not be called without import right")
		}
		assertPlainError(t, rec, http.StatusForbidden, "Нет доступа к этой операции\n")
	})

	t.Run("service errors mapped", func(t *testing.T) {
		cases := []struct {
			name string
			err  error
			body string
		}{
			{"no changes", core.Problem{Code: 400, Msg: "Нет изменений"}, "Нет изменений\n"},
			{"stale preview", core.Problem{Code: 400, Msg: "Проверьте файл заново. Предпросмотр устарел"}, "Проверьте файл заново. Предпросмотр устарел\n"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				svc := stubImportsService{
					applyFn: func(_ context.Context, _ core.Actor, _ string, _ imports.ApplyInput) error {
						return tc.err
					},
				}
				rec := serveImportsHandler(&actor, NewImportsHandlers(svc).Apply,
					httptest.NewRequest(http.MethodPost, "/api/apply", strings.NewReader(`{"id":"batch-1"}`)))
				assertPlainError(t, rec, http.StatusBadRequest, tc.body)
			})
		}
	})

	t.Run("missing actor returns 401", func(t *testing.T) {
		called := false
		svc := stubImportsService{
			applyFn: func(_ context.Context, _ core.Actor, _ string, _ imports.ApplyInput) error {
				called = true
				return nil
			},
		}
		rec := serveImportsHandler(nil, NewImportsHandlers(svc).Apply,
			httptest.NewRequest(http.MethodPost, "/api/apply", strings.NewReader(`{"id":"batch-1"}`)))
		if called {
			t.Fatal("service must not be called without actor")
		}
		assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
	})
}

// TestImportsUndoHandler проверяет POST /api/undo: достаточность полного охвата
// и прав import, edit, archive, icc (без права backup), проверку прав до разбора
// тела, разбор id, ответ {} и маппинг ошибок сервиса.
func TestImportsUndoHandler(t *testing.T) {
	global := core.Actor{Login: "admin", Rights: []string{"import", "edit", "archive", "icc"}}

	t.Run("passes id to service and returns empty object", func(t *testing.T) {
		var gotActor core.Actor
		var gotInput imports.UndoInput
		svc := stubImportsService{
			undoFn: func(_ context.Context, a core.Actor, in imports.UndoInput) error {
				gotActor, gotInput = a, in
				return nil
			},
		}
		rec := serveImportsHandler(&global, NewImportsHandlers(svc).Undo,
			httptest.NewRequest(http.MethodPost, "/api/undo", strings.NewReader(`{"ID":"batch-1"}`)))
		if rec.Code != http.StatusOK || rec.Body.String() != "{}\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if gotActor.Login != "admin" || gotInput.ID != "batch-1" {
			t.Fatalf("actor=%#v input=%#v", gotActor, gotInput)
		}
	})

	t.Run("rights checked before body decoding", func(t *testing.T) {
		actors := []core.Actor{
			{Login: "guest"},
			{Login: "backup-only", Rights: []string{"backup", "edit", "archive", "icc"}},
			{Login: "scoped", Dept: "Запад", Rights: []string{"*"}},
			{Login: "scoped-import", Dept: "Запад", Rights: []string{"import", "edit", "archive", "icc"}},
			{Login: "noicc", Rights: []string{"import", "edit", "archive"}},
			{Login: "noimport", Rights: []string{"edit", "archive", "icc"}},
		}
		for _, actor := range actors {
			called := false
			svc := stubImportsService{
				undoFn: func(_ context.Context, _ core.Actor, _ imports.UndoInput) error {
					called = true
					return nil
				},
			}
			rec := serveImportsHandler(&actor, NewImportsHandlers(svc).Undo,
				httptest.NewRequest(http.MethodPost, "/api/undo", strings.NewReader("{")))
			if called {
				t.Fatalf("%s: service called without undo rights", actor.Login)
			}
			assertPlainError(t, rec, http.StatusForbidden, "Нет доступа к этой операции\n")
		}
	})

	t.Run("invalid json and service errors mapped", func(t *testing.T) {
		svc := stubImportsService{}
		rec := serveImportsHandler(&global, NewImportsHandlers(svc).Undo,
			httptest.NewRequest(http.MethodPost, "/api/undo", strings.NewReader("{")))
		assertPlainError(t, rec, http.StatusBadRequest, "Неверный формат запроса\n")

		cases := []string{
			"Загрузка не найдена или уже отменена",
			"Не найдена история импорта",
			"После импорта записи менялись. Откат отменён полностью",
		}
		for _, msg := range cases {
			failing := stubImportsService{
				undoFn: func(_ context.Context, _ core.Actor, _ imports.UndoInput) error {
					return core.Problem{Code: 400, Msg: msg}
				},
			}
			rec = serveImportsHandler(&global, NewImportsHandlers(failing).Undo,
				httptest.NewRequest(http.MethodPost, "/api/undo", strings.NewReader(`{"id":"batch-1"}`)))
			assertPlainError(t, rec, http.StatusBadRequest, msg+"\n")
		}
	})

	t.Run("missing actor returns 401", func(t *testing.T) {
		called := false
		svc := stubImportsService{
			undoFn: func(_ context.Context, _ core.Actor, _ imports.UndoInput) error {
				called = true
				return nil
			},
		}
		rec := serveImportsHandler(nil, NewImportsHandlers(svc).Undo,
			httptest.NewRequest(http.MethodPost, "/api/undo", strings.NewReader(`{"id":"batch-1"}`)))
		if called {
			t.Fatal("service must not be called without actor")
		}
		assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
	})
}

// TestImportsBatchesHandler проверяет GET /api/batches: JSON-контракт полей
// истории импорта, пустой массив вместо null, право import и ошибки сервиса.
func TestImportsBatchesHandler(t *testing.T) {
	actor := core.Actor{Login: "operator", Dept: "Запад", Rights: []string{"import"}}
	created := time.Date(2026, 12, 18, 10, 20, 30, 0, time.UTC)
	undone := time.Date(2026, 12, 18, 11, 0, 0, 0, time.UTC)

	t.Run("returns lowercase batch fields and timestamps", func(t *testing.T) {
		var gotActor core.Actor
		svc := stubImportsService{
			batchesFn: func(_ context.Context, a core.Actor) ([]imports.Batch, error) {
				gotActor = a
				return []imports.Batch{
					{ID: "b1", Actor: "operator", Dept: "Запад", Created: created, Filename: "list.xlsx", Mode: "add", Added: 1, Changed: 2, Skipped: 3, Fixed: 4},
					{ID: "b2", Actor: "admin", Dept: "", Created: created, Filename: "old.xlsx", Mode: "update", Added: 0, Changed: 0, Skipped: 5, Fixed: 0, Undone: &undone},
				}, nil
			},
		}
		req := httptest.NewRequest(http.MethodGet, "/api/batches", nil)
		rec := serveImportsHandler(&actor, NewImportsHandlers(svc).Batches, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		if gotActor.Login != "operator" || gotActor.Dept != "Запад" {
			t.Fatalf("actor = %#v", gotActor)
		}
		var got []map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("batches = %v", got)
		}
		first := got[0]
		if first["id"] != "b1" || first["actor"] != "operator" || first["dept"] != "Запад" || first["filename"] != "list.xlsx" ||
			first["mode"] != "add" || first["added"] != float64(1) || first["changed"] != float64(2) ||
			first["skipped"] != float64(3) || first["fixed"] != float64(4) || first["created"] != "2026-12-18T10:20:30Z" || first["undone"] != nil {
			t.Fatalf("first batch = %v", first)
		}
		if len(first) != 11 {
			t.Fatalf("first batch fields = %d, want 11", len(first))
		}
		if got[1]["undone"] != "2026-12-18T11:00:00Z" {
			t.Fatalf("second batch undone = %v", got[1]["undone"])
		}
		if _, err := time.Parse(time.RFC3339, first["created"].(string)); err != nil {
			t.Fatalf("created timestamp is not RFC3339: %v", err)
		}
	})

	t.Run("nil batches serialize as empty array", func(t *testing.T) {
		svc := stubImportsService{}
		rec := serveImportsHandler(&actor, NewImportsHandlers(svc).Batches, httptest.NewRequest(http.MethodGet, "/api/batches", nil))
		if rec.Code != http.StatusOK || rec.Body.String() != "[]\n" {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
	})

	t.Run("missing import right and service error mapped", func(t *testing.T) {
		called := false
		svc := stubImportsService{
			batchesFn: func(_ context.Context, _ core.Actor) ([]imports.Batch, error) {
				called = true
				return nil, nil
			},
		}
		rec := serveImportsHandler(&core.Actor{Login: "guest"}, NewImportsHandlers(svc).Batches, httptest.NewRequest(http.MethodGet, "/api/batches", nil))
		if called {
			t.Fatal("service must not be called without import right")
		}
		assertPlainError(t, rec, http.StatusForbidden, "Нет доступа к этой операции\n")

		failing := stubImportsService{
			batchesFn: func(_ context.Context, _ core.Actor) ([]imports.Batch, error) {
				return nil, core.Problem{Code: 500, Msg: core.ErrMsgInternal}
			},
		}
		silenceLogs(t)
		rec = serveImportsHandler(&actor, NewImportsHandlers(failing).Batches, httptest.NewRequest(http.MethodGet, "/api/batches", nil))
		assertPlainError(t, rec, http.StatusInternalServerError, core.ErrMsgInternal+"\n")
	})

	t.Run("missing actor returns 401", func(t *testing.T) {
		called := false
		svc := stubImportsService{
			batchesFn: func(_ context.Context, _ core.Actor) ([]imports.Batch, error) {
				called = true
				return nil, nil
			},
		}
		rec := serveImportsHandler(nil, NewImportsHandlers(svc).Batches, httptest.NewRequest(http.MethodGet, "/api/batches", nil))
		if called {
			t.Fatal("service must not be called without actor")
		}
		assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
	})
}

// TestImportsReportHandler проверяет GET /api/report: передачу параметров в
// сервис, заголовки и содержимое XLSX-отчётов duplicates/errors, ошибки прав и
// сервиса без выставления файловых заголовков.
func TestImportsReportHandler(t *testing.T) {
	actor := core.Actor{Login: "operator", Dept: "Запад", Rights: []string{"import"}}
	issue := cards.Issue{
		Line:   5,
		Reason: "Телефон в базе",
		V:      cards.Row{0: "Связь", 1: "9011111111", 2: "89000000000000111111", 4: "МТС", 10: "Активна", 11: "Запад"},
	}

	t.Run("duplicates and errors reports have headers and report columns", func(t *testing.T) {
		for _, tc := range []struct {
			reportType string
			wantName   string
		}{
			{reportType: "duplicates", wantName: "Duplicates"},
			{reportType: "errors", wantName: "Errors"},
		} {
			t.Run(tc.reportType, func(t *testing.T) {
				var gotActor core.Actor
				var gotToken string
				var gotInput imports.ReportInput
				svc := stubImportsService{
					reportFn: func(_ context.Context, a core.Actor, token string, in imports.ReportInput) (imports.ReportResult, error) {
						gotActor, gotToken, gotInput = a, token, in
						return imports.ReportResult{Name: tc.wantName, Issues: []cards.Issue{issue}}, nil
					},
				}
				req := httptest.NewRequest(http.MethodGet, "/api/report?id=preview-1&type="+tc.reportType, nil)
				req.RemoteAddr = "203.0.113.12:4444"
				req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "raw-token"})
				rec := serveImportsHandler(&actor, NewImportsHandlers(svc).Report, req)
				if rec.Code != http.StatusOK {
					t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
				}
				if gotActor.Login != "operator" || gotActor.IP != "203.0.113.12" || gotToken != auth.HashToken("raw-token") {
					t.Fatalf("actor=%#v token=%q", gotActor, gotToken)
				}
				if gotInput.ID != "preview-1" || gotInput.Type != tc.reportType {
					t.Fatalf("ReportInput = %#v", gotInput)
				}
				if ct := rec.Header().Get("Content-Type"); ct != cards.ExcelContentType {
					t.Fatalf("Content-Type = %q, want %q", ct, cards.ExcelContentType)
				}
				if cd := rec.Header().Get("Content-Disposition"); cd != "attachment; filename="+tc.wantName+".xlsx" {
					t.Fatalf("Content-Disposition = %q", cd)
				}
				f, err := excelize.OpenReader(bytes.NewReader(rec.Body.Bytes()))
				if err != nil {
					t.Fatalf("response is not a valid xlsx: %v", err)
				}
				defer func() { _ = f.Close() }()
				if sheets := f.GetSheetList(); !reflect.DeepEqual(sheets, []string{"SIM"}) {
					t.Fatalf("sheets = %v", sheets)
				}
				rows, err := f.GetRows("SIM")
				if err != nil {
					t.Fatalf("GetRows: %v", err)
				}
				wantHead := append(append([]string{}, cards.Fields...), "Строка Excel", "Причина")
				if len(rows) != 2 || !reflect.DeepEqual(rows[0], wantHead) {
					t.Fatalf("rows = %v, want header %v", rows, wantHead)
				}
				wantRow := append(append([]string{}, issue.V[:]...), strconv.Itoa(issue.Line), issue.Reason)
				if !reflect.DeepEqual(rows[1], wantRow) {
					t.Fatalf("issue row = %v, want %v", rows[1], wantRow)
				}
			})
		}
	})

	t.Run("nil issues still produce report columns", func(t *testing.T) {
		svc := stubImportsService{
			reportFn: func(_ context.Context, _ core.Actor, _ string, _ imports.ReportInput) (imports.ReportResult, error) {
				return imports.ReportResult{Name: "Errors"}, nil
			},
		}
		rec := serveImportsHandler(&actor, NewImportsHandlers(svc).Report,
			httptest.NewRequest(http.MethodGet, "/api/report?id=preview-1&type=errors", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
		}
		f, err := excelize.OpenReader(bytes.NewReader(rec.Body.Bytes()))
		if err != nil {
			t.Fatalf("open xlsx: %v", err)
		}
		defer func() { _ = f.Close() }()
		rows, err := f.GetRows("SIM")
		if err != nil {
			t.Fatalf("GetRows: %v", err)
		}
		wantHead := append(append([]string{}, cards.Fields...), "Строка Excel", "Причина")
		if len(rows) != 1 || !reflect.DeepEqual(rows[0], wantHead) {
			t.Fatalf("rows = %v, want single header %v", rows, wantHead)
		}
	})

	t.Run("missing import right returns 403 without file headers", func(t *testing.T) {
		called := false
		svc := stubImportsService{
			reportFn: func(_ context.Context, _ core.Actor, _ string, _ imports.ReportInput) (imports.ReportResult, error) {
				called = true
				return imports.ReportResult{Name: "Duplicates"}, nil
			},
		}
		rec := serveImportsHandler(&core.Actor{Login: "guest"}, NewImportsHandlers(svc).Report,
			httptest.NewRequest(http.MethodGet, "/api/report?id=preview-1&type=duplicates", nil))
		if called {
			t.Fatal("service must not be called without import right")
		}
		assertPlainError(t, rec, http.StatusForbidden, "Нет доступа к этой операции\n")
		if rec.Header().Get("Content-Disposition") != "" {
			t.Fatal("error response must not set Content-Disposition")
		}
	})

	t.Run("service error mapped without file headers", func(t *testing.T) {
		svc := stubImportsService{
			reportFn: func(_ context.Context, _ core.Actor, _ string, _ imports.ReportInput) (imports.ReportResult, error) {
				return imports.ReportResult{}, core.Problem{Code: 400, Msg: "Проверьте файл заново. Предпросмотр устарел"}
			},
		}
		rec := serveImportsHandler(&actor, NewImportsHandlers(svc).Report,
			httptest.NewRequest(http.MethodGet, "/api/report?id=missing&type=duplicates", nil))
		assertPlainError(t, rec, http.StatusBadRequest, "Проверьте файл заново. Предпросмотр устарел\n")
		if rec.Header().Get("Content-Disposition") != "" {
			t.Fatal("error response must not set Content-Disposition")
		}
	})

	t.Run("missing actor returns 401", func(t *testing.T) {
		svc := stubImportsService{}
		rec := serveImportsHandler(nil, NewImportsHandlers(svc).Report,
			httptest.NewRequest(http.MethodGet, "/api/report?id=preview-1&type=duplicates", nil))
		assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
	})
}

// TestImportsServiceLoadPlanErrors проверяет реальный imports.Service:
// отсутствие предпросмотра даёт прежний 400, ошибка БД — 500.
func TestImportsServiceLoadPlanErrors(t *testing.T) {
	actor := core.Actor{Login: "operator", Rights: []string{"import"}}

	t.Run("database error returns 500 instead of 400", func(t *testing.T) {
		silenceLogs(t)
		cfg := &stubDBConfig{
			queryErrByMatch: map[string]error{
				"SELECT payload FROM previews": &fakeSQLError{state: "08006"},
			},
		}
		useStubDB(t, cfg)
		req := newAuthTestRequest(http.MethodGet, "/api/report?id=preview-1&type=duplicates", "", "")
		rec := serveImportsHandler(&actor, NewImportsHandlers(imports.Service{}).Report, req)
		assertPlainError(t, rec, http.StatusInternalServerError, core.ErrMsgInternal+"\n")
		if rec.Header().Get("Content-Disposition") != "" {
			t.Fatal("error response must not set Content-Disposition")
		}
	})

	t.Run("missing preview returns 400 stale message", func(t *testing.T) {
		useStubDB(t, &stubDBConfig{})
		req := newAuthTestRequest(http.MethodGet, "/api/report?id=missing&type=duplicates", "", "")
		rec := serveImportsHandler(&actor, NewImportsHandlers(imports.Service{}).Report, req)
		assertPlainError(t, rec, http.StatusBadRequest, "Проверьте файл заново. Предпросмотр устарел\n")
	})
}

// TestImportsRoutesWithStubService проверяет сквозную маршрутизацию всех 5
// import-маршрутов через newMux: requireAuth загружает актора, обработчики
// вызывают подменённый ImportsService, без сеанса возвращается 401.
func TestImportsRoutesWithStubService(t *testing.T) {
	sessionRow := [][]driver.Value{{"operator", "Администратор", "", "{*}", false}}
	useStubDB(t, &stubDBConfig{queryRowsByMatch: map[string][][]driver.Value{
		"UPDATE sessions SET seen=now()": sessionRow,
	}})

	var calls []string
	var gotActors []core.Actor
	svc := stubImportsService{
		previewFn: func(_ context.Context, a core.Actor, _ string, _ imports.PreviewInput) (imports.PreviewResult, error) {
			calls = append(calls, "POST /api/preview")
			gotActors = append(gotActors, a)
			return imports.PreviewResult{HeadersStage: true, Headers: []string{}, Mapping: []int{}, Count: 0}, nil
		},
		applyFn: func(_ context.Context, a core.Actor, _ string, _ imports.ApplyInput) error {
			calls = append(calls, "POST /api/apply")
			gotActors = append(gotActors, a)
			return nil
		},
		reportFn: func(_ context.Context, a core.Actor, _ string, _ imports.ReportInput) (imports.ReportResult, error) {
			calls = append(calls, "GET /api/report")
			gotActors = append(gotActors, a)
			return imports.ReportResult{Name: "Errors", Issues: []cards.Issue{}}, nil
		},
		undoFn: func(_ context.Context, a core.Actor, _ imports.UndoInput) error {
			calls = append(calls, "POST /api/undo")
			gotActors = append(gotActors, a)
			return nil
		},
		batchesFn: func(_ context.Context, a core.Actor) ([]imports.Batch, error) {
			calls = append(calls, "GET /api/batches")
			gotActors = append(gotActors, a)
			return []imports.Batch{}, nil
		},
	}
	h := httpapi.Chain(newMux(testAssets(), apiRoutesWithServices(nil, nil, svc, nil)),
		httpapi.SecurityHeaders,
		httpapi.RecoverPanicsWith(httpapi.WithErrorMapper(core.MapError)),
	)

	makeReq := func(key string) *http.Request {
		var req *http.Request
		switch key {
		case "POST /api/preview":
			req = newPreviewMultipartRequest(t, http.MethodPost, "/api/preview", map[string]string{"stage": "headers"}, "list.xlsx", []byte("x"))
		case "POST /api/apply":
			req = newAuthTestRequest(http.MethodPost, "/api/apply", `{"id":"b1"}`, "session-raw")
		case "GET /api/report":
			req = newAuthTestRequest(http.MethodGet, "/api/report?id=b1&type=errors", "", "session-raw")
		case "POST /api/undo":
			req = newAuthTestRequest(http.MethodPost, "/api/undo", `{"id":"b1"}`, "session-raw")
		case "GET /api/batches":
			req = newAuthTestRequest(http.MethodGet, "/api/batches", "", "session-raw")
		}
		req.Header.Set("X-Registry", "sim")
		if _, err := req.Cookie(auth.CookieName); err != nil {
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "session-raw"})
		}
		req.RemoteAddr = "198.51.100.77:4321"
		return req
	}

	keys := []string{"POST /api/preview", "POST /api/apply", "GET /api/report", "POST /api/undo", "GET /api/batches"}
	for _, key := range keys {
		t.Run(key, func(t *testing.T) {
			calls, gotActors = nil, nil
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, makeReq(key))
			if rec.Code != http.StatusOK {
				t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
			}
			if len(calls) != 1 || calls[0] != key || len(gotActors) != 1 {
				t.Fatalf("calls=%v actors=%v, want [%s]", calls, gotActors, key)
			}
			if a := gotActors[0]; a.Login != "operator" || a.IP != "198.51.100.77" {
				t.Fatalf("actor = %#v", a)
			}

			unauth := makeReq(key)
			unauth.Header.Del("Cookie")
			rec = httptest.NewRecorder()
			h.ServeHTTP(rec, unauth)
			assertPlainError(t, rec, http.StatusUnauthorized, "Сеанс завершён\n")
			if len(calls) != 1 {
				t.Fatal("service must not be called without a session")
			}
		})
	}
}
