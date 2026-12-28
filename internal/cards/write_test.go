package cards

import (
	"context"
	"strings"
	"testing"

	"github.com/anton-dev-telecom/sim-registry/internal/core"
)

// validTestRow возвращает корректную строку карточки для тестов прав и очистки.
func validTestRow() Row {
	return Row{
		"Связь", "9011111111", "89000000000000111111", "10.0.0.1",
		"МТС", "Модем", "Офис", "", "Примечание", "", "Активна", "Запад", "Трекер",
	}
}

// TestClean проверяет очистку и валидацию строки карточки: trim полей кроме
// телефона и IP, статус по умолчанию, ограничения длины, статуса, ICC и IPv4.
func TestClean(t *testing.T) {
	row := Row{
		"  Связь  ", "0123456789", "  ICC  ", "10.0.0.1",
		" МТС ", " Модем ", " Офис ", "  ", " Примечание ", " ПЭУ ",
		"", " Запад ", " Трекер ",
	}
	if msg := Clean(&row); msg != "" {
		t.Fatalf("Clean(valid) = %q, want empty", msg)
	}
	want := Row{
		"Связь", "0123456789", "ICC", "10.0.0.1",
		"МТС", "Модем", "Офис", "", "Примечание", "ПЭУ",
		"Активна", "Запад", "Трекер",
	}
	if row != want {
		t.Fatalf("Clean row = %#v, want %#v", row, want)
	}

	cases := []struct {
		name string
		row  Row
		want string
	}{
		{name: "too long field", row: Row{1: "0123456789", 0: strings.Repeat("a", 16001)}, want: "Слишком длинное значение"},
		{name: "bad status", row: Row{1: "0123456789", 10: "Неизвестно"}, want: "Проверьте статус"},
		{name: "long icc", row: Row{1: "0123456789", 2: strings.Repeat("1", 201)}, want: "Слишком длинный ICC"},
		{name: "bad phone", row: Row{1: "123"}, want: "Телефон должен содержать ровно 10 цифр без кода страны, пробелов и знаков"},
		{name: "bad ip", row: Row{1: "0123456789", 3: "10.0.0.256"}, want: "Укажите IPv4 из четырёх чисел от 0 до 255 без ведущих нулей, например 10.0.0.1, или оставьте IP пустым"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Clean(&tc.row); got != tc.want {
				t.Fatalf("Clean = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestAllowed проверяет построчные права: область подразделения, create/archive
// при создании, edit/icc/archive при изменении.
func TestAllowed(t *testing.T) {
	create := core.Actor{Login: "creator", Rights: []string{"create"}}
	createArchive := core.Actor{Login: "creator", Rights: []string{"create", "archive"}}
	editor := core.Actor{Login: "editor", Rights: []string{"edit"}}
	editorICC := core.Actor{Login: "editor", Dept: "", Rights: []string{"edit", "icc"}}
	editorArchive := core.Actor{Login: "editor", Rights: []string{"edit", "archive"}}
	scoped := core.Actor{Login: "scoped", Dept: "Восток", Rights: []string{"create", "edit", "*"}}

	row := validTestRow()
	if !Allowed(create, row, nil) {
		t.Fatal("create with create right must be allowed")
	}
	archived := row
	archived[10] = "Архив"
	if Allowed(create, archived, nil) {
		t.Fatal("create archived without archive right must be denied")
	}
	if !Allowed(createArchive, archived, nil) {
		t.Fatal("create archived with archive right must be allowed")
	}
	if Allowed(scoped, row, nil) {
		t.Fatal("scoped actor must not create card of another department")
	}
	scopedRow := row
	scopedRow[11] = "Восток"
	if !Allowed(scoped, scopedRow, nil) {
		t.Fatal("scoped actor must create card of own department")
	}
	if Allowed(core.Actor{Login: "viewer"}, row, &row) {
		t.Fatal("edit without edit right must be denied")
	}
	if !Allowed(editor, row, &row) {
		t.Fatal("edit with edit right and unchanged icc/archive must be allowed")
	}
	changedICC := row
	changedICC[2] = "89000000000000222222"
	if Allowed(editor, changedICC, &row) {
		t.Fatal("changing icc without icc right must be denied")
	}
	if !Allowed(editorICC, changedICC, &row) {
		t.Fatal("changing icc with icc right must be allowed")
	}
	toArchive := row
	toArchive[10] = "Архив"
	if Allowed(editor, toArchive, &row) {
		t.Fatal("archiving without archive right must be denied")
	}
	if !Allowed(editorArchive, toArchive, &row) {
		t.Fatal("archiving with archive right must be allowed")
	}
	fromArchive := row
	fromArchive[10] = "Архив"
	active := row
	if Allowed(editor, active, &fromArchive) {
		t.Fatal("moving from archive without archive right must be denied")
	}
	blocked := row
	blocked[10] = "Блокировка"
	if !Allowed(editor, blocked, &row) {
		t.Fatal("changing active to blocked must not require archive right")
	}
}

// TestWriteServiceGuards проверяет проверки прав и входных данных методов
// Service.Save, Service.Bulk и Service.CatalogMutate до обращения к БД.
func TestWriteServiceGuards(t *testing.T) {
	ctx := context.Background()
	svc := Service{}
	creator := core.Actor{Login: "creator", Rights: []string{"create"}}
	editor := core.Actor{Login: "editor", Rights: []string{"edit"}}
	globalCatalog := core.Actor{Login: "admin", Rights: []string{"catalog"}}

	t.Run("save create guards", func(t *testing.T) {
		err := svc.Save(ctx, creator, Card{ID: 1, V: validTestRow()}, false)
		assertProblem(t, err, 403, "Нет доступа к этой операции")

		badPhone := validTestRow()
		badPhone[1] = "123"
		err = svc.Save(ctx, creator, Card{V: badPhone}, false)
		assertProblem(t, err, 400, "Телефон должен содержать ровно 10 цифр без кода страны, пробелов и знаков")

		err = svc.Save(ctx, core.Actor{Login: "viewer"}, Card{V: validTestRow()}, false)
		assertProblem(t, err, 403, "Нет доступа к этой операции")

		archived := validTestRow()
		archived[10] = "Архив"
		err = svc.Save(ctx, creator, Card{V: archived}, false)
		assertProblem(t, err, 403, "Нет доступа к этой операции")
	})

	t.Run("bulk guards", func(t *testing.T) {
		err := svc.Bulk(ctx, core.Actor{Login: "viewer"}, BulkInput{Field: -1})
		assertProblem(t, err, 403, "Нет доступа к этой операции")

		badInputs := []BulkInput{
			{Cards: []Card{{V: validTestRow()}}, Field: -1},
			{Cards: []Card{{V: validTestRow()}}, Field: 13},
			{Cards: []Card{{V: validTestRow()}}, Field: 1},
			{Cards: []Card{{V: validTestRow()}}, Field: 2},
			{Cards: nil, Field: 0},
			{Cards: make([]Card, 501), Field: 0},
		}
		for _, in := range badInputs {
			err := svc.Bulk(ctx, editor, in)
			assertProblem(t, err, 400, "Выберите от 1 до 500 строк и допустимое поле")
		}
	})

	t.Run("catalog guards", func(t *testing.T) {
		err := svc.CatalogMutate(ctx, core.Actor{Login: "viewer"}, "POST", CatalogInput{Col: 4, Name: "МТС"})
		assertProblem(t, err, 403, "Нет доступа к этой операции")

		scoped := core.Actor{Login: "operator", Dept: "Запад", Rights: []string{"catalog"}}
		err = svc.CatalogMutate(ctx, scoped, "POST", CatalogInput{Col: 4, Name: "МТС"})
		assertProblem(t, err, 403, "Нет доступа к этой операции")

		for _, col := range []int{-1, 0, 1, 2, 3, 7, 13, 100} {
			err := svc.CatalogMutate(ctx, globalCatalog, "POST", CatalogInput{Col: col, Name: "МТС"})
			assertProblem(t, err, 400, "Проверьте название")
		}
		for _, name := range []string{"", "   ", "\t\n"} {
			err := svc.CatalogMutate(ctx, globalCatalog, "DELETE", CatalogInput{Col: 4, Name: name})
			assertProblem(t, err, 400, "Проверьте название")
		}
	})
}
