package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// Config holds user-tunable external commands. Themes and their state stay
// next to the binary by design; this config is user-specific.
type Config struct {
	Path   string
	Shell  string
	Editor string
	Open   string
}

func configErrorAt(line int, format string, args ...any) error {
	return fmt.Errorf("line %d: %s", line, fmt.Sprintf(format, args...))
}

func defaultConfig() Config {
	return Config{
		Shell:  "/bin/bash",
		Editor: "micro",
		Open:   "xdg-open",
	}
}

// configPath returns $AFM_CONFIG if set, otherwise $XDG_CONFIG_HOME/afm/afm.conf.
func configPath() string {
	if path := strings.TrimSpace(os.Getenv("AFM_CONFIG")); path != "" {
		return path
	}
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "afm", "afm.conf")
}

func loadConfig() (Config, error) {
	cfg := defaultConfig()
	path := configPath()
	cfg.Path = path
	if path == "" {
		return cfg, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return defaultConfig(), fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()
	if errs := parseConfig(f, &cfg); len(errs) > 0 {
		return defaultConfig(), errors.Join(errs...)
	}
	return cfg, nil
}

func parseConfig(r io.Reader, cfg *Config) []error {
	var errs []error
	seen := make(map[string]bool)
	sc := bufio.NewScanner(r)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		trimmed := strings.TrimSpace(strings.TrimSuffix(sc.Text(), "\r"))
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, value, found := strings.Cut(trimmed, "=")
		if !found {
			errs = append(errs, configErrorAt(lineNo, "expected key = value"))
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		if key == "" {
			errs = append(errs, configErrorAt(lineNo, "empty key"))
			continue
		}
		if value == "" {
			errs = append(errs, configErrorAt(lineNo, "empty value for %q", key))
			continue
		}
		if seen[key] {
			errs = append(errs, configErrorAt(lineNo, "duplicate key %q", key))
			continue
		}
		seen[key] = true
		if _, err := splitArgs(value); err != nil {
			errs = append(errs, configErrorAt(lineNo, "%s: %v", key, err))
			continue
		}
		switch key {
		case "shell":
			args, _ := splitArgs(value)
			if len(args) != 1 {
				errs = append(errs, configErrorAt(lineNo, "shell must be a single executable path"))
				continue
			}
			cfg.Shell = args[0]
		case "editor":
			cfg.Editor = value
		case "open":
			cfg.Open = value
		default:
			errs = append(errs, configErrorAt(lineNo, "unknown key %q", key))
		}
	}
	if err := sc.Err(); err != nil {
		errs = append(errs, fmt.Errorf("read config: %w", err))
	}
	return errs
}

// splitArgs splits a command line into arguments with single/double quotes
// and backslash escapes. No shell expansion or command execution is involved.
func splitArgs(s string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inSingle, inDouble, escaped, started := false, false, false, false
	for _, r := range s {
		if escaped {
			cur.WriteRune(r)
			started = true
			escaped = false
			continue
		}
		switch {
		case inSingle:
			if r == '\'' {
				inSingle = false
			} else {
				cur.WriteRune(r)
			}
			started = true
		case inDouble:
			switch r {
			case '"':
				inDouble = false
			case '\\':
				escaped = true
			default:
				cur.WriteRune(r)
			}
			started = true
		case r == '\'':
			inSingle = true
			started = true
		case r == '"':
			inDouble = true
			started = true
		case r == '\\':
			escaped = true
			started = true
		case unicode.IsSpace(r):
			if started {
				args = append(args, cur.String())
				cur.Reset()
				started = false
			}
		default:
			cur.WriteRune(r)
			started = true
		}
	}
	if escaped {
		return nil, fmt.Errorf("trailing backslash")
	}
	if inSingle || inDouble {
		return nil, fmt.Errorf("unterminated quote")
	}
	if started {
		args = append(args, cur.String())
	}
	if len(args) == 0 {
		return nil, fmt.Errorf("empty command")
	}
	return args, nil
}

func commandName(cmdline string) string {
	args, err := splitArgs(cmdline)
	if err != nil || len(args) == 0 {
		return cmdline
	}
	return filepath.Base(args[0])
}
