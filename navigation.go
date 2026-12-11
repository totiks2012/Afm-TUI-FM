package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rivo/tview"
)

func NewAFM(app *tview.Application, startDir string) *AFM {
	if startDir == "" {
		home, err := os.UserHomeDir()
		if err == nil && home != "" {
			startDir = home
		} else {
			startDir, _ = os.Getwd()
		}
	}
	if startDir == "" {
		startDir = "/"
	}

	afm := &AFM{
		Box:        tview.NewBox(),
		app:        app,
		paths:      [2]string{startDir, startDir},
		activePane: 0,
		marked:     make(map[string]bool),
	}
	cfg, cfgErr := loadConfig()
	afm.config = cfg
	if cfgErr != nil {
		afm.statusMessage = "afm.conf: " + cfgErr.Error()
	}
	afm.reloadPane(0)
	afm.reloadPane(1)
	afm.bookmarks = loadBookmarks()
	loadSavedTheme()
	return afm
}

func (a *AFM) reloadPane(idx int) {
	entries, _ := readDir(a.paths[idx])
	a.entries[idx] = entries

	filtered := a.getFilteredEntries(idx)
	if a.cursors[idx] >= len(filtered) {
		a.cursors[idx] = max(0, len(filtered)-1)
	}
}

func (a *AFM) getFilteredEntries(idx int) []Entry {
	q := strings.ToLower(a.queries[idx])
	if q == "" {
		return a.entries[idx]
	}
	var out []Entry
	for _, e := range a.entries[idx] {
		if strings.Contains(strings.ToLower(e.Name), q) {
			out = append(out, e)
		}
	}
	return out
}

func (a *AFM) GetCurrentDir() string {
	return a.paths[a.activePane]
}

func (a *AFM) GetOtherDir() string {
	return a.paths[1-a.activePane]
}

func (a *AFM) GetSelectedEntry() *Entry {
	p := a.activePane
	filtered := a.getFilteredEntries(p)
	if len(filtered) == 0 || a.cursors[p] >= len(filtered) {
		return nil
	}
	return &filtered[a.cursors[p]]
}

func (a *AFM) OpenTerminal(cmdStr string) *AFMShellWindow {
	if a.shell != nil {
		a.shell.Close()
		a.shell = nil
	}
	sh, err := NewAFMShellWindow(a.app, cmdStr, a.GetCurrentDir(), a.config.Shell, func(shell *AFMShellWindow) {
		// Старый PTY мог завершиться уже после открытия нового: не затираем его.
		if a.shell != shell {
			return
		}
		a.shell = nil
		a.reloadPane(0)
		a.reloadPane(1)
	}, func() bool { return true })

	if err != nil {
		return nil
	}
	a.shell = sh
	return sh
}

// currentMarkedPaths возвращает отмеченные объекты активного каталога.
// Если отметок нет, возвращает только объект под курсором.
func (a *AFM) currentMarkedPaths() []string {
	dir := filepath.Clean(a.GetCurrentDir())
	var paths []string
	for path := range a.marked {
		if filepath.Dir(path) == dir {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	if len(paths) > 0 {
		return paths
	}
	if sel := a.GetSelectedEntry(); sel != nil && !sel.Virtual {
		return []string{filepath.Join(dir, sel.Name)}
	}
	return nil
}

func (a *AFM) clearMarks(paths []string) {
	for _, path := range paths {
		delete(a.marked, filepath.Clean(path))
	}
}

func (a *AFM) countMarkedInDir(dir string) int {
	dir = filepath.Clean(dir)
	count := 0
	for path := range a.marked {
		if filepath.Dir(filepath.Clean(path)) == dir {
			count++
		}
	}
	return count
}

func (a *AFM) refreshPanes() {
	a.queries[0], a.queries[1] = "", ""
	a.reloadPane(0)
	a.reloadPane(1)
}
