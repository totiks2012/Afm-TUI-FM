package main

import (
	"bufio"
	"fmt"
	"github.com/gdamore/tcell/v2"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// The built-in Classic palette is always available, even with no themes directory.
var classicColors = map[string]tcell.Color{
	"background": tcell.ColorDefault, "foreground": tcell.NewRGBColor(217, 217, 217), "directory": tcell.ColorDarkCyan,
	"archive": tcell.NewRGBColor(192, 132, 252), "script_exec": tcell.NewRGBColor(74, 222, 128),
	"script": tcell.NewRGBColor(96, 165, 250), "binary": tcell.NewRGBColor(229, 184, 75),
	"symlink": tcell.NewRGBColor(34, 211, 238), "symlink_broken": tcell.ColorRed,
	"DarkGray": tcell.ColorDarkGray, "Yellow": tcell.ColorYellow, "White": tcell.ColorWhite,
	"Black": tcell.ColorBlack, "DarkBlue": tcell.ColorDarkBlue, "Green": tcell.ColorGreen,
	"Red": tcell.ColorRed, "Aqua": tcell.ColorAqua, "DarkCyan": tcell.ColorDarkCyan,
}
var currentColors = cloneColors(classicColors)
var activeTheme = "Classic"

func cloneColors(src map[string]tcell.Color) map[string]tcell.Color {
	dst := make(map[string]tcell.Color, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}
func themeColor(key string) tcell.Color {
	if v, ok := currentColors[key]; ok {
		return v
	}
	return classicColors[key]
}
func themeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "themes"
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err == nil {
		exe = resolved
	}
	return filepath.Join(filepath.Dir(exe), "themes")
}
func themeNames() []string {
	names := []string{"Classic"}
	entries, err := os.ReadDir(themeDir())
	if err != nil {
		return names
	}
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".ini") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		if strings.EqualFold(name, "classic") {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names[1:])
	return names
}
func applyTheme(name string) error {
	colors := cloneColors(classicColors)
	if true {
		filename := name + ".ini"
		if strings.EqualFold(name, "Classic") {
			filename = "classic.ini"
		}
		path := filepath.Join(themeDir(), filename)
		f, err := os.Open(path)
		if err != nil {
			if strings.EqualFold(name, "Classic") && os.IsNotExist(err) {
				currentColors = colors
				activeTheme = "Classic"
				return nil
			}
			return err
		}
		defer f.Close()
		scanner := bufio.NewScanner(f)
		section := ""
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
				continue
			}
			if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
				section = strings.TrimSpace(line[1 : len(line)-1])
				continue
			}
			kv := strings.SplitN(line, "=", 2)
			if len(kv) != 2 {
				return fmt.Errorf("неверная строка темы: %s", line)
			}
			key := strings.TrimSpace(kv[0])
			value := strings.TrimSpace(kv[1])
			if section == "theme" {
				continue
			}
			if section != "colors" {
				return fmt.Errorf("неизвестный раздел [%s]", section)
			}
			if _, ok := classicColors[key]; !ok {
				return fmt.Errorf("неизвестный цвет: %s", key)
			}
			c, err := parseThemeColor(value)
			if err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
			colors[key] = c
		}
		if err := scanner.Err(); err != nil {
			return err
		}
	}
	currentColors = colors
	activeTheme = name
	return nil
}
func parseThemeColor(s string) (tcell.Color, error) {
	if strings.EqualFold(s, "default") {
		return tcell.ColorDefault, nil
	}
	if len(s) == 7 && s[0] == '#' {
		var r, g, b uint8
		n, err := fmt.Sscanf(s, "#%02x%02x%02x", &r, &g, &b)
		if err == nil && n == 3 {
			return tcell.NewRGBColor(int32(r), int32(g), int32(b)), nil
		}
	}
	return tcell.ColorDefault, fmt.Errorf("ожидается цвет #RRGGBB или default, получено %q", s)
}

func themeStyle() tcell.Style { return tcell.StyleDefault.Background(themeColor("background")) }

// themeStatePath намеренно хранит active_theme рядом с бинарником:
// темы и их состояние должны переезжать вместе с каталогом программы.
func themeStatePath() string { return filepath.Join(filepath.Dir(themeDir()), "active_theme") }
func loadSavedTheme() {
	data, err := os.ReadFile(themeStatePath())
	if err == nil {
		_ = applyTheme(strings.TrimSpace(string(data)))
	}
}
func saveTheme(name string) error { return os.WriteFile(themeStatePath(), []byte(name+"\n"), 0644) }
