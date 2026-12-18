package cards

import (
	"bytes"
	"errors"
	"io"
	"reflect"
	"testing"

	"github.com/xuri/excelize/v2"
)

// TestWriteExcelCards проверяет формирование книги XLSX с листом "SIM",
// заголовками Fields и строками карточек без дополнительных колонок issues.
func TestWriteExcelCards(t *testing.T) {
	cards := []Card{
		{ID: 1, Version: 2, V: Row{"Связь", "9011111111", "89000000000000111111", "10.0.0.1", "МТС", "Модем", "Офис", "", "Примечание", "", "Активна", "Запад", "Трекер"}},
		{ID: 2, Version: 1, V: Row{"Резерв", "9022222222", "", "", "Теле2", "", "Склад", "", "", "", "Резерв", "Восток", ""}},
	}
	var buf bytes.Buffer
	if err := WriteExcel(&buf, cards, nil); err != nil {
		t.Fatalf("WriteExcel: %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	defer f.Close()

	if got := f.GetSheetList(); !reflect.DeepEqual(got, []string{"SIM"}) {
		t.Fatalf("sheets = %v, want [SIM]", got)
	}
	rows, err := f.GetRows("SIM")
	if err != nil {
		t.Fatalf("GetRows: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows count = %d, want 3", len(rows))
	}
	if !reflect.DeepEqual(rows[0], Fields) {
		t.Fatalf("header = %v, want %v", rows[0], Fields)
	}
	for i, c := range cards {
		// GetRows опускает пустые ячейки в конце строки, поэтому сравниваем
		// значимый префикс строки карточки.
		want := c.V[:]
		for len(want) > 0 && want[len(want)-1] == "" {
			want = want[:len(want)-1]
		}
		if !reflect.DeepEqual(rows[i+1], want) {
			t.Errorf("row %d = %v, want %v", i+1, rows[i+1], want)
		}
	}
	assertExcelWidths(t, f, 15)
}

// TestWriteExcelIssues проверяет дополнительные колонки «Строка Excel» и «Причина»
// при не-nil issues (включая пустой срез issues и пустую книгу отчёта).
func TestWriteExcelIssues(t *testing.T) {
	t.Run("with issues", func(t *testing.T) {
		issues := []Issue{
			{Line: 3, Reason: "Телефон в базе", V: Row{1: "9011111111", 4: "МТС"}},
			{Line: 7, Reason: "Проверьте статус", V: Row{1: "9022222222", 10: "Неизвестно"}},
		}
		var buf bytes.Buffer
		if err := WriteExcel(&buf, nil, issues); err != nil {
			t.Fatalf("WriteExcel: %v", err)
		}
		f, err := excelize.OpenReader(&buf)
		if err != nil {
			t.Fatalf("OpenReader: %v", err)
		}
		defer f.Close()

		rows, err := f.GetRows("SIM")
		if err != nil {
			t.Fatalf("GetRows: %v", err)
		}
		wantHead := append(append([]string{}, Fields...), "Строка Excel", "Причина")
		if len(rows) != 3 || !reflect.DeepEqual(rows[0], wantHead) {
			t.Fatalf("header = %v, want %v", rows[0], wantHead)
		}
		wantRow1 := append(append([]string{}, issues[0].V[:]...), "3", "Телефон в базе")
		if !reflect.DeepEqual(rows[1], wantRow1) {
			t.Fatalf("issue row 1 = %v, want %v", rows[1], wantRow1)
		}
		wantRow2 := append(append([]string{}, issues[1].V[:]...), "7", "Проверьте статус")
		if !reflect.DeepEqual(rows[2], wantRow2) {
			t.Fatalf("issue row 2 = %v, want %v", rows[2], wantRow2)
		}
		assertExcelWidths(t, f, 15)
	})

	t.Run("empty non-nil issues adds report columns", func(t *testing.T) {
		var buf bytes.Buffer
		if err := WriteExcel(&buf, nil, []Issue{}); err != nil {
			t.Fatalf("WriteExcel: %v", err)
		}
		f, err := excelize.OpenReader(&buf)
		if err != nil {
			t.Fatalf("OpenReader: %v", err)
		}
		defer f.Close()
		rows, err := f.GetRows("SIM")
		if err != nil {
			t.Fatalf("GetRows: %v", err)
		}
		wantHead := append(append([]string{}, Fields...), "Строка Excel", "Причина")
		if len(rows) != 1 || !reflect.DeepEqual(rows[0], wantHead) {
			t.Fatalf("rows = %v, want single header %v", rows, wantHead)
		}
	})

	t.Run("empty cards without issues", func(t *testing.T) {
		var buf bytes.Buffer
		if err := WriteExcel(&buf, nil, nil); err != nil {
			t.Fatalf("WriteExcel: %v", err)
		}
		f, err := excelize.OpenReader(&buf)
		if err != nil {
			t.Fatalf("OpenReader: %v", err)
		}
		defer f.Close()
		rows, err := f.GetRows("SIM")
		if err != nil {
			t.Fatalf("GetRows: %v", err)
		}
		if len(rows) != 1 || !reflect.DeepEqual(rows[0], Fields) {
			t.Fatalf("rows = %v, want single header %v", rows, Fields)
		}
	})
}

// TestWriteExcelWriterError проверяет возврат ошибки при сбое записи в io.Writer.
func TestWriteExcelWriterError(t *testing.T) {
	wantErr := errors.New("disk full")
	err := WriteExcel(failingWriter{err: wantErr}, []Card{{V: Row{1: "9011111111"}}}, nil)
	if !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}
}

// failingWriter — тестовый io.Writer, всегда возвращающий заданную ошибку.
type failingWriter struct {
	err error
}

// Write возвращает ошибку failingWriter без записи данных.
func (w failingWriter) Write([]byte) (int, error) {
	return 0, w.err
}

// assertExcelWidths проверяет ширину столбцов 1..n в книге XLSX.
func assertExcelWidths(t *testing.T, f *excelize.File, n int) {
	t.Helper()
	for col := 1; col <= n; col++ {
		name, err := excelize.ColumnNumberToName(col)
		if err != nil {
			t.Fatalf("ColumnNumberToName(%d): %v", col, err)
		}
		width, err := f.GetColWidth("SIM", name)
		if err != nil {
			t.Fatalf("GetColWidth(%s): %v", name, err)
		}
		if width != 24 {
			t.Errorf("col %s width = %v, want 24", name, width)
		}
	}
}

// Проверка соответствия failingWriter интерфейсу io.Writer на этапе компиляции.
var _ io.Writer = failingWriter{}
