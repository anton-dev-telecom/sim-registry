package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

func Env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func Num(k string, d int) int {
	i, e := strconv.Atoi(os.Getenv(k))
	if e != nil || i < 1 {
		return d
	}
	return i
}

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
