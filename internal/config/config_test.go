package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// unsetEnv removes key from the environment and registers a cleanup that
// restores its previous value (or absence).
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

// TestEnv checks Env fallback and non-empty environment lookup.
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

// TestNum checks positive integer parsing and fallback for invalid values.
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

// TestLoad verifies BOM and comment handling, values containing '=', and that
// existing environment variables take precedence over the config file.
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

// TestLoadMissingFile verifies that a non-existent config file is not an error.
func TestLoadMissingFile(t *testing.T) {
	t.Setenv("SIM_CONFIG", filepath.Join(t.TempDir(), "missing.conf"))
	if err := Load(); err != nil {
		t.Fatalf("missing config must be ignored: %v", err)
	}
}

// TestLoadInvalidLine verifies that a line without '=' returns an error.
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

// writeConf writes a config file, creating parent directories.
func writeConf(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

// stubLoadPaths replaces executablePath and systemConfigPath for one test and
// restores them on cleanup. Tests using it must not run in parallel.
func stubLoadPaths(t *testing.T, exePath string, exeErr error, systemPath string) {
	t.Helper()
	oldExe := executablePath
	oldSys := systemConfigPath
	executablePath = func() (string, error) { return exePath, exeErr }
	systemConfigPath = systemPath
	t.Cleanup(func() {
		executablePath = oldExe
		systemConfigPath = oldSys
	})
}

// TestLoadOrder verifies Load() file selection across SIM_CONFIG, local
// sim.conf next to the executable, and the system sim.conf, using injected
// paths inside t.TempDir().
func TestLoadOrder(t *testing.T) {
	keys := []string{"SIM_TEST_SEL", "SIM_TEST_LOCAL", "SIM_TEST_SYS", "SIM_TEST_OVER"}

	for _, tc := range []struct {
		name       string
		simConfig  string // "explicit", "missing", or "" (leave SIM_CONFIG unset)
		local      string // empty means no local file
		localDir   bool   // create a directory named sim.conf instead of a file
		system     string // empty means no system file
		wantErr    bool
		wantValues map[string]string
	}{
		{
			name:      "explicit SIM_CONFIG only",
			simConfig: "explicit",
			local:     "SIM_TEST_SEL=local\nSIM_TEST_LOCAL=yes\n",
			system:    "SIM_TEST_SEL=system\nSIM_TEST_SYS=yes\n",
			wantValues: map[string]string{
				"SIM_TEST_SEL": "explicit",
			},
		},
		{
			name:   "local sim.conf next to executable",
			local:  "SIM_TEST_SEL=local\nSIM_TEST_LOCAL=yes\nSIM_TEST_OVER=local\n",
			system: "SIM_TEST_SEL=system\nSIM_TEST_SYS=yes\n",
			wantValues: map[string]string{
				"SIM_TEST_SEL":   "local",
				"SIM_TEST_LOCAL": "yes",
			},
		},
		{
			name:   "system sim.conf when local missing",
			system: "SIM_TEST_SEL=system\nSIM_TEST_SYS=yes\n",
			wantValues: map[string]string{
				"SIM_TEST_SEL": "system",
				"SIM_TEST_SYS": "yes",
			},
		},
		{
			name:       "neither file exists",
			wantValues: map[string]string{},
		},
		{
			name:       "invalid line in local sim.conf does not fall back",
			local:      "NO_EQUALS\nSIM_TEST_LOCAL=yes\n",
			system:     "SIM_TEST_SEL=system\nSIM_TEST_SYS=yes\n",
			wantErr:    true,
			wantValues: map[string]string{},
		},
		{
			name:       "unreadable local sim.conf does not fall back",
			localDir:   true,
			system:     "SIM_TEST_SEL=system\nSIM_TEST_SYS=yes\n",
			wantErr:    true,
			wantValues: map[string]string{},
		},
		{
			name:       "error in system file is returned",
			system:     "NO_EQUALS\n",
			wantErr:    true,
			wantValues: map[string]string{},
		},
		{
			name:       "explicit missing SIM_CONFIG does not fall back",
			simConfig:  "missing",
			local:      "SIM_TEST_SEL=local\nSIM_TEST_LOCAL=yes\n",
			system:     "SIM_TEST_SEL=system\nSIM_TEST_SYS=yes\n",
			wantValues: map[string]string{},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, k := range keys {
				unsetEnv(t, k)
			}
			unsetEnv(t, "SIM_CONFIG")

			root := t.TempDir()
			exeDir := filepath.Join(root, "bin")
			if err := os.MkdirAll(exeDir, 0700); err != nil {
				t.Fatal(err)
			}
			localPath := filepath.Join(exeDir, "sim.conf")
			systemPath := filepath.Join(root, "etc", "sim-register", "sim.conf")

			if tc.localDir {
				if err := os.MkdirAll(localPath, 0700); err != nil {
					t.Fatal(err)
				}
			} else if tc.local != "" {
				writeConf(t, localPath, tc.local)
			}
			if tc.system != "" {
				writeConf(t, systemPath, tc.system)
			}

			exePath := filepath.Join(exeDir, "sim-register")
			var exeErr error
			switch tc.simConfig {
			case "explicit":
				p := filepath.Join(root, "custom", "custom.conf")
				writeConf(t, p, "SIM_TEST_SEL=explicit\nSIM_TEST_OVER=file\n")
				t.Setenv("SIM_CONFIG", p)
			case "missing":
				t.Setenv("SIM_CONFIG", filepath.Join(root, "absent", "sim.conf"))
			}
			if tc.simConfig != "" {
				// SIM_CONFIG must short-circuit before executable lookup.
				exeErr = errors.New("unexpected executable lookup")
			}
			stubLoadPaths(t, exePath, exeErr, systemPath)
			t.Setenv("SIM_TEST_OVER", "env")

			err := Load()
			if tc.wantErr && err == nil {
				t.Fatal("expected error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if got := os.Getenv("SIM_TEST_OVER"); got != "env" {
				t.Errorf("SIM_TEST_OVER = %q, want env (env must override file)", got)
			}
			for _, k := range keys[:3] {
				got, set := os.LookupEnv(k)
				want, wantSet := tc.wantValues[k]
				if set != wantSet || got != want {
					t.Errorf("%s = %q (set=%v), want %q (set=%v)", k, got, set, want, wantSet)
				}
			}
		})
	}
}

// TestLoadLocalViaLoad verifies Load() locates sim.conf next to the injected
// executable path without writing next to the real test binary.
func TestLoadLocalViaLoad(t *testing.T) {
	root := t.TempDir()
	exeDir := filepath.Join(root, "app")
	writeConf(t, filepath.Join(exeDir, "sim.conf"), "SIM_TEST_VIA_LOAD=local_binary\n")
	stubLoadPaths(t, filepath.Join(exeDir, "sim-register"), nil, filepath.Join(root, "system.conf"))

	unsetEnv(t, "SIM_CONFIG")
	unsetEnv(t, "SIM_TEST_VIA_LOAD")
	if err := Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := os.Getenv("SIM_TEST_VIA_LOAD"); got != "local_binary" {
		t.Fatalf("SIM_TEST_VIA_LOAD = %q, want local_binary", got)
	}
}

// TestLoadExecutableError verifies Load() returns an executable lookup error
// instead of falling back to the system config when SIM_CONFIG is unset.
func TestLoadExecutableError(t *testing.T) {
	root := t.TempDir()
	systemPath := filepath.Join(root, "system.conf")
	writeConf(t, systemPath, "SIM_TEST_VIA_LOAD=system\n")
	wantErr := errors.New("executable lookup failed")
	stubLoadPaths(t, "", wantErr, systemPath)

	unsetEnv(t, "SIM_CONFIG")
	unsetEnv(t, "SIM_TEST_VIA_LOAD")
	if err := Load(); !errors.Is(err, wantErr) {
		t.Fatalf("Load error = %v, want %v", err, wantErr)
	}
	if _, set := os.LookupEnv("SIM_TEST_VIA_LOAD"); set {
		t.Fatal("system config must not be read when executable lookup fails")
	}
}
