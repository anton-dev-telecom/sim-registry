package config

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// systemConfigPath is the fallback configuration file read when neither
// SIM_CONFIG is set nor sim.conf exists next to the executable. It is a
// variable so tests can override the system path.
var systemConfigPath = "/etc/sim-register/sim.conf"

// executablePath returns the path to the running executable. It is a variable
// so tests can inject an executable location without touching the real binary.
var executablePath = os.Executable

// Env returns the value of environment variable k, or d when k is unset or empty.
func Env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

// Num parses environment variable k as a positive integer, returning d when k
// is unset, not an integer, or less than 1.
func Num(k string, d int) int {
	i, e := strconv.Atoi(os.Getenv(k))
	if e != nil || i < 1 {
		return d
	}
	return i
}

// Load reads KEY=VALUE settings from a config file and exports them to the
// process environment without overriding existing variables. A non-empty
// SIM_CONFIG is read exclusively before resolving the executable path.
// Otherwise Load reads sim.conf next to the executable and falls back to
// /etc/sim-register/sim.conf only when the local file does not exist.
// A missing selected file is ignored; an error in a found file never falls
// back to another file. UTF-8 BOM, blank lines, and # comments are skipped.
// Returns an error for unreadable files or lines without '='.
func Load() error {
	if p := os.Getenv("SIM_CONFIG"); p != "" {
		return readFile(p)
	}
	exe, err := executablePath()
	if err != nil {
		return err
	}
	return load(filepath.Dir(exe), systemConfigPath)
}

// load reads sim.conf from exeDir, falling back to systemPath only when the
// local file does not exist.
func load(exeDir, systemPath string) error {
	b, err := os.ReadFile(filepath.Join(exeDir, "sim.conf"))
	if os.IsNotExist(err) {
		return readFile(systemPath)
	}
	if err != nil {
		return err
	}
	return apply(b)
}

// readFile reads and applies one config file, ignoring a missing file.
func readFile(path string) error {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return apply(b)
}

// apply exports KEY=VALUE lines from b without overriding existing variables.
func apply(b []byte) error {
	for _, line := range strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return errors.New("строка sim.conf без знака =")
		}
		if _, set := os.LookupEnv(k); !set {
			if e := os.Setenv(k, v); e != nil {
				return e
			}
		}
	}
	return nil
}
