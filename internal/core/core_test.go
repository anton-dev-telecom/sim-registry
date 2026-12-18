package core

import (
	"errors"
	"testing"
)

// mustPanic запускает fn, завершает тест при отсутствии паники и возвращает
// восстановленное значение паники.
func mustPanic(t *testing.T, fn func()) any {
	t.Helper()
	var got any
	func() {
		defer func() { got = recover() }()
		fn()
	}()
	if got == nil {
		t.Fatal("expected panic")
	}
	return got
}

// TestFailAndRequire проверяет значения паники хелперов Fail и Require.
func TestFailAndRequire(t *testing.T) {
	p, ok := mustPanic(t, func() { Fail("bad request") }).(Problem)
	if !ok || p.Code != 400 || p.Msg != "bad request" {
		t.Fatalf("Fail panic = %#v", p)
	}
	p, ok = mustPanic(t, func() { Require(false) }).(Problem)
	if !ok || p.Code != 403 {
		t.Fatalf("Require panic = %#v", p)
	}
	Require(true)
}

// TestCheck проверяет, что Check игнорирует nil и пробрасывает ненулевую ошибку.
func TestCheck(t *testing.T) {
	Check(nil)
	err := errors.New("boom")
	if got := mustPanic(t, func() { Check(err) }); got != err {
		t.Fatalf("Check panic = %v, want %v", got, err)
	}
}
