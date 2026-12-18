package imports

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"
	"github.com/xuri/excelize/v2"

	"registry3/internal/backups"
	"registry3/internal/cards"
	"registry3/internal/config"
	"registry3/internal/core"
)

const (
	// maxPreviewFileSize — максимальный допустимый размер загружаемого XLSX.
	maxPreviewFileSize = 16 << 20
	// maxPreviewRows — максимальное число строк первого листа (включая заголовок).
	maxPreviewRows = 20000
	// maxPreviewColumns — максимальное число столбцов первого листа.
	maxPreviewColumns = 200
	// maxPreviewIssues — число ошибок, возвращаемых в предпросмотре.
	maxPreviewIssues = 10
	// maxPreviewSample — число примеров карточек, возвращаемых в предпросмотре.
	maxPreviewSample = 5
)

// Plan — сохранённый предпросмотр импорта: идентификатор, файл, режим,
// счётчики, список изменений и проблемные строки. Сериализуется целиком в
// таблицу previews и загружается оттуда по id+owner_hash в течение 30 минут.
type Plan struct {
	ID, File, Mode              string
	Added, Changed, Fixed, Same int
	Changes                     []cards.Card
	Duplicates, Errors          []cards.Issue
}

// Batch — запись истории импорта из таблицы import_sessions.
type Batch struct {
	ID       string
	Actor    string
	Dept     string
	Created  time.Time
	Filename string
	Mode     string
	Added    int
	Changed  int
	Skipped  int
	Fixed    int
	Undone   *time.Time
}

// PreviewInput — разобранные HTTP-слоем данные запроса POST /api/preview:
// имя, размер и содержимое файла XLSX, стадия проверки, mapping и режим.
type PreviewInput struct {
	FileName string
	FileSize int64
	FileData []byte
	Stage    string
	Mapping  string
	Mode     string
}

// PreviewResult — результат проверки файла. Для stage=headers заполнены
// HeadersStage, Headers, Mapping и Count; иначе — ID, счётчики, Issues (до 10
// ошибок) и Sample (до 5 изменений).
type PreviewResult struct {
	HeadersStage bool
	Headers      []string
	Mapping      []int
	Count        int
	ID           string
	Added        int
	Changed      int
	Same         int
	Fixed        int
	Errors       int
	Duplicates   int
	Issues       []cards.Issue
	Sample       []cards.Card
}

// ReportInput — параметры запроса GET /api/report: идентификатор предпросмотра
// и тип отчёта ("duplicates" или "errors").
type ReportInput struct {
	ID   string
	Type string
}

// ReportResult — данные XLSX-отчёта: имя файла без расширения и проблемные
// строки для cards.WriteExcel.
type ReportResult struct {
	Name   string
	Issues []cards.Issue
}

// ApplyInput — параметры подтверждения загрузки POST /api/apply.
type ApplyInput struct {
	ID string
}

// UndoInput — параметры отката загрузки POST /api/undo.
type UndoInput struct {
	ID string
}

// Service реализует доменные операции импорта Excel. Методы не зависят от
// HTTP: принимают контекст, актора, хеш токена сеанса и типизированные входные
// данные, возвращают типизированные результаты и ошибки core.Problem либо
// нормализованные ошибки БД.
type Service struct {
	DB *sql.DB
}

// db возвращает пул БД сервиса или общий core.DB, если поле DB не задано.
func (svc Service) db() *sql.DB {
	if svc.DB != nil {
		return svc.DB
	}
	return core.DB
}

// RequireImportRight возвращает ошибку 403 «Нет доступа к этой операции»,
// если у актора нет права "import".
func RequireImportRight(actor core.Actor) error {
	if !cards.Can(actor, "import") {
		return core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
	}
	return nil
}

// RequireUndoRights проверяет глобальные права, необходимые для отката
// загрузки: отсутствие подразделения (dept == "") и права "backup", "import",
// "edit", "archive", "icc". При их отсутствии возвращает ошибку 403
// «Нет доступа к этой операции».
func RequireUndoRights(actor core.Actor) error {
	if err := cards.RequireGlobal(actor, "backup"); err != nil {
		return err
	}
	if !cards.Can(actor, "import") || !cards.Can(actor, "edit") || !cards.Can(actor, "archive") || !cards.Can(actor, "icc") {
		return core.Problem{Code: 403, Msg: "Нет доступа к этой операции"}
	}
	return nil
}

// Preview проверяет загруженный XLSX (не более 16 МБ, 20 000 строк и 200
// столбцов, с прежними ограничениями распаковки excelize). Требует право
// "import" (403). При Stage == "headers" возвращает найденное соответствие
// заголовков без проверки mapping и режима. Иначе разбирает mapping и режим
// ("add"/"update"), сверяет строки с существующими телефонами/ICC, проверяет
// права на строки (cards.Allowed), фиксирует IP через cards.ImportIPv4 и
// сохраняет Plan в previews с TTL 30 минут (заменяя старые предпросмотры
// сеанса), записывает аудит «Проверка импорта» и возвращает счётчики, первые
// ошибки и примеры изменений. token — SHA-256 хеш токена cookie сеанса.
func (svc Service) Preview(ctx context.Context, actor core.Actor, token string, in PreviewInput) (PreviewResult, error) {
	if err := RequireImportRight(actor); err != nil {
		return PreviewResult{}, err
	}
	if in.FileSize > maxPreviewFileSize || len(in.FileData) > maxPreviewFileSize {
		return PreviewResult{}, core.Problem{Code: 400, Msg: "Файл больше 16 МБ"}
	}
	f, err := excelize.OpenReader(bytes.NewReader(in.FileData), excelize.Options{UnzipSizeLimit: 96 << 20, UnzipXMLSizeLimit: 12 << 20})
	if err != nil {
		return PreviewResult{}, core.Problem{Code: 400, Msg: "Проверьте файл XLSX"}
	}
	defer f.Close()
	sh := f.GetSheetName(0)
	iter, err := f.Rows(sh)
	if err != nil {
		return PreviewResult{}, core.ToProblem(err)
	}
	defer iter.Close()
	rows := [][]string{}
	for iter.Next() {
		v, err := iter.Columns()
		if err != nil {
			return PreviewResult{}, core.ToProblem(err)
		}
		if len(v) > maxPreviewColumns || len(rows) >= maxPreviewRows {
			return PreviewResult{}, core.Problem{Code: 400, Msg: "Максимум 20 000 строк и 200 столбцов"}
		}
		rows = append(rows, v)
	}
	if err := iter.Error(); err != nil {
		return PreviewResult{}, core.ToProblem(err)
	}
	if len(rows) < 2 {
		return PreviewResult{}, core.Problem{Code: 400, Msg: "Нет данных на первом листе"}
	}
	if in.Stage == "headers" {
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
		return PreviewResult{HeadersStage: true, Headers: rows[0], Mapping: idx, Count: len(rows) - 1}, nil
	}
	var idx []int
	if json.Unmarshal([]byte(in.Mapping), &idx) != nil || len(idx) != len(cards.Fields) || idx[1] < 0 {
		return PreviewResult{}, core.Problem{Code: 400, Msg: "Укажите столбец номера телефона"}
	}
	seen := map[int]bool{}
	for _, v := range idx {
		if v >= len(rows[0]) || v < -1 || seen[v] {
			return PreviewResult{}, core.Problem{Code: 400, Msg: "Проверьте соответствие столбцов"}
		}
		if v >= 0 {
			seen[v] = true
		}
	}
	p := Plan{Changes: []cards.Card{}, Errors: []cards.Issue{}, ID: rand.Text(), File: in.FileName, Mode: in.Mode}
	if p.Mode != "add" && p.Mode != "update" {
		return PreviewResult{}, core.Problem{Code: 400, Msg: "Проверьте режим"}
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
	records, err := svc.db().QueryContext(ctx, "SELECT id,version,vals FROM phone_numbers WHERE NOT removed AND (phone=ANY($1) OR icc=ANY($2))", pq.Array(phones), pq.Array(iccs))
	if err != nil {
		return PreviewResult{}, core.ToProblem(err)
	}
	defer records.Close()
	for records.Next() {
		var c cards.Card
		var a []string
		if err := records.Scan(&c.ID, &c.Version, pq.Array(&a)); err != nil {
			return PreviewResult{}, core.ToProblem(err)
		}
		c.V = cards.Row(a)
		existing[a[1]] = c
		if a[2] != "" {
			occupied[a[2]] = c.ID
		}
	}
	if err := records.Err(); err != nil {
		return PreviewResult{}, core.ToProblem(err)
	}
	if err := records.Close(); err != nil {
		return PreviewResult{}, core.ToProblem(err)
	}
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
			a[11] = actor.Dept
		}
		a[3] = cards.ImportIPv4(a[3])
		msg := cards.Clean(&a)
		why := []string{}
		if ok && (p.Mode == "add" || actor.Dept != "" && c.V[11] != actor.Dept) {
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
			typ, err := f.GetCellType(sh, cell)
			if err != nil {
				return PreviewResult{}, core.ToProblem(err)
			}
			if typ != excelize.CellTypeSharedString && typ != excelize.CellTypeInlineString {
				msg = "ICC должен быть текстом"
			}
		}
		if msg == "" && !cards.Allowed(actor, a, old) {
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
	payload, err := json.Marshal(p)
	if err != nil {
		return PreviewResult{}, core.ToProblem(err)
	}
	if err := core.InTx(ctx, svc.db(), actor, func(tx *core.TxSession) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM previews WHERE created<now()-interval '30 min' OR owner_hash=$1", token); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO previews(id,owner_hash,payload) VALUES($1,$2,$3)", p.ID, token, string(payload)); err != nil {
			return err
		}
		return tx.Audit(ctx, "Проверка импорта", p.File)
	}); err != nil {
		return PreviewResult{}, err
	}
	return PreviewResult{
		ID:         p.ID,
		Added:      p.Added,
		Changed:    p.Changed,
		Same:       p.Same,
		Fixed:      p.Fixed,
		Errors:     len(p.Errors),
		Duplicates: len(p.Duplicates),
		Issues:     p.Errors[:min(maxPreviewIssues, len(p.Errors))],
		Sample:     p.Changes[:min(maxPreviewSample, len(p.Changes))],
	}, nil
}

// loadPlan загружает неистёкший (30 минут) предпросмотр по id и owner_hash
// (хешу токена сеанса). Требует право "import" (403); при отсутствии,
// истечении срока или принадлежности другому сеансу возвращает 400
// «Проверьте файл заново. Предпросмотр устарел».
func (svc Service) loadPlan(ctx context.Context, actor core.Actor, token, id string) (Plan, error) {
	if err := RequireImportRight(actor); err != nil {
		return Plan{}, err
	}
	var raw []byte
	var p Plan
	if err := svc.db().QueryRowContext(ctx, "SELECT payload FROM previews WHERE id=$1 AND owner_hash=$2 AND created>now()-interval '30 min'", id, token).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Plan{}, core.Problem{Code: 400, Msg: "Проверьте файл заново. Предпросмотр устарел"}
		}
		return Plan{}, core.ToProblem(err)
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return Plan{}, core.ToProblem(err)
	}
	return p, nil
}

// Report формирует данные XLSX-отчёта для запроса GET /api/report: загружает
// предпросмотр сеанса (право "import", TTL 30 минут), выбирает дубликаты или
// ошибки по in.Type, записывает аудит «Отчёт Excel» с detail
// "Duplicates <файл>" или "Errors <файл>" и возвращает имя и проблемные строки.
func (s Service) Report(ctx context.Context, actor core.Actor, token string, in ReportInput) (ReportResult, error) {
	p, err := s.loadPlan(ctx, actor, token, in.ID)
	if err != nil {
		return ReportResult{}, err
	}
	issues := p.Duplicates
	name := "Duplicates"
	if in.Type == "errors" {
		issues = p.Errors
		name = "Errors"
	}
	if err := core.WriteAudit(ctx, s.db(), actor, "Отчёт Excel", name+" "+p.File); err != nil {
		return ReportResult{}, core.ToProblem(err)
	}
	if issues == nil {
		issues = []cards.Issue{}
	}
	return ReportResult{Name: name, Issues: issues}, nil
}

// Apply подтверждает загрузку POST /api/apply: загружает предпросмотр сеанса
// (право "import"), требует хотя бы одного изменения (400 «Нет изменений»),
// при PRE_IMPORT_BACKUP=1 (по умолчанию) создаёт резервную копию через
// backups.CreateBackupWithDB с возвратом ошибки, а затем в одной транзакции core.InTx
// вставляет import_sessions, записывает изменения карточек через cards.Write
// с действием «Импорт» и batch = ID предпросмотра и удаляет предпросмотр.
// Если предпросмотр не удалён, транзакция откатывается с ошибкой 400
// «Проверьте файл заново. Предпросмотр устарел».
func (s Service) Apply(ctx context.Context, actor core.Actor, token string, in ApplyInput) error {
	p, err := s.loadPlan(ctx, actor, token, in.ID)
	if err != nil {
		return err
	}
	if len(p.Changes) == 0 {
		return core.Problem{Code: 400, Msg: "Нет изменений"}
	}
	if config.Env("PRE_IMPORT_BACKUP", "1") == "1" {
		if _, err := backups.CreateBackupWithDB(ctx, s.db(), actor.Login, actor.IP); err != nil {
			return err
		}
	}
	return core.InTx(ctx, s.db(), actor, func(tx *core.TxSession) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO import_sessions(id,actor,dept,filename,mode,added,changed,skipped,fixed) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)", p.ID, actor.Login, actor.Dept, p.File, p.Mode, p.Added, p.Changed, p.Same+len(p.Errors)+len(p.Duplicates), p.Fixed); err != nil {
			return err
		}
		if err := cards.Write(ctx, tx, p.Changes, "Импорт", p.ID); err != nil {
			return err
		}
		r, err := tx.ExecContext(ctx, "DELETE FROM previews WHERE id=$1 AND owner_hash=$2", in.ID, token)
		if err != nil {
			return err
		}
		n, err := r.RowsAffected()
		if err != nil {
			return core.ToProblem(err)
		}
		if n != 1 {
			return core.Problem{Code: 400, Msg: "Проверьте файл заново. Предпросмотр устарел"}
		}
		return nil
	})
}

// Batches возвращает до 200 записей истории импорта из import_sessions в
// области подразделения актора (сортировка created DESC). Требует право
// "import" (403). Пустой результат возвращается не-nil срезом.
func (svc Service) Batches(ctx context.Context, actor core.Actor) ([]Batch, error) {
	if err := RequireImportRight(actor); err != nil {
		return nil, err
	}
	rows, err := svc.db().QueryContext(ctx, "SELECT id,actor,dept,created,filename,mode,added,changed,skipped,fixed,undone FROM import_sessions WHERE ($1='' OR dept=$1) ORDER BY created DESC LIMIT 200", actor.Dept)
	if err != nil {
		return nil, core.ToProblem(err)
	}
	defer rows.Close()
	list := []Batch{}
	for rows.Next() {
		var b Batch
		if err := rows.Scan(&b.ID, &b.Actor, &b.Dept, &b.Created, &b.Filename, &b.Mode, &b.Added, &b.Changed, &b.Skipped, &b.Fixed, &b.Undone); err != nil {
			return nil, core.ToProblem(err)
		}
		list = append(list, b)
	}
	if err := rows.Err(); err != nil {
		return nil, core.ToProblem(err)
	}
	return list, nil
}

// Undo откатывает загрузку POST /api/undo. Требует глобальные права "backup",
// "import", "edit", "archive", "icc" (403). В одной транзакции core.InTx
// отмечает загрузку отменённой, читает audit_log по batch, выполняет
// cards.Action, мягко удаляет добавленные записи с проверкой версий (400
// «После импорта записи менялись. Откат отменён полностью» при расхождении),
// откатывает изменённые записи через cards.Write и пишет аудит «Отмена
// загрузки». Возвращает 400 «Загрузка не найдена или уже отменена» и
// «Не найдена история импорта» при отсутствии загрузки или истории.
func (svc Service) Undo(ctx context.Context, actor core.Actor, in UndoInput) error {
	if err := RequireUndoRights(actor); err != nil {
		return err
	}
	return core.InTx(ctx, svc.db(), actor, func(tx *core.TxSession) error {
		r, err := tx.ExecContext(ctx, "UPDATE import_sessions SET undone=now() WHERE id=$1 AND undone IS NULL", in.ID)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n != 1 {
			return core.Problem{Code: 400, Msg: "Загрузка не найдена или уже отменена"}
		}
		rows, err := tx.QueryContext(ctx, "SELECT number_id,version,previous FROM audit_log WHERE batch=$1 ORDER BY number_id", in.ID)
		if err != nil {
			return err
		}
		var changes []cards.Card
		var ids, versions []int64
		for rows.Next() {
			var c cards.Card
			var prev []string
			if err := rows.Scan(&c.ID, &c.Version, pq.Array(&prev)); err != nil {
				rows.Close()
				return err
			}
			if prev == nil {
				ids = append(ids, c.ID)
				versions = append(versions, c.Version)
			} else {
				c.V = cards.Row(prev)
				changes = append(changes, c)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if len(ids)+len(changes) == 0 {
			return core.Problem{Code: 400, Msg: "Не найдена история импорта"}
		}
		if err := cards.Action(ctx, tx, "Откат импорта", ""); err != nil {
			return err
		}
		r, err = tx.ExecContext(ctx, "UPDATE phone_numbers n SET removed=true,version=n.version+1 FROM unnest($1::bigint[],$2::bigint[]) AS a(id,v) WHERE n.id=a.id AND n.version=a.v AND NOT removed", pq.Array(ids), pq.Array(versions))
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); int(n) != len(ids) {
			return core.Problem{Code: 400, Msg: "После импорта записи менялись. Откат отменён полностью"}
		}
		if len(changes) > 0 {
			if err := cards.Write(ctx, tx, changes, "Откат импорта", ""); err != nil {
				return err
			}
		}
		return tx.Audit(ctx, "Отмена загрузки", in.ID)
	})
}

// FromV2 переносит данные из схемы v2 (CLI "from-v2"): требует пустые таблицы
// staff и phone_numbers, затем в одной транзакции core.InTx создаёт роль
// «Редактор 2.0», импортирует sim_users и sim_audit и вставляет sim_cards через
// cards.Write с действием «Перенос 2.0». При ошибке или панике транзакция
// откатывается, а паника пробрасывается в main.
func FromV2() {
	ctx := context.Background()
	var empty bool
	core.Check(core.DB.QueryRowContext(ctx, "SELECT NOT EXISTS(SELECT FROM staff) AND NOT EXISTS(SELECT FROM phone_numbers)").Scan(&empty))
	if !empty {
		core.Fail("Нужна новая схема 3.0 без пользователей и номеров")
	}
	actor := core.Actor{Login: "migration", IP: "local"}
	core.Check(core.InTx(ctx, core.DB, actor, func(tx *core.TxSession) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO roles VALUES ('Редактор 2.0',ARRAY['create','edit','icc','import'])"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO staff(login,pass,role,enabled) SELECT login,password_hash,CASE role WHEN 'admin' THEN 'Администратор' WHEN 'edit' THEN 'Редактор 2.0' ELSE 'Наблюдатель' END,role<>'off' FROM sim_users`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO audit_log(at,actor,ip,action,detail) SELECT happened::timestamptz,actor,'v2',action,detail FROM sim_audit ORDER BY id`); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT ARRAY[purpose,phone,icc,ip,operator_name,tariff,location,paperwork,note,peu,'Активна','',''] FROM sim_cards ORDER BY id")
		if err != nil {
			return err
		}
		var list []cards.Card
		for rows.Next() {
			var a []string
			if err := rows.Scan(pq.Array(&a)); err != nil {
				rows.Close()
				return err
			}
			list = append(list, cards.Card{V: cards.Row(a)})
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if len(list) > 0 {
			return cards.Write(ctx, tx, list, "Перенос 2.0", "")
		}
		return nil
	}))
}
