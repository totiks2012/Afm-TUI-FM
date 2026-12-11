package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoadConfigDefaultsAndOverride(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "afm.conf")
	t.Setenv("AFM_CONFIG", path)

	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Shell != "/bin/bash" || cfg.Editor != "micro" || cfg.Open != "xdg-open" {
		t.Fatalf("defaults = %+v", cfg)
	}

	text := `shell = /bin/zsh
editor = micro -config /tmp/micro.json
open = gio open
`
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err = loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Shell != "/bin/zsh" || cfg.Editor != "micro -config /tmp/micro.json" || cfg.Open != "gio open" {
		t.Fatalf("loaded = %+v", cfg)
	}
}

func TestConfigPathUsesXDG(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AFM_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", dir)
	if got, want := configPath(), filepath.Join(dir, "afm", "afm.conf"); got != want {
		t.Fatalf("configPath = %q, want %q", got, want)
	}
}

func TestParseConfigRejects(t *testing.T) {
	tests := []struct {
		name string
		cfg  string
		want string
	}{
		{"no separator", "shell /bin/bash\n", "key = value"},
		{"unknown", "foo = bar\n", "unknown key"},
		{"duplicate", "editor = micro\neditor = vi\n", "duplicate key"},
		{"empty", "editor =\n", "empty value"},
		{"shell args", "shell = bash -l\n", "single executable"},
		{"unterminated", "editor = micro \"x\n", "unterminated"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := defaultConfig()
			errs := parseConfig(strings.NewReader(tt.cfg), &cfg)
			if len(errs) == 0 {
				t.Fatal("expected an error")
			}
			var got strings.Builder
			for _, err := range errs {
				got.WriteString(err.Error())
				got.WriteByte('\n')
			}
			if !strings.Contains(got.String(), tt.want) {
				t.Fatalf("got %q, want substring %q", got.String(), tt.want)
			}
		})
	}
}

func TestSplitArgs(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{"micro", []string{"micro"}},
		{"micro -config /tmp/x.json", []string{"micro", "-config", "/tmp/x.json"}},
		{`gio open`, []string{"gio", "open"}},
		{`editor --path "a b"`, []string{"editor", "--path", "a b"}},
		{`cmd 'a b' c\ d`, []string{"cmd", "a b", "c d"}},
		{`cmd ""`, []string{"cmd", ""}},
	}
	for _, tt := range tests {
		got, err := splitArgs(tt.in)
		if err != nil {
			t.Fatalf("splitArgs(%q): %v", tt.in, err)
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("splitArgs(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestCommandName(t *testing.T) {
	if got := commandName("gio open"); got != "gio" {
		t.Errorf("commandName = %q, want gio", got)
	}
	if got := commandName("/usr/bin/micro -x"); got != "micro" {
		t.Errorf("commandName = %q, want micro", got)
	}
}
