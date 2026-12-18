package imports

import (
	"net/http/httptest"
	"strings"
	"testing"

	"registry3/internal/core"
)

// mustProblem runs fn, fails the test unless it panics with a non-zero
// core.Problem, and returns that Problem.
func mustProblem(t *testing.T, fn func()) core.Problem {
	t.Helper()
	var p core.Problem
	func() {
		defer func() { p, _ = recover().(core.Problem) }()
		fn()
	}()
	if p.Code == 0 {
		t.Fatal("expected core.Problem panic")
	}
	return p
}

// TestImportRequiresRights verifies 403 responses for import endpoints when
// the actor lacks the "import" right.
func TestImportRequiresRights(t *testing.T) {
	q := &core.Req{R: httptest.NewRequest("POST", "/api/preview", nil), W: httptest.NewRecorder()}
	if p := mustProblem(t, func() { Preview(q) }); p.Code != 403 {
		t.Fatalf("Preview without rights = %#v", p)
	}
	if p := mustProblem(t, func() { plan(q, "id") }); p.Code != 403 {
		t.Fatalf("plan without rights = %#v", p)
	}
	if p := mustProblem(t, func() { Report(q) }); p.Code != 403 {
		t.Fatalf("Report without rights = %#v", p)
	}
	if p := mustProblem(t, func() { Batches(q) }); p.Code != 403 {
		t.Fatalf("Batches without rights = %#v", p)
	}
	q.R = httptest.NewRequest("POST", "/api/apply", strings.NewReader(`{"ID":"id"}`))
	if p := mustProblem(t, func() { Apply(q) }); p.Code != 403 {
		t.Fatalf("Apply without rights = %#v", p)
	}
}

// TestUndoRequiresRights verifies that Undo requires global access (403 for
// department-scoped actors even with wildcard rights).
func TestUndoRequiresRights(t *testing.T) {
	q := &core.Req{R: httptest.NewRequest("POST", "/api/undo", nil), W: httptest.NewRecorder()}
	if p := mustProblem(t, func() { Undo(q) }); p.Code != 403 {
		t.Fatalf("Undo without rights = %#v", p)
	}
	q.Rights = []string{"*"}
	q.Dept = "Отдел"
	if p := mustProblem(t, func() { Undo(q) }); p.Code != 403 {
		t.Fatalf("Undo with dept scope = %#v", p)
	}
}
