package main

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/lib/pq"
	"github.com/xuri/excelize/v2"
)

type Issue struct {
	Line   int
	Reason string
	V      Row
}
type Plan struct {
	ID, File, Mode              string
	Added, Changed, Fixed, Same int
	Changes                     []Card
	Duplicates, Errors          []Issue
}

func (q *Req) excel(name string, cards []Card, issues []Issue) {
	f := excelize.NewFile()
	defer f.Close()
	check(f.SetSheetName("Sheet1", "SIM"))
	sw, e := f.NewStreamWriter("SIM")
	check(e)
	check(sw.SetColWidth(1, 15, 24))
	put := func(i int, a []string) {
		row := make([]any, len(a))
		for j, s := range a {
			row[j] = s
		}
		check(sw.SetRow(fmt.Sprintf("A%d", i), row))
	}
	head := append([]string{}, fields...)
	if issues != nil {
		head = append(head, "Строка Excel", "Причина")
	}
	put(1, head)
	for i, c := range cards {
		put(i+2, c.V[:])
	}
	for i, v := range issues {
		put(i+2, append(v.V[:], strconv.Itoa(v.Line), v.Reason))
	}
	check(sw.Flush())
	q.w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	q.w.Header().Set("Content-Disposition", "attachment; filename="+name+".xlsx")
	check(f.Write(q.w))
}
func (q *Req) preview() {
	require(q.can("import"))
	check(q.r.ParseMultipartForm(20 << 20))
	file, h, e := q.r.FormFile("file")
	if e != nil {
		fail("Нужен файл XLSX до 16 МБ")
	}
	defer file.Close()
	if h.Size > 16<<20 {
		fail("Файл больше 16 МБ")
	}
	f, e := excelize.OpenReader(file, excelize.Options{UnzipSizeLimit: 96 << 20, UnzipXMLSizeLimit: 12 << 20})
	if e != nil {
		fail("Проверьте файл XLSX")
	}
	defer f.Close()
	sh := f.GetSheetName(0)
	iter, e := f.Rows(sh)
	check(e)
	defer iter.Close()
	rows := [][]string{}
	for iter.Next() {
		v, e := iter.Columns()
		check(e)
		if len(v) > 200 || len(rows) > 20000 {
			fail("Максимум 20 000 строк и 200 столбцов")
		}
		rows = append(rows, v)
	}
	check(iter.Error())
	if len(rows) < 2 {
		fail("Нет данных на первом листе")
	}
	if q.r.FormValue("stage") == "headers" {
		idx := make([]int, len(fields))
		for j, n := range fields {
			idx[j] = -1
			for k, s := range rows[0] {
				if strings.EqualFold(strings.TrimSpace(s), n) {
					idx[j] = k
					break
				}
			}
		}
		q.send(M{"headers": rows[0], "mapping": idx, "count": len(rows) - 1})
		return
	}
	var idx []int
	if json.Unmarshal([]byte(q.r.FormValue("mapping")), &idx) != nil || len(idx) != len(fields) || idx[1] < 0 {
		fail("Укажите столбец номера телефона")
	}
	seen := map[int]bool{}
	for _, v := range idx {
		if v >= len(rows[0]) || v < -1 || seen[v] {
			fail("Проверьте соответствие столбцов")
		}
		if v >= 0 {
			seen[v] = true
		}
	}
	p := Plan{Changes: []Card{}, Errors: []Issue{}, ID: rand.Text(), File: h.Filename, Mode: q.r.FormValue("mode")}
	if p.Mode != "add" && p.Mode != "update" {
		fail("Проверьте режим")
	}
	data := make([]Row, len(rows)-1)
	var phones, iccs []string
	for i, r := range rows[1:] {
		for j, k := range idx {
			if k >= 0 && k < len(r) {
				data[i][j] = r[k]
			}
		}
		phones = append(phones, data[i][1])
		iccs = append(iccs, strings.TrimSpace(data[i][2]))
	}
	existing := map[string]Card{}
	occupied := map[string]int64{}
	records, e := db.Query("SELECT id,version,vals FROM phone_numbers WHERE NOT removed AND (phone=ANY($1) OR icc=ANY($2))", pq.Array(phones), pq.Array(iccs))
	check(e)
	defer records.Close()
	for records.Next() {
		var c Card
		var a []string
		check(records.Scan(&c.ID, &c.Version, pq.Array(&a)))
		c.V = Row(a)
		existing[a[1]] = c
		if a[2] != "" {
			occupied[a[2]] = c.ID
		}
	}
	check(records.Err())
	tel, serial := map[string]int{}, map[string]int{}
	for i, raw := range data {
		if raw == (Row{}) {
			continue
		}
		line := i + 2
		c, ok := existing[raw[1]]
		var old *Row
		if ok {
			copy := c.V
			old = &copy
		}
		a := raw
		if ok && p.Mode == "update" {
			for j, k := range idx {
				if k < 0 {
					a[j] = c.V[j]
				}
			}
		} else if idx[11] < 0 {
			a[11] = q.Dept
		}
		a[3] = importIPv4(a[3])
		msg := clean(&a)
		why := []string{}
		if ok && (p.Mode == "add" || q.Dept != "" && c.V[11] != q.Dept) {
			why = append(why, "Телефон в базе")
		}
		if n := tel[a[1]]; n > 0 {
			why = append(why, fmt.Sprintf("Телефон в строке %d", n))
		}
		if n := serial[a[2]]; n > 0 {
			why = append(why, fmt.Sprintf("ICC в строке %d", n))
		}
		if id := occupied[a[2]]; id != 0 && (id != c.ID || p.Mode == "add") {
			why = append(why, "ICC в базе")
		}
		if len(why) > 0 {
			p.Duplicates = append(p.Duplicates, Issue{line, strings.Join(why, ", "), raw})
			continue
		}
		if msg == "" && idx[2] >= 0 && a[2] != "" {
			cell, _ := excelize.CoordinatesToCellName(idx[2]+1, line)
			typ, e := f.GetCellType(sh, cell)
			check(e)
			if typ != excelize.CellTypeSharedString && typ != excelize.CellTypeInlineString {
				msg = "ICC должен быть текстом"
			}
		}
		if msg == "" && !q.allowed(a, old) {
			msg = "Недостаточно прав для этой строки"
		}
		if msg != "" {
			p.Errors = append(p.Errors, Issue{line, msg, raw})
			continue
		}
		tel[a[1]] = line
		if a[2] != "" {
			serial[a[2]] = line
		}
		if ok && a == c.V {
			p.Same++
			continue
		}
		if idx[3] >= 0 && a[3] != raw[3] {
			p.Fixed++
		}
		if ok {
			p.Changed++
		} else {
			p.Added++
		}
		c.V = a
		p.Changes = append(p.Changes, c)
	}
	_, e = db.Exec("DELETE FROM previews WHERE created<now()-interval '30 min' OR owner_hash=$1", q.token())
	check(e)
	_, e = db.Exec("INSERT INTO previews(id,owner_hash,payload) VALUES($1,$2,$3)", p.ID, q.token(), jsonStr(p))
	check(e)
	q.audit("Проверка импорта", p.File)
	q.send(M{"id": p.ID, "added": p.Added, "changed": p.Changed, "same": p.Same, "errors": len(p.Errors), "duplicates": len(p.Duplicates), "fixed": p.Fixed, "issues": p.Errors[:min(10, len(p.Errors))], "sample": p.Changes[:min(5, len(p.Changes))]})
}
func (q *Req) plan(id string) Plan {
	require(q.can("import"))
	var raw []byte
	var p Plan
	if db.QueryRow("SELECT payload FROM previews WHERE id=$1 AND owner_hash=$2 AND created>now()-interval '30 min'", id, q.token()).Scan(&raw) != nil {
		fail("Проверьте файл заново. Предпросмотр устарел")
	}
	check(json.Unmarshal(raw, &p))
	return p
}
func (q *Req) report() {
	p := q.plan(q.r.URL.Query().Get("id"))
	v := p.Duplicates
	name := "Duplicates"
	if q.r.URL.Query().Get("type") == "errors" {
		v = p.Errors
		name = "Errors"
	}
	q.audit("Отчёт Excel", name+" "+p.File)
	q.excel(name, nil, v)
}
func (q *Req) apply() {
	var a struct{ ID string }
	q.body(&a)
	p := q.plan(a.ID)
	if len(p.Changes) == 0 {
		fail("Нет изменений")
	}
	if env("PRE_IMPORT_BACKUP", "1") == "1" {
		makeBackup(q.Login, q.IP)
	}
	q.begin()
	_, e := q.tx.Exec("INSERT INTO import_sessions(id,actor,dept,filename,mode,added,changed,skipped,fixed) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)", p.ID, q.Login, q.Dept, p.File, p.Mode, p.Added, p.Changed, p.Same+len(p.Errors)+len(p.Duplicates), p.Fixed)
	check(e)
	q.write(p.Changes, "Импорт", p.ID)
	q.commit()
	q.send(M{})
}
func (q *Req) batches() {
	require(q.can("import"))
	q.send(query("SELECT * FROM import_sessions WHERE ($1='' OR dept=$1) ORDER BY created DESC LIMIT 200", q.Dept))
}
func (q *Req) undo() {
	q.global("backup")
	require(q.can("import") && q.can("edit") && q.can("archive") && q.can("icc"))
	var a struct{ ID string }
	q.body(&a)
	q.begin()
	r, e := q.tx.Exec("UPDATE import_sessions SET undone=now() WHERE id=$1 AND undone IS NULL", a.ID)
	check(e)
	if n, _ := r.RowsAffected(); n != 1 {
		fail("Загрузка не найдена или уже отменена")
	}
	rows, e := q.tx.Query("SELECT number_id,version,previous FROM audit_log WHERE batch=$1 ORDER BY number_id", a.ID)
	check(e)
	var changes []Card
	var ids, versions []int64
	for rows.Next() {
		var c Card
		var prev []string
		check(rows.Scan(&c.ID, &c.Version, pq.Array(&prev)))
		if prev == nil {
			ids = append(ids, c.ID)
			versions = append(versions, c.Version)
		} else {
			c.V = Row(prev)
			changes = append(changes, c)
		}
	}
	check(rows.Err())
	rows.Close()
	if len(ids)+len(changes) == 0 {
		fail("Не найдена история импорта")
	}
	q.action("Откат импорта", "")
	r, e = q.tx.Exec("UPDATE phone_numbers n SET removed=true,version=n.version+1 FROM unnest($1::bigint[],$2::bigint[]) AS a(id,v) WHERE n.id=a.id AND n.version=a.v AND NOT removed", pq.Array(ids), pq.Array(versions))
	check(e)
	if n, _ := r.RowsAffected(); int(n) != len(ids) {
		fail("После импорта записи менялись. Откат отменён полностью")
	}
	if len(changes) > 0 {
		q.write(changes, "Откат импорта", "")
	}
	q.audit("Отмена загрузки", a.ID)
	q.commit()
	q.send(M{})
}
func fromV2() {
	var empty bool
	check(db.QueryRow("SELECT NOT EXISTS(SELECT FROM staff) AND NOT EXISTS(SELECT FROM phone_numbers)").Scan(&empty))
	if !empty {
		fail("Нужна новая схема 3.0 без пользователей и номеров")
	}
	q := &Req{Actor: Actor{Login: "migration", IP: "local"}}
	q.begin()
	defer func() {
		if q.tx != nil {
			q.tx.Rollback()
		}
	}()
	_, e := q.tx.Exec("INSERT INTO roles VALUES ('Редактор 2.0',ARRAY['create','edit','icc','import'])")
	check(e)
	_, e = q.tx.Exec(`INSERT INTO staff(login,pass,role,enabled) SELECT login,password_hash,CASE role WHEN 'admin' THEN 'Администратор' WHEN 'edit' THEN 'Редактор 2.0' ELSE 'Наблюдатель' END,role<>'off' FROM sim_users`)
	check(e)
	_, e = q.tx.Exec(`INSERT INTO audit_log(at,actor,ip,action,detail) SELECT happened::timestamptz,actor,'v2',action,detail FROM sim_audit ORDER BY id`)
	check(e)
	rows, e := q.tx.Query("SELECT ARRAY[purpose,phone,icc,ip,operator_name,tariff,location,paperwork,note,peu,'Активна','',''] FROM sim_cards ORDER BY id")
	check(e)
	var list []Card
	for rows.Next() {
		var a []string
		check(rows.Scan(pq.Array(&a)))
		list = append(list, Card{V: Row(a)})
	}
	check(rows.Err())
	rows.Close()
	if len(list) > 0 {
		q.write(list, "Перенос 2.0", "")
	}
	q.commit()
}
