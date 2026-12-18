package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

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

// Load reads KEY=VALUE settings from SIM_CONFIG (default "sim.conf") and
// exports them to the process environment without overriding existing
// variables. A missing file is ignored; UTF-8 BOM, blank lines, and # comments
// are skipped. Returns an error for unreadable files or lines without '='.
func Load() error {
	b, e := os.ReadFile(Env("SIM_CONFIG", "sim.conf"))
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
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
