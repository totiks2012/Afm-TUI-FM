package main

import (
	"fmt"
	"path/filepath"

	"github.com/gdamore/tcell/v2"
)

func (a *AFM) Draw(screen tcell.Screen) {
	// Фон не заливаем: tview очищает экран каждый кадр (Application.draw),
	// а панели со строкой статуса покрывают всю область. Box.DrawForSubclass
	// заливал весь экран SetContent'ом, который тут же перекрывался панелями.
	x, y, w, h := a.GetInnerRect()
	if w <= 0 || h <= 0 {
		return
	}

	if a.shell != nil {
		a.shell.SetRect(x, y, w, h)
		a.shell.Draw(screen)
		return
	}

	paneW := (w - 1) / 2
	a.drawPane(screen, 0, x, y, paneW, h-1)
	a.drawPane(screen, 1, x+paneW+1, y, paneW, h-1)

	for i := 0; i < h-1; i++ {
		screen.SetContent(x+paneW, y+i, '│', nil, themeStyle().Foreground(themeColor("DarkGray")))
	}

	status := " Alt+1 Term  Alt+2 me  Alt+3 Touch  Alt+4 Path  Alt+5 Copy  Alt+6 Move/Rename  Alt+7 MkDir  Alt+8 Rm  Alt+9 Insert  Alt+C File  Alt+V Paste  Alt+B Bookmark  Ctrl+B List  Alt+0 Quit"
	if a.statusMessage != "" {
		// Сообщение показываем в той же нижней строке, не убирая подсказки.
		status = " " + a.statusMessage + "  |" + status
	}
	if a.renameActive {
		status = " Rename: " + string(a.renameValue) + "   [Enter] OK  [Esc] Cancel"
	}
	statusRunes := []rune(status)
	stStyle := themeStyle().Background(themeColor("DarkBlue")).Foreground(themeColor("White"))
	for i := 0; i < w; i++ {
		ch := ' '
		if i < len(statusRunes) {
			ch = statusRunes[i]
		}
		screen.SetContent(x+i, y+h-1, ch, nil, stStyle)
	}
	if a.renameActive {
		// Keep the caret visible when a long name exceeds the status line.
		prefix := []rune(" Rename: ")
		suffix := []rune("   [Enter] OK  [Esc] Cancel")
		room := w - len(prefix) - len(suffix)
		if room < 1 {
			room = w - len(prefix)
		}
		if room > 0 {
			start := 0
			if a.renameCursor >= room {
				start = a.renameCursor - room + 1
			}
			if start > len(a.renameValue) {
				start = len(a.renameValue)
			}
			for i := 0; i < room && start+i < len(a.renameValue); i++ {
				screen.SetContent(x+len(prefix)+i, y+h-1, a.renameValue[start+i], nil, stStyle)
			}
			caret := a.renameCursor - start
			if caret >= 0 && caret < room && len(prefix)+caret < w {
				ch := ' '
				if a.renameCursor < len(a.renameValue) {
					ch = a.renameValue[a.renameCursor]
				}
				screen.SetContent(x+len(prefix)+caret, y+h-1, ch, nil, stStyle.Reverse(true))
			}
		}
	}

	if a.showProgressModal {
		a.drawProgressModal(screen, x, y, w, h)
	} else if a.showOpenModal {
		a.drawOpenModal(screen, x, y, w, h)
	} else if a.showConfirmModal {
		a.drawConfirmModal(screen, x, y, w, h)
	} else if a.showBookmarks {
		a.drawBookmarksModal(screen, x, y, w, h)
	} else if a.showInputModal {
		a.drawInputModal(screen, x, y, w, h)
	} else if a.showDocModal {
		a.drawDocModal(screen, x, y, w, h)
	} else if a.showMeModal {
		a.drawMeModal(screen, x, y, w, h)
	}
	if a.showSlashMenu {
		a.drawSlashMenu(screen, x, y, w, h)
	}
	if a.showThemeMenu {
		a.drawThemeMenu(screen, x, y, w, h)
	}
}

func (a *AFM) drawPane(screen tcell.Screen, idx int, x, y, w, h int) {
	active := idx == a.activePane
	borderSt := themeStyle().Foreground(themeColor("DarkGray"))
	if active {
		borderSt = themeStyle().Foreground(themeColor("Yellow"))
	}

	title := fmt.Sprintf(" %s ", a.paths[idx])
	if a.queries[idx] != "" {
		title = fmt.Sprintf(" %s [%s] ", a.paths[idx], a.queries[idx])
	}

	for i, r := range []rune(title) {
		if i < w {
			screen.SetContent(x+i, y, r, nil, borderSt.Bold(true))
		}
	}

	entries := a.getFilteredEntries(idx)
	cursor := a.cursors[idx]

	// Держим курсор в видимой области, прокручивая список, а не экран.
	// У каждой панели собственное положение прокрутки.
	visibleRows := max(0, h-1)
	if len(entries) == 0 {
		cursor = 0
	} else if cursor >= len(entries) {
		cursor = len(entries) - 1
	}
	if cursor < 0 {
		cursor = 0
	}
	a.cursors[idx] = cursor
	if visibleRows > 0 {
		maxScroll := max(0, len(entries)-visibleRows)
		if a.paneScroll[idx] > maxScroll {
			a.paneScroll[idx] = maxScroll
		}
		if a.paneScroll[idx] < 0 {
			a.paneScroll[idx] = 0
		}
		if cursor < a.paneScroll[idx] {
			a.paneScroll[idx] = cursor
		}
		if cursor >= a.paneScroll[idx]+visibleRows {
			a.paneScroll[idx] = cursor - visibleRows + 1
		}
	}

	for i := 0; i < visibleRows; i++ {
		row := y + 1 + i
		entryIndex := a.paneScroll[idx] + i
		if entryIndex >= len(entries) {
			// Пустые строки не заливаем: экран уже очищен tview.
			continue
		}

		if !entries[entryIndex].Classified {
			a.classifyEntry(&entries[entryIndex], a.paths[idx])
		}
		entry := entries[entryIndex]
		st := themeStyle().Foreground(themeColor("foreground")) // текст: светло-серый
		if entry.Symlink {
			if entry.Broken {
				st = st.Foreground(themeColor("symlink_broken")) // битая ссылка: красный
			} else {
				st = st.Foreground(themeColor("symlink")) // ссылка: голубой
			}
		} else if entry.IsDir {
			st = st.Foreground(themeColor("directory")).Bold(true) // каталог: бирюзовый
		} else if isArchiveName(entry.Name) {
			st = st.Foreground(themeColor("archive")) // архив: фиолетовый
		} else if entry.Script && entry.Exec {
			st = st.Foreground(themeColor("script_exec")) // исполняемый скрипт: зелёный
		} else if entry.Script {
			st = st.Foreground(themeColor("script")) // скрипт без +x: голубой
		} else if entry.Binary {
			st = st.Foreground(themeColor("binary")) // бинарник: янтарный
		}
		highlight := active && entryIndex == cursor
		if highlight {
			st = st.Background(themeColor("White")).Foreground(themeColor("Black"))
		}

		fullPath := filepath.Clean(filepath.Join(a.paths[idx], entry.Name))
		mark := "    "
		if a.marked[fullPath] {
			mark = "[+] "
		}
		// Для ссылки резервируем 2 колонки под маркер " →".
		limit := w
		if entry.Symlink {
			limit = w - 2
		}
		col := 0
		for _, r := range mark {
			if col >= w {
				break
			}
			screen.SetContent(x+col, row, r, nil, st)
			col++
		}
		for _, r := range entry.Name {
			if col >= limit {
				break
			}
			screen.SetContent(x+col, row, r, nil, st)
			col++
		}
		if entry.Symlink {
			for _, r := range " →" {
				if col >= w {
					break
				}
				screen.SetContent(x+col, row, r, nil, st)
				col++
			}
		} else if entry.IsDir && col < w {
			screen.SetContent(x+col, row, '/', nil, st)
			col++
		}
		// Подсветка активной строки — во всю ширину панели; остальные
		// строки дозаполнять пробелами не нужно (экран уже очищен).
		if highlight {
			for ; col < w; col++ {
				screen.SetContent(x+col, row, ' ', nil, st)
			}
		}
	}
}
