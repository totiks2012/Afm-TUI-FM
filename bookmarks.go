package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	"github.com/gdamore/tcell/v2"
)

func bookmarkFile() string {
	configDir, err := os.UserConfigDir()
	if err != nil || configDir == "" {
		return filepath.Join(os.TempDir(), "afm-bookmarks")
	}
	return filepath.Join(configDir, "afm", "bookmarks")
}

func loadBookmarks() []string {
	f, err := os.Open(bookmarkFile())
	if err != nil {
		return nil
	}
	defer f.Close()
	var result []string
	seen := make(map[string]bool)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		path := strings.TrimSpace(scanner.Text())
		if path == "" {
			continue
		}
		path = filepath.Clean(path)
		if !seen[path] {
			result = append(result, path)
			seen[path] = true
		}
	}
	return result
}

func (a *AFM) saveBookmarks() error {
	path := bookmarkFile()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	content := strings.Join(a.bookmarks, "\n")
	if content != "" {
		content += "\n"
	}
	return os.WriteFile(path, []byte(content), 0644)
}

func (a *AFM) addCurrentBookmark() {
	entry := a.GetSelectedEntry()
	if entry == nil || !entry.IsDir {
		a.statusMessage = "Alt+B: выбери каталог, не открывая его"
		return
	}
	path := filepath.Clean(filepath.Join(a.GetCurrentDir(), entry.Name))
	for _, existing := range a.bookmarks {
		if filepath.Clean(existing) == path {
			a.statusMessage = "Закладка уже существует: " + path
			return
		}
	}
	a.bookmarks = append(a.bookmarks, path)
	if err := a.saveBookmarks(); err != nil {
		a.bookmarks = a.bookmarks[:len(a.bookmarks)-1]
		a.statusMessage = "Не удалось сохранить закладку: " + err.Error()
		return
	}
	a.statusMessage = "Добавлена закладка: " + path
}

func (a *AFM) filteredBookmarks() []string {
	if a.bookmarkQuery == "" {
		return a.bookmarks
	}
	var result []string
	q := strings.ToLower(a.bookmarkQuery)
	for _, path := range a.bookmarks {
		if strings.Contains(strings.ToLower(filepath.Base(path)), q) || strings.Contains(strings.ToLower(path), q) {
			result = append(result, path)
		}
	}
	return result
}

func (a *AFM) drawBookmarksModal(screen tcell.Screen, x, y, w, h int) {
	mw := min(76, w)
	mh := min(h, max(7, min(len(a.bookmarks)+5, 18)))
	mx, my := x+(w-mw)/2, y+(h-mh)/2
	bg := themeStyle().Background(themeColor("Black")).Foreground(themeColor("White"))
	for row := 0; row < mh; row++ {
		for col := 0; col < mw; col++ {
			screen.SetContent(mx+col, my+row, ' ', nil, bg)
		}
	}
	drawBox(screen, mx, my, mw, mh, themeColor("Aqua"), " Закладки каталогов ")
	query := "Поиск: " + a.bookmarkQuery
	if a.bookmarkSearching {
		query += "_"
	}
	for i, r := range []rune(query) {
		if i >= mw-4 {
			break
		}
		screen.SetContent(mx+2+i, my+1, r, nil, themeStyle().Foreground(themeColor("Green")))
	}
	filtered := a.filteredBookmarks()
	if len(filtered) == 0 {
		msg := "Нет совпадений"
		if len(a.bookmarks) == 0 {
			msg = "Закладок пока нет"
		}
		for i, r := range []rune(msg) {
			if i >= mw-4 {
				break
			}
			screen.SetContent(mx+2+i, my+3, r, nil, bg)
		}
	} else {
		visible := max(0, mh-5)
		start := max(0, a.bookmarkCursor-visible+1)
		for row := 0; row < visible && start+row < len(filtered); row++ {
			idx := start + row
			style := bg
			if idx == a.bookmarkCursor {
				style = style.Background(themeColor("White")).Foreground(themeColor("Black")).Bold(true)
			}
			for col, r := range []rune(filtered[idx]) {
				if col >= mw-4 {
					break
				}
				screen.SetContent(mx+2+col, my+3+row, r, nil, style)
			}
		}
	}
	hint := "[/] Поиск  [d] Удалить  [Enter] Перейти  [Esc] Закрыть"
	if a.bookmarkSearching {
		hint = "[Enter] Найти  [Esc] Сбросить поиск  [Backspace] Стереть"
	}
	for i, r := range []rune(hint) {
		if i >= mw-4 {
			break
		}
		screen.SetContent(mx+2+i, my+mh-2, r, nil, themeStyle().Foreground(themeColor("Yellow")).Bold(true))
	}
}

func (a *AFM) handleBookmarksInput(event *tcell.EventKey) {
	if a.bookmarkSearching {
		switch event.Key() {
		case tcell.KeyEscape:
			a.bookmarkSearching = false
			a.bookmarkQuery = ""
			a.bookmarkCursor = 0
		case tcell.KeyEnter:
			a.bookmarkSearching = false
		case tcell.KeyBackspace, tcell.KeyBackspace2:
			r := []rune(a.bookmarkQuery)
			if len(r) > 0 {
				a.bookmarkQuery = string(r[:len(r)-1])
				a.bookmarkCursor = 0
			}
		case tcell.KeyRune:
			if event.Modifiers()&(tcell.ModAlt|tcell.ModCtrl) == 0 {
				a.bookmarkQuery += string(event.Rune())
				a.bookmarkCursor = 0
			}
		}
		return
	}
	filtered := a.filteredBookmarks()
	if a.bookmarkCursor >= len(filtered) {
		a.bookmarkCursor = max(0, len(filtered)-1)
	}
	if event.Key() == tcell.KeyRune && event.Modifiers()&(tcell.ModAlt|tcell.ModCtrl) == 0 {
		switch event.Rune() {
		// На русской раскладке клавиша "/" выдаёт "." или ",",
		// поэтому поиск должен запускаться и с этих символов.
		case '/', '.', ',', '?':
			a.bookmarkSearching = true
			a.bookmarkCursor = 0
			return
		case 'd':
			if len(filtered) == 0 {
				return
			}
			removed := filtered[a.bookmarkCursor]
			previous := append([]string(nil), a.bookmarks...)
			for i, path := range a.bookmarks {
				if path == removed {
					a.bookmarks = append(a.bookmarks[:i:i], a.bookmarks[i+1:]...)
					break
				}
			}
			if err := a.saveBookmarks(); err != nil {
				a.bookmarks = previous
				a.statusMessage = "Не удалось удалить закладку: " + err.Error()
				return
			}
			a.bookmarkCursor = min(a.bookmarkCursor, max(0, len(a.filteredBookmarks())-1))
			a.statusMessage = "Закладка удалена (каталог сохранён): " + removed
			return
		}
	}
	switch event.Key() {
	case tcell.KeyEscape:
		if a.bookmarkQuery != "" {
			a.bookmarkQuery = ""
			a.bookmarkCursor = 0
		} else {
			a.showBookmarks = false
		}
	case tcell.KeyUp:
		if a.bookmarkCursor > 0 {
			a.bookmarkCursor--
		}
	case tcell.KeyDown:
		if a.bookmarkCursor < len(filtered)-1 {
			a.bookmarkCursor++
		}
	case tcell.KeyEnter:
		if len(filtered) == 0 {
			return
		}
		path := filtered[a.bookmarkCursor]
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			a.statusMessage = "Закладка недоступна: " + path
			return
		}
		p := a.activePane
		a.paths[p] = path
		a.cursors[p] = 0
		a.queries[p] = ""
		a.reloadPane(p)
		a.showBookmarks = false
		a.statusMessage = "Открыта закладка: " + path
	}
}
