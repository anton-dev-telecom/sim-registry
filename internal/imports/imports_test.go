package imports

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/anton-dev-telecom/sim-registry/internal/cards"
	"github.com/anton-dev-telecom/sim-registry/internal/core"
)

// requireProblem проверяет, что err является core.Problem с ожидаемыми кодом и
// сообщением.
func requireProblem(t *testing.T, err error, code int, msg string) {
	t.Helper()
	var p core.Problem
	if !errors.As(err, &p) {
		t.Fatalf("err = %v (%T), want core.Problem", err, err)
	}
	if p.Code != code || p.Msg != msg {
		t.Fatalf("Problem = %#v, want code=%d msg=%q", p, code, msg)
	}
}

// buildTestXLSX формирует книгу XLSX в памяти с указанными строками на первом
// листе и возвращает её байты.
func buildTestXLSX(t *testing.T, rows [][]string) []byte {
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

// importTestActor возвращает актора с правом "import" для доменных тестов импорта.
func importTestActor() core.Actor {
	return core.Actor{Login: "operator", Dept: "Запад", Rights: []string{"import"}}
}

// TestImportRequiresRights проверяет, что доменные операции импорта возвращают
// 403 при отсутствии права "import" до обращения к БД.
func TestImportRequiresRights(t *testing.T) {
	ctx := context.Background()
	var svc Service
	actor := core.Actor{Login: "guest"}

	_, err := svc.Preview(ctx, actor, "tok", PreviewInput{})
	requireProblem(t, err, 403, "Нет доступа к этой операции")

	_, err = svc.Report(ctx, actor, "tok", ReportInput{ID: "id"})
	requireProblem(t, err, 403, "Нет доступа к этой операции")

	err = svc.Apply(ctx, actor, "tok", ApplyInput{ID: "id"})
	requireProblem(t, err, 403, "Нет доступа к этой операции")

	_, err = svc.Batches(ctx, actor)
	requireProblem(t, err, 403, "Нет доступа к этой операции")

	if err := RequireImportRight(actor); err == nil {
		t.Fatal("RequireImportRight accepted actor without import right")
	}
}

// TestUndoRequiresRights проверяет, что Undo требует полный охват и права
// import, edit, archive, icc до обращения к БД.
func TestUndoRequiresRights(t *testing.T) {
	ctx := context.Background()
	var svc Service

	err := svc.Undo(ctx, core.Actor{Login: "guest"}, UndoInput{ID: "id"})
	requireProblem(t, err, 403, "Нет доступа к этой операции")

	err = svc.Undo(ctx, core.Actor{Login: "operator", Dept: "Отдел", Rights: []string{"*"}}, UndoInput{ID: "id"})
	requireProblem(t, err, 403, "Нет доступа к этой операции")

	err = svc.Undo(ctx, core.Actor{Login: "operator", Rights: []string{"import", "edit", "archive"}}, UndoInput{ID: "id"})
	requireProblem(t, err, 403, "Нет доступа к этой операции")

	err = svc.Undo(ctx, core.Actor{Login: "operator", Rights: []string{"backup", "edit", "archive", "icc"}}, UndoInput{ID: "id"})
	requireProblem(t, err, 403, "Нет доступа к этой операции")

	global := core.Actor{Login: "admin", Rights: []string{"import", "edit", "archive", "icc"}}
	if err := RequireUndoRights(global); err != nil {
		t.Fatalf("RequireUndoRights(global) = %v", err)
	}
}

// TestPreviewValidation проверяет ошибки проверки XLSX, лимиты, mapping и
// режим без обращения к БД, а также stage=headers.
func TestPreviewValidation(t *testing.T) {
	ctx := context.Background()
	svc := Service{}
	actor := importTestActor()
	validRows := [][]string{{"Назначение", "№ телефона"}, {"Связь", "9011111111"}}
	validMapping := `[0,1,-1,-1,-1,-1,-1,-1,-1,-1,-1,-1,-1]`
	validData := buildTestXLSX(t, validRows)

	t.Run("invalid xlsx", func(t *testing.T) {
		_, err := svc.Preview(ctx, actor, "tok", PreviewInput{FileName: "bad.xlsx", FileData: []byte("not a zip")})
		requireProblem(t, err, 400, "Проверьте файл XLSX")
	})

	t.Run("oversize file", func(t *testing.T) {
		_, err := svc.Preview(ctx, actor, "tok", PreviewInput{FileName: "big.xlsx", FileSize: maxPreviewFileSize + 1, FileData: validData})
		requireProblem(t, err, 400, "Файл больше 16 МБ")
	})

	t.Run("no data", func(t *testing.T) {
		data := buildTestXLSX(t, [][]string{{"Назначение", "№ телефона"}})
		_, err := svc.Preview(ctx, actor, "tok", PreviewInput{FileName: "empty.xlsx", FileData: data, Mapping: validMapping, Mode: "add"})
		requireProblem(t, err, 400, "Нет данных на первом листе")
	})

	t.Run("invalid mapping", func(t *testing.T) {
		cases := []struct {
			name    string
			mapping string
		}{
			{name: "empty", mapping: ""},
			{name: "malformed", mapping: "{"},
			{name: "wrong length", mapping: "[0,1]"},
			{name: "no phone column", mapping: `[0,-1,-1,-1,-1,-1,-1,-1,-1,-1,-1,-1,-1]`},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := svc.Preview(ctx, actor, "tok", PreviewInput{FileName: "list.xlsx", FileData: validData, Mapping: tc.mapping, Mode: "add"})
				requireProblem(t, err, 400, "Укажите столбец номера телефона")
			})
		}
	})

	t.Run("column mapping mismatch", func(t *testing.T) {
		for _, mapping := range []string{
			`[0,1,0,-1,-1,-1,-1,-1,-1,-1,-1,-1,-1]`,
			`[0,1,2,-1,-1,-1,-1,-1,-1,-1,-1,-1,-1]`,
		} {
			_, err := svc.Preview(ctx, actor, "tok", PreviewInput{FileName: "list.xlsx", FileData: validData, Mapping: mapping, Mode: "add"})
			requireProblem(t, err, 400, "Проверьте соответствие столбцов")
		}
	})

	t.Run("invalid mode", func(t *testing.T) {
		_, err := svc.Preview(ctx, actor, "tok", PreviewInput{FileName: "list.xlsx", FileData: validData, Mapping: validMapping, Mode: "replace"})
		requireProblem(t, err, 400, "Проверьте режим")
	})

	t.Run("too many columns", func(t *testing.T) {
		header := make([]string, maxPreviewColumns+1)
		for i := range header {
			header[i] = fmt.Sprintf("c%d", i)
		}
		data := buildTestXLSX(t, [][]string{header, {"x"}})
		_, err := svc.Preview(ctx, actor, "tok", PreviewInput{FileName: "wide.xlsx", FileData: data, Mapping: validMapping, Mode: "add"})
		requireProblem(t, err, 400, "Максимум 20 000 строк и 200 столбцов")
	})

	t.Run("too many rows", func(t *testing.T) {
		rows := make([][]string, maxPreviewRows+1)
		for i := range rows {
			rows[i] = []string{"x"}
		}
		data := buildTestXLSX(t, rows)
		_, err := svc.Preview(ctx, actor, "tok", PreviewInput{FileName: "long.xlsx", FileData: data, Mapping: validMapping, Mode: "add"})
		requireProblem(t, err, 400, "Максимум 20 000 строк и 200 столбцов")
	})

	t.Run("headers stage returns before mapping and mode checks", func(t *testing.T) {
		header := append([]string{}, cards.Fields...)
		header[1] = "  № телефона  "
		data := buildTestXLSX(t, [][]string{header, {"x"}})
		res, err := svc.Preview(ctx, actor, "tok", PreviewInput{FileName: "list.xlsx", FileData: data, Stage: "headers", Mode: "bad"})
		if err != nil {
			t.Fatalf("Preview headers: %v", err)
		}
		if !res.HeadersStage || res.Count != 1 || !reflect.DeepEqual(res.Headers, header) {
			t.Fatalf("headers result = %#v", res)
		}
		wantMapping := make([]int, len(cards.Fields))
		for i := range wantMapping {
			wantMapping[i] = i
		}
		if !reflect.DeepEqual(res.Mapping, wantMapping) {
			t.Fatalf("mapping = %v, want %v", res.Mapping, wantMapping)
		}
	})

	t.Run("headers stage detects missing columns as -1", func(t *testing.T) {
		header := []string{"ICC", "Назначение"}
		data := buildTestXLSX(t, [][]string{header, {"x", "y"}})
		res, err := svc.Preview(ctx, actor, "tok", PreviewInput{FileName: "list.xlsx", FileData: data, Stage: "headers"})
		if err != nil {
			t.Fatalf("Preview headers: %v", err)
		}
		if res.Mapping[0] != 1 || res.Mapping[2] != 0 || res.Mapping[1] != -1 {
			raw, _ := json.Marshal(res.Mapping)
			t.Fatalf("mapping = %s, want Назначение=1 ICC=0 phone=-1", raw)
		}
	})
}
