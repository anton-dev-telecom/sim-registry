package imports

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/lib/pq"
	"github.com/xuri/excelize/v2"

	"registry3/internal/backups"
	"registry3/internal/cards"
	"registry3/internal/config"
	"registry3/internal/core"
)

type Plan struct {
	ID, File, Mode              string
	Added, Changed, Fixed, Same int
	Changes                     []cards.Card
	Duplicates, Errors          []cards.Issue
}

// Preview handles POST /api/preview (requires "import" right). It parses an
// XLSX upload (<= 16 MB, <= 20 000 rows x 200 columns, bounded unzip size).
// With stage=headers it returns detected column mapping; otherwise it
// validates mapping and mode ("add"/"update"), normalizes and validates rows
// against existing phones/ICCs and actor permissions, stores the resulting
// Plan in previews (30-minute TTL, replacing earlier previews of the session),
// audits the check, and returns counts with sample errors and changes.
func Preview(q *core.Req) {
	core.Require(q.Can("import"))
	core.Check(q.R.ParseMultipartForm(20 << 20))
	file, h, e := q.R.FormFile("file")
	if e != nil {
		core.Fail("Нужен файл XLSX до 16 МБ")
	}
	defer file.Close()
	if h.Size > 16<<20 {
		core.Fail("Файл больше 16 МБ")
	}
	f, e := excelize.OpenReader(file, excelize.Options{UnzipSizeLimit: 96 << 20, UnzipXMLSizeLimit: 12 << 20})
	if e != nil {
		core.Fail("Проверьте файл XLSX")
	}
	defer f.Close()
	sh := f.GetSheetName(0)
	iter, e := f.Rows(sh)
	core.Check(e)
	defer iter.Close()
	rows := [][]string{}
	for iter.Next() {
		v, e := iter.Columns()
		core.Check(e)
		if len(v) > 200 || len(rows) > 20000 {
			core.Fail("Максимум 20 000 строк и 200 столбцов")
		}
		rows = append(rows, v)
	}
	core.Check(iter.Error())
	if len(rows) < 2 {
		core.Fail("Нет данных на первом листе")
	}
	if q.R.FormValue("stage") == "headers" {
		idx := make([]int, len(cards.Fields))
		for j, n := range cards.Fields {
			idx[j] = -1
			for k, s := range rows[0] {
				if strings.EqualFold(strings.TrimSpace(s), n) {
					idx[j] = k
					break
				}
			}
		}
		q.Send(core.M{"headers": rows[0], "mapping": idx, "count": len(rows) - 1})
		return
	}
	var idx []int
	if json.Unmarshal([]byte(q.R.FormValue("mapping")), &idx) != nil || len(idx) != len(cards.Fields) || idx[1] < 0 {
		core.Fail("Укажите столбец номера телефона")
	}
	seen := map[int]bool{}
	for _, v := range idx {
		if v >= len(rows[0]) || v < -1 || seen[v] {
			core.Fail("Проверьте соответствие столбцов")
		}
		if v >= 0 {
			seen[v] = true
		}
	}
	p := Plan{Changes: []cards.Card{}, Errors: []cards.Issue{}, ID: rand.Text(), File: h.Filename, Mode: q.R.FormValue("mode")}
	if p.Mode != "add" && p.Mode != "update" {
		core.Fail("Проверьте режим")
	}
	data := make([]cards.Row, len(rows)-1)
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
	existing := map[string]cards.Card{}
	occupied := map[string]int64{}
	records, e := core.DB.Query("SELECT id,version,vals FROM phone_numbers WHERE NOT removed AND (phone=ANY($1) OR icc=ANY($2))", pq.Array(phones), pq.Array(iccs))
	core.Check(e)
	defer records.Close()
	for records.Next() {
		var c cards.Card
		var a []string
		core.Check(records.Scan(&c.ID, &c.Version, pq.Array(&a)))
		c.V = cards.Row(a)
		existing[a[1]] = c
		if a[2] != "" {
			occupied[a[2]] = c.ID
		}
	}
	core.Check(records.Err())
	tel, serial := map[string]int{}, map[string]int{}
	for i, raw := range data {
		if raw == (cards.Row{}) {
			continue
		}
		line := i + 2
		c, ok := existing[raw[1]]
		var old *cards.Row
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
		a[3] = cards.ImportIPv4(a[3])
		msg := cards.Clean(&a)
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
			p.Duplicates = append(p.Duplicates, cards.Issue{Line: line, Reason: strings.Join(why, ", "), V: raw})
			continue
		}
		if msg == "" && idx[2] >= 0 && a[2] != "" {
			cell, _ := excelize.CoordinatesToCellName(idx[2]+1, line)
			typ, e := f.GetCellType(sh, cell)
			core.Check(e)
			if typ != excelize.CellTypeSharedString && typ != excelize.CellTypeInlineString {
				msg = "ICC должен быть текстом"
			}
		}
		if msg == "" && !cards.Allowed(q.Actor, a, old) {
			msg = "Недостаточно прав для этой строки"
		}
		if msg != "" {
			p.Errors = append(p.Errors, cards.Issue{Line: line, Reason: msg, V: raw})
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
	_, e = core.DB.Exec("DELETE FROM previews WHERE created<now()-interval '30 min' OR owner_hash=$1", q.Token())
	core.Check(e)
	_, e = core.DB.Exec("INSERT INTO previews(id,owner_hash,payload) VALUES($1,$2,$3)", p.ID, q.Token(), core.JSONStr(p))
	core.Check(e)
	q.Audit("Проверка импорта", p.File)
	q.Send(core.M{"id": p.ID, "added": p.Added, "changed": p.Changed, "same": p.Same, "errors": len(p.Errors), "duplicates": len(p.Duplicates), "fixed": p.Fixed, "issues": p.Errors[:min(10, len(p.Errors))], "sample": p.Changes[:min(5, len(p.Changes))]})
}

// plan loads a non-expired (30-minute) preview owned by the current session
// token. Requires the "import" right and panics with 400 when the preview is
// missing, expired, or owned by another session.
func plan(q *core.Req, id string) Plan {
	core.Require(q.Can("import"))
	var raw []byte
	var p Plan
	if core.DB.QueryRow("SELECT payload FROM previews WHERE id=$1 AND owner_hash=$2 AND created>now()-interval '30 min'", id, q.Token()).Scan(&raw) != nil {
		core.Fail("Проверьте файл заново. Предпросмотр устарел")
	}
	core.Check(json.Unmarshal(raw, &p))
	return p
}

// Report handles GET /api/report?id=...&type=duplicates|errors: loads the
// session's preview, audits the export, and streams an XLSX report of
// duplicate or error rows.
func Report(q *core.Req) {
	p := plan(q, q.R.URL.Query().Get("id"))
	v := p.Duplicates
	name := "Duplicates"
	if q.R.URL.Query().Get("type") == "errors" {
		v = p.Errors
		name = "Errors"
	}
	q.Audit("Отчёт Excel", name+" "+p.File)
	cards.Excel(q, name, nil, v)
}

// Apply handles POST /api/apply: loads the session's preview, requires at
// least one change, optionally creates a pre-import backup (PRE_IMPORT_BACKUP,
// default "1"), and in a single transaction inserts import_sessions and writes
// card changes via cards.Write.
func Apply(q *core.Req) {
	var a struct{ ID string }
	q.Body(&a)
	p := plan(q, a.ID)
	if len(p.Changes) == 0 {
		core.Fail("Нет изменений")
	}
	if config.Env("PRE_IMPORT_BACKUP", "1") == "1" {
		backups.MakeBackup(q.Login, q.IP)
	}
	q.Begin()
	_, e := q.Tx.Exec("INSERT INTO import_sessions(id,actor,dept,filename,mode,added,changed,skipped,fixed) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)", p.ID, q.Login, q.Dept, p.File, p.Mode, p.Added, p.Changed, p.Same+len(p.Errors)+len(p.Duplicates), p.Fixed)
	core.Check(e)
	core.Check(cards.Write(legacyContext(q), legacyTx(q), p.Changes, "Импорт", p.ID))
	q.Commit()
	q.Send(core.M{})
}

// Batches handles GET /api/batches (requires "import" right): returns up to
// 200 recent import sessions within the actor's department scope.
func Batches(q *core.Req) {
	core.Require(q.Can("import"))
	q.Send(core.Query("SELECT * FROM import_sessions WHERE ($1='' OR dept=$1) ORDER BY created DESC LIMIT 200", q.Dept))
}

// Undo handles POST /api/undo. It requires global scope plus "backup",
// "import", "edit", "archive", and "icc" rights, then in one transaction marks
// the batch undone and restores audit_log snapshots: soft-deleting added rows
// and reverting updated rows with optimistic version checks. Panics with 400
// if any imported record was modified afterwards or history is missing.
func Undo(q *core.Req) {
	q.Global("backup")
	core.Require(q.Can("import") && q.Can("edit") && q.Can("archive") && q.Can("icc"))
	var a struct{ ID string }
	q.Body(&a)
	q.Begin()
	r, e := q.Tx.Exec("UPDATE import_sessions SET undone=now() WHERE id=$1 AND undone IS NULL", a.ID)
	core.Check(e)
	if n, _ := r.RowsAffected(); n != 1 {
		core.Fail("Загрузка не найдена или уже отменена")
	}
	rows, e := q.Tx.Query("SELECT number_id,version,previous FROM audit_log WHERE batch=$1 ORDER BY number_id", a.ID)
	core.Check(e)
	var changes []cards.Card
	var ids, versions []int64
	for rows.Next() {
		var c cards.Card
		var prev []string
		core.Check(rows.Scan(&c.ID, &c.Version, pq.Array(&prev)))
		if prev == nil {
			ids = append(ids, c.ID)
			versions = append(versions, c.Version)
		} else {
			c.V = cards.Row(prev)
			changes = append(changes, c)
		}
	}
	core.Check(rows.Err())
	rows.Close()
	if len(ids)+len(changes) == 0 {
		core.Fail("Не найдена история импорта")
	}
	core.Check(cards.Action(legacyContext(q), legacyTx(q), "Откат импорта", ""))
	r, e = q.Tx.Exec("UPDATE phone_numbers n SET removed=true,version=n.version+1 FROM unnest($1::bigint[],$2::bigint[]) AS a(id,v) WHERE n.id=a.id AND n.version=a.v AND NOT removed", pq.Array(ids), pq.Array(versions))
	core.Check(e)
	if n, _ := r.RowsAffected(); int(n) != len(ids) {
		core.Fail("После импорта записи менялись. Откат отменён полностью")
	}
	if len(changes) > 0 {
		core.Check(cards.Write(legacyContext(q), legacyTx(q), changes, "Откат импорта", ""))
	}
	q.Audit("Отмена загрузки", a.ID)
	q.Commit()
	q.Send(core.M{})
}

// FromV2 migrates data from a v2 schema (CLI "from-v2"): requires empty staff
// and phone_numbers tables, then in a single transaction creates the
// "Редактор 2.0" role, imports sim_users and sim_audit, and inserts sim_cards
// via cards.Write before committing.
func FromV2() {
	var empty bool
	core.Check(core.DB.QueryRow("SELECT NOT EXISTS(SELECT FROM staff) AND NOT EXISTS(SELECT FROM phone_numbers)").Scan(&empty))
	if !empty {
		core.Fail("Нужна новая схема 3.0 без пользователей и номеров")
	}
	q := &core.Req{Actor: core.Actor{Login: "migration", IP: "local"}}
	q.Begin()
	defer func() {
		if q.Tx != nil {
			q.Tx.Rollback()
		}
	}()
	_, e := q.Tx.Exec("INSERT INTO roles VALUES ('Редактор 2.0',ARRAY['create','edit','icc','import'])")
	core.Check(e)
	_, e = q.Tx.Exec(`INSERT INTO staff(login,pass,role,enabled) SELECT login,password_hash,CASE role WHEN 'admin' THEN 'Администратор' WHEN 'edit' THEN 'Редактор 2.0' ELSE 'Наблюдатель' END,role<>'off' FROM sim_users`)
	core.Check(e)
	_, e = q.Tx.Exec(`INSERT INTO audit_log(at,actor,ip,action,detail) SELECT happened::timestamptz,actor,'v2',action,detail FROM sim_audit ORDER BY id`)
	core.Check(e)
	rows, e := q.Tx.Query("SELECT ARRAY[purpose,phone,icc,ip,operator_name,tariff,location,paperwork,note,peu,'Активна','',''] FROM sim_cards ORDER BY id")
	core.Check(e)
	var list []cards.Card
	for rows.Next() {
		var a []string
		core.Check(rows.Scan(pq.Array(&a)))
		list = append(list, cards.Card{V: cards.Row(a)})
	}
	core.Check(rows.Err())
	rows.Close()
	if len(list) > 0 {
		core.Check(cards.Write(legacyContext(q), legacyTx(q), list, "Перенос 2.0", ""))
	}
	q.Commit()
}

// legacyContext возвращает контекст HTTP-запроса для legacy core.Req либо
// context.Background для CLI-операций (from-v2) без HTTP-запроса.
func legacyContext(q *core.Req) context.Context {
	if q != nil && q.R != nil {
		return q.R.Context()
	}
	return context.Background()
}

// legacyTx обёртывает активную транзакцию q.Tx в core.TxSession с актором q
// для вызова нового API cards до перевода импорта на core.InTx в шаге 8.
func legacyTx(q *core.Req) *core.TxSession {
	return core.NewTxSession(q.Tx, q.Actor)
}
