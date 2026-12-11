package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/gdamore/tcell/v2"
)

// /r is deliberately local to the active panel: no second panel is involved.
func (a *AFM) startRename() {
	entry := a.GetSelectedEntry()
	if entry == nil || entry.Virtual || entry.Name == ".." {
		a.statusMessage = "Rename: выбери обычный файл или каталог"
		return
	}
	a.renameSource = filepath.Join(a.GetCurrentDir(), entry.Name)
	a.renameValue = []rune(entry.Name)
	a.renameCursor = len(a.renameValue)
	a.renameActive = true
}
func (a *AFM) handleRenameInput(event *tcell.EventKey) {
	v := a.renameValue
	c := a.renameCursor
	switch event.Key() {
	case tcell.KeyEscape:
		a.renameActive = false
	case tcell.KeyEnter:
		name := string(v)
		a.renameActive = false
		if name == "" || name == "." || name == ".." || strings.ContainsRune(name, '/') || strings.ContainsRune(name, 0) {
			a.statusMessage = "Rename: недопустимое имя"
			return
		}
		if name == filepath.Base(a.renameSource) {
			return
		}
		dest := filepath.Join(filepath.Dir(a.renameSource), name)
		if _, err := os.Lstat(dest); err == nil {
			a.statusMessage = "Rename: имя уже существует: " + name
			return
		} else if !os.IsNotExist(err) {
			a.statusMessage = "Rename: " + err.Error()
			return
		}
		if err := os.Rename(a.renameSource, dest); err != nil {
			a.statusMessage = "Rename: " + err.Error()
			return
		}
		a.refreshPanes()
		p := a.activePane
		for i, e := range a.getFilteredEntries(p) {
			if e.Name == name {
				a.cursors[p] = i
				break
			}
		}
		if a.marked[filepath.Clean(a.renameSource)] {
			delete(a.marked, filepath.Clean(a.renameSource))
			a.marked[filepath.Clean(dest)] = true
		}
		a.statusMessage = "Переименовано: " + name
	case tcell.KeyLeft:
		if c > 0 {
			a.renameCursor--
		}
	case tcell.KeyRight:
		if c < len(v) {
			a.renameCursor++
		}
	case tcell.KeyHome, tcell.KeyCtrlA:
		a.renameCursor = 0
	case tcell.KeyEnd, tcell.KeyCtrlE:
		a.renameCursor = len(v)
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if c > 0 {
			a.renameValue = append(v[:c-1], v[c:]...)
			a.renameCursor--
		}
	case tcell.KeyDelete:
		if c < len(v) {
			a.renameValue = append(v[:c], v[c+1:]...)
		}
	case tcell.KeyRune:
		if event.Modifiers()&(tcell.ModAlt|tcell.ModCtrl) == 0 {
			a.renameValue = append(v[:c], append([]rune{event.Rune()}, v[c:]...)...)
			a.renameCursor++
		}
	}
}
