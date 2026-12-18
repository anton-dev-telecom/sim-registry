package cards

import (
	"fmt"
	"io"
	"strconv"

	"github.com/xuri/excelize/v2"

	"registry3/internal/core"
)

// ExcelContentType — MIME-тип книги XLSX для HTTP-ответов экспорта и отчётов.
const ExcelContentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

// Issue описывает проблемную строку импорта для отчётов о дублях и ошибках.
type Issue struct {
	Line   int
	Reason string
	V      Row
}

// WriteExcel формирует книгу XLSX (лист "SIM") и записывает её в w, не завися
// от HTTP. Заголовки столбцов соответствуют Fields; когда issues != nil,
// добавляются столбцы "Строка Excel" и "Причина". Строки list и issues
// записываются начиная со второй строки, ширина столбцов 1..15 равна 24.
// Возвращает ошибку excelize или записи в w.
func WriteExcel(w io.Writer, list []Card, issues []Issue) error {
	f := excelize.NewFile()
	defer f.Close()
	if err := f.SetSheetName("Sheet1", "SIM"); err != nil {
		return err
	}
	sw, err := f.NewStreamWriter("SIM")
	if err != nil {
		return err
	}
	if err := sw.SetColWidth(1, 15, 24); err != nil {
		return err
	}
	put := func(i int, a []string) error {
		row := make([]any, len(a))
		for j, s := range a {
			row[j] = s
		}
		return sw.SetRow(fmt.Sprintf("A%d", i), row)
	}
	head := append([]string{}, Fields...)
	if issues != nil {
		head = append(head, "Строка Excel", "Причина")
	}
	if err := put(1, head); err != nil {
		return err
	}
	for i, c := range list {
		if err := put(i+2, c.V[:]); err != nil {
			return err
		}
	}
	for i, v := range issues {
		if err := put(i+2, append(v.V[:], strconv.Itoa(v.Line), v.Reason)); err != nil {
			return err
		}
	}
	if err := sw.Flush(); err != nil {
		return err
	}
	return f.Write(w)
}

// Excel записывает книгу XLSX в HTTP-ответ q.W как вложение <name>.xlsx.
// Временная legacy-обёртка над WriteExcel для imports.Report (до шага 8);
// паникует через core.Check при ошибке формирования или записи книги.
func Excel(q *core.Req, name string, list []Card, issues []Issue) {
	q.W.Header().Set("Content-Type", ExcelContentType)
	q.W.Header().Set("Content-Disposition", "attachment; filename="+name+".xlsx")
	core.Check(WriteExcel(q.W, list, issues))
}
