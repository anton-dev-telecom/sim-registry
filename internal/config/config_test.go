package config

import (
	"os"
	"path/filepath"
	"testing"
)

func unsetEnv(t *testing.T, key string) {
	t.Helper()
	old, ok := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if ok {
			_ = os.Setenv(key, old)
		} else {
			_ = os.Unsetenv(key)
		}
	})
}

func TestEnv(t *testing.T) {
	t.Setenv("SIM_TEST_ENV", "")
	if got := Env("SIM_TEST_ENV", "default"); got != "default" {
		t.Fatalf("empty env: got %q, want default", got)
	}
	t.Setenv("SIM_TEST_ENV", "value")
	if got := Env("SIM_TEST_ENV", "default"); got != "value" {
		t.Fatalf("set env: got %q, want value", got)
	}
}

func TestNum(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want int
	}{
		{"", 20},
		{"abc", 20},
		{"0", 20},
		{"-5", 20},
		{"7", 7},
	} {
		t.Setenv("SIM_TEST_NUM", tc.raw)
		if got := Num("SIM_TEST_NUM", 20); got != tc.want {
			t.Errorf("Num(%q)=%d, want %d", tc.raw, got, tc.want)
		}
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sim.conf")
	if err := os.WriteFile(path, []byte("\ufeff# comment\n\nSIM_TEST_A=one\nSIM_TEST_B=two=three\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SIM_CONFIG", path)
	unsetEnv(t, "SIM_TEST_A")
	t.Setenv("SIM_TEST_B", "existing")
	if err := Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := os.Getenv("SIM_TEST_A"); got != "one" {
		t.Errorf("SIM_TEST_A=%q, want one", got)
	}
	if got := os.Getenv("SIM_TEST_B"); got != "existing" {
		t.Errorf("SIM_TEST_B=%q, want existing (env must win)", got)
	}
}

func TestLoadMissingFile(t *testing.T) {
	t.Setenv("SIM_CONFIG", filepath.Join(t.TempDir(), "missing.conf"))
	if err := Load(); err != nil {
		t.Fatalf("missing config must be ignored: %v", err)
	}
}

func TestLoadInvalidLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sim.conf")
	if err := os.WriteFile(path, []byte("NO_EQUALS\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SIM_CONFIG", path)
	if err := Load(); err == nil {
		t.Fatal("expected error for line without '='")
	}
}
