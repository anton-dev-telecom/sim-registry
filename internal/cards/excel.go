package cards

import (
	"fmt"
	"strconv"

	"github.com/xuri/excelize/v2"

	"registry3/internal/core"
)

type Issue struct {
	Line   int
	Reason string
	V      Row
}

// Excel streams an XLSX workbook ("SIM" sheet) to q.W as an attachment named
// <name>.xlsx. When issues is non-nil, two extra columns ("Строка Excel",
// "Причина") are appended for import error or duplicate reports. Panics via
// core.Check on workbook or write errors.
func Excel(q *core.Req, name string, list []Card, issues []Issue) {
	f := excelize.NewFile()
	defer f.Close()
	core.Check(f.SetSheetName("Sheet1", "SIM"))
	sw, e := f.NewStreamWriter("SIM")
	core.Check(e)
	core.Check(sw.SetColWidth(1, 15, 24))
	put := func(i int, a []string) {
		row := make([]any, len(a))
		for j, s := range a {
			row[j] = s
		}
		core.Check(sw.SetRow(fmt.Sprintf("A%d", i), row))
	}
	head := append([]string{}, Fields...)
	if issues != nil {
		head = append(head, "Строка Excel", "Причина")
	}
	put(1, head)
	for i, c := range list {
		put(i+2, c.V[:])
	}
	for i, v := range issues {
		put(i+2, append(v.V[:], strconv.Itoa(v.Line), v.Reason))
	}
	core.Check(sw.Flush())
	q.W.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	q.W.Header().Set("Content-Disposition", "attachment; filename="+name+".xlsx")
	core.Check(f.Write(q.W))
}
