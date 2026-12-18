package core

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// mustPanic runs fn, fails the test if it does not panic, and returns the
// recovered panic value.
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

// TestFailAndRequire checks the panic payloads of Fail and Require.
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

// TestCheck verifies that Check ignores nil and re-panics non-nil errors.
func TestCheck(t *testing.T) {
	Check(nil)
	err := errors.New("boom")
	if got := mustPanic(t, func() { Check(err) }); got != err {
		t.Fatalf("Check panic = %v, want %v", got, err)
	}
}

// TestJSONStr verifies compact JSON marshaling.
func TestJSONStr(t *testing.T) {
	if got := JSONStr(M{"a": 1}); got != `{"a":1}` {
		t.Fatalf("JSONStr = %q", got)
	}
}

// TestCanAndGlobal covers specific and wildcard rights and department scoping
// in Global.
func TestCanAndGlobal(t *testing.T) {
	q := &Req{Actor: Actor{Rights: []string{"edit"}}}
	if !q.Can("edit") || q.Can("archive") {
		t.Fatal("unexpected Can results")
	}
	q.Rights = append(q.Rights, "*")
	if !q.Can("anything") {
		t.Fatal("wildcard right must allow everything")
	}
	q.Global("edit")
	q.Dept = "Отдел"
	p := mustPanic(t, func() { q.Global("edit") }).(Problem)
	if p.Code != 403 {
		t.Fatalf("scoped user global access = %d", p.Code)
	}
}

// TestToken verifies empty and SHA-256 hashed sim3 cookie handling.
func TestToken(t *testing.T) {
	q := &Req{R: httptest.NewRequest("GET", "/", nil)}
	if got := q.Token(); got != "" {
		t.Fatalf("missing cookie token = %q", got)
	}
	q.R.AddCookie(&http.Cookie{Name: "sim3", Value: "secret"})
	want := fmt.Sprintf("%x", sha256.Sum256([]byte("secret")))
	if got := q.Token(); got != want {
		t.Fatalf("token = %q, want %q", got, want)
	}
}

// TestBodyAndSend covers JSON request decoding, JSON response headers and body,
// and the 400 Problem raised for malformed JSON.
func TestBodyAndSend(t *testing.T) {
	q := &Req{R: httptest.NewRequest("POST", "/", strings.NewReader(`{"x":1}`)), W: httptest.NewRecorder()}
	var in struct{ X int }
	q.Body(&in)
	if in.X != 1 {
		t.Fatalf("decoded X = %d", in.X)
	}
	q.W = httptest.NewRecorder()
	q.Send(M{"ok": true})
	rec := q.W.(*httptest.ResponseRecorder)
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("body = %q", rec.Body.String())
	}

	bad := &Req{R: httptest.NewRequest("POST", "/", strings.NewReader(`{`)), W: httptest.NewRecorder()}
	p := mustPanic(t, func() { bad.Body(&in) }).(Problem)
	if p.Code != 400 {
		t.Fatalf("body error = %#v", p)
	}
}
