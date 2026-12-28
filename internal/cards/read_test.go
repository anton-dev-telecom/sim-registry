package cards

import (
	"context"
	"database/sql/driver"
	"errors"
	"reflect"
	"testing"

	"github.com/anton-dev-telecom/sim-registry/internal/core"
)

// TestCriteriaOperators проверяет построение WHERE/ORDER BY и аргументов для всех
// операторов фильтров, текстового поиска, области видимости и сортировки.
func TestCriteriaOperators(t *testing.T) {
	filters := []Filter{
		{Col: 8, Op: "empty"},
		{Col: 2, Op: "filled"},
		{Col: 10, Op: "list", Values: []string{"Активна", "Резерв"}},
		{Col: 4, Op: "eq", Value: "МТС"},
		{Col: 5, Op: "neq", Value: "Базовый"},
		{Col: 0, Op: "contains", Value: "100%_\\"},
		{Col: 7, Op: "not", Value: "нет"},
		{Col: 1, Op: "start", Value: "901"},
		{Col: 12, Op: "end", Value: "трекер"},
	}
	s := Search{
		Text:    "  Связь_100%\\  ",
		Filters: filters,
		Sort:    []Order{{Col: 3, Desc: true}, {Col: 4}},
	}
	w, o, args, err := criteria("Запад", s)
	if err != nil {
		t.Fatalf("criteria: %v", err)
	}
	wantWhere := "NOT removed AND dept=$1" +
		" AND sim_search(vals) LIKE lower($2)" +
		" AND note=''" +
		" AND coalesce(icc,'')<>''" +
		" AND status=ANY($3::text[])" +
		" AND lower(carrier)=lower($4)" +
		" AND NOT (lower(tariff)=lower($5))" +
		" AND purpose ILIKE $6" +
		" AND NOT (paperwork ILIKE $7)" +
		" AND phone ILIKE $8" +
		" AND device ILIKE $9"
	if w != wantWhere {
		t.Errorf("where =\n%s\nwant:\n%s", w, wantWhere)
	}
	wantOrder := "nullif(ip,'')::inet DESC NULLS LAST,lower(nullif(carrier,'')) NULLS LAST,id DESC"
	if o != wantOrder {
		t.Errorf("order = %q, want %q", o, wantOrder)
	}
	listValuer, ok := args[2].(driver.Valuer)
	if !ok {
		t.Fatalf("list arg type = %T, want driver.Valuer", args[2])
	}
	listValue, err := listValuer.Value()
	if err != nil {
		t.Fatalf("list arg Value: %v", err)
	}
	wantScalar := []any{
		"Запад",
		"%Связь\\_100\\%\\\\%",
		"МТС",
		"Базовый",
		"%100\\%\\_\\\\%",
		"%нет%",
		"901%",
		"%трекер",
	}
	gotScalar := append(append([]any{}, args[:2]...), args[3:]...)
	if !reflect.DeepEqual(gotScalar, wantScalar) {
		t.Errorf("scalar args = %#v, want %#v", gotScalar, wantScalar)
	}
	if wantList := `{"Активна","Резерв"}`; listValue != wantList {
		t.Errorf("list arg = %v, want %s", listValue, wantList)
	}
}

// TestCriteriaAllColumns проверяет, что все 13 столбцов доступны для фильтрации
// и сортировки, а пустой поиск не добавляет лишних условий и аргументов.
func TestCriteriaAllColumns(t *testing.T) {
	w, o, args, err := criteria("", Search{})
	if err != nil || w != "NOT removed" || o != "id DESC" || len(args) != 0 {
		t.Fatalf("empty criteria: w=%q o=%q args=%v err=%v", w, o, args, err)
	}
	var filters []Filter
	var sorts []Order
	for col := range cols {
		filters = append(filters, Filter{Col: col, Op: "contains", Value: "x"})
		sorts = append(sorts, Order{Col: col})
	}
	w, o, args, err = criteria("", Search{Filters: filters, Sort: sorts})
	if err != nil {
		t.Fatalf("all columns: %v", err)
	}
	if len(args) != 13 {
		t.Fatalf("args count = %d, want 13", len(args))
	}
	for col, name := range cols {
		want := "lower(nullif(" + name + ",'')) NULLS LAST"
		if col == 3 {
			want = "nullif(ip,'')::inet NULLS LAST"
		}
		if col == 0 {
			if len(o) < len(want) || o[:len(want)] != want {
				t.Errorf("sort col 0 prefix = %q, want %q", o, want)
			}
		}
	}
	if w == "" || o == "" {
		t.Fatal("expected non-empty where and order")
	}
}

// TestCriteriaErrors проверяет коды и тексты ошибок при неизвестных столбцах,
// неизвестных операторах и превышении лимитов условий, а также их приоритет.
func TestCriteriaErrors(t *testing.T) {
	tooManyFilters := make([]Filter, 26)
	tooManySorts := make([]Order, 14)
	cases := []struct {
		name string
		s    Search
		want string
	}{
		{name: "too many filters", s: Search{Filters: tooManyFilters}, want: "Слишком много условий"},
		{name: "too many sorts", s: Search{Sort: tooManySorts}, want: "Слишком много условий"},
		{name: "limit checked before columns", s: Search{Filters: append([]Filter{{Col: -1}}, tooManyFilters...)}, want: "Слишком много условий"},
		{name: "filter col negative", s: Search{Filters: []Filter{{Col: -1, Op: "eq"}}}, want: "Неизвестный столбец"},
		{name: "filter col 13", s: Search{Filters: []Filter{{Col: 13, Op: "eq"}}}, want: "Неизвестный столбец"},
		{name: "sort col negative", s: Search{Sort: []Order{{Col: -1}}}, want: "Неизвестный столбец"},
		{name: "sort col 13", s: Search{Sort: []Order{{Col: 13}}}, want: "Неизвестный столбец"},
		{name: "filter checked before sort", s: Search{Filters: []Filter{{Col: 0, Op: "bad"}}, Sort: []Order{{Col: -1}}}, want: "Неизвестный фильтр"},
		{name: "unknown op", s: Search{Filters: []Filter{{Col: 1, Op: "regex"}}}, want: "Неизвестный фильтр"},
		{name: "empty op", s: Search{Filters: []Filter{{Col: 1}}}, want: "Неизвестный фильтр"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, _, err := criteria("", tc.s)
			assertProblem(t, err, 400, tc.want)
		})
	}
}

// TestNormalizeSearch проверяет нормализацию пагинации: size 1..200 (иначе 50)
// и page 0..200000 (иначе 0).
func TestNormalizeSearch(t *testing.T) {
	cases := []struct {
		name     string
		page     int
		size     int
		wantPage int
		wantSize int
	}{
		{name: "zero defaults", page: 0, size: 0, wantPage: 0, wantSize: 50},
		{name: "negative", page: -5, size: -1, wantPage: 0, wantSize: 50},
		{name: "too large", page: 200001, size: 201, wantPage: 0, wantSize: 50},
		{name: "min bounds", page: 0, size: 1, wantPage: 0, wantSize: 1},
		{name: "max bounds", page: 200000, size: 200, wantPage: 200000, wantSize: 200},
		{name: "custom", page: 3, size: 25, wantPage: 3, wantSize: 25},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizeSearch(Search{Page: tc.page, Size: tc.size, Text: "abc"})
			if got.Page != tc.wantPage || got.Size != tc.wantSize || got.Text != "abc" {
				t.Fatalf("normalizeSearch(%d, %d) = (%d, %d), want (%d, %d)", tc.page, tc.size, got.Page, got.Size, tc.wantPage, tc.wantSize)
			}
		})
	}
}

// TestReadServiceGuards проверяет проверки прав и индексов столбцов в методах
// Service до обращения к БД.
func TestReadServiceGuards(t *testing.T) {
	ctx := context.Background()
	svc := Service{}

	for _, col := range []int{-1, 13, 100} {
		_, err := svc.Values(ctx, core.Actor{}, col, "")
		assertProblem(t, err, 400, "Неизвестный столбец")
	}

	for _, actor := range []core.Actor{
		{Login: "viewer"},
		{Login: "engineer", Dept: "Отдел", Rights: []string{"create", "edit"}},
	} {
		_, err := svc.Export(ctx, actor, Search{})
		assertProblem(t, err, 403, "Нет доступа к этой операции")

		_, err = svc.Audit(ctx, actor, 0, "")
		assertProblem(t, err, 403, "Нет доступа к этой операции")
	}
}

// TestCan проверяет проверку конкретного права и шаблона "*".
func TestCan(t *testing.T) {
	if Can(core.Actor{}, "audit") {
		t.Fatal("empty actor must not have audit right")
	}
	if !Can(core.Actor{Rights: []string{"audit"}}, "audit") || Can(core.Actor{Rights: []string{"audit"}}, "export") {
		t.Fatal("specific right check failed")
	}
	if !Can(core.Actor{Rights: []string{"*"}}, "export") {
		t.Fatal("wildcard right must grant export")
	}
}

// assertProblem проверяет, что err является core.Problem с ожидаемым статусом и сообщением.
func assertProblem(t *testing.T, err error, wantCode int, wantMsg string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error %d %q, got nil", wantCode, wantMsg)
	}
	var p core.Problem
	if !errors.As(err, &p) {
		t.Fatalf("error type = %T (%v), want core.Problem", err, err)
	}
	if p.Code != wantCode || p.Msg != wantMsg {
		t.Fatalf("problem = {%d %q}, want {%d %q}", p.Code, p.Msg, wantCode, wantMsg)
	}
}

// TestListFilterArrayArgument проверяет, что аргумент оператора list кодируется
// как PostgreSQL-массив text[].
func TestListFilterArrayArgument(t *testing.T) {
	_, _, args, err := criteria("", Search{Filters: []Filter{{Col: 4, Op: "list", Values: []string{"a", "b"}}}})
	if err != nil {
		t.Fatalf("criteria: %v", err)
	}
	if len(args) != 1 {
		t.Fatalf("args = %v", args)
	}
	if _, ok := args[0].(driver.Valuer); !ok {
		t.Fatalf("arg type = %T, want driver.Valuer", args[0])
	}
}
