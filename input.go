package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func (a *AFM) InputHandler() func(*tcell.EventKey, func(tview.Primitive)) {
	return a.WrapInputHandler(func(event *tcell.EventKey, setFocus func(tview.Primitive)) {
		a.statusMessage = ""
		if a.shell != nil {
			// Alt+0 возвращает в панели. Esc и Ctrl+C остаются у VT.
			if event.Modifiers()&tcell.ModAlt != 0 && event.Key() == tcell.KeyRune && event.Rune() == '0' {
				a.shell.Close()
				a.shell = nil
				a.reloadPane(0)
				a.reloadPane(1)
				return
			}
			if a.shell.InputHandler() != nil {
				a.shell.InputHandler()(event, setFocus)
			}
			return
		}

		if a.showProgressModal {
			// Операция идёт в фоне; не даём клавишам менять состояние панелей.
			if event.Key() == tcell.KeyEscape || event.Key() == tcell.KeyCtrlC {
				if a.progress != nil {
					a.progress.requestCancel()
				}
			}
			return
		}
		if a.renameActive {
			a.handleRenameInput(event)
			return
		}
		if a.showSlashMenu {
			a.handleSlashInput(event)
			return
		}
		if a.showThemeMenu {
			a.handleThemeInput(event)
			return
		}
		if a.showOpenModal {
			a.handleOpenInput(event)
			return
		}

		if a.showConfirmModal {
			a.handleConfirmKeys(event)
			return
		}

		if a.showBookmarks {
			a.handleBookmarksInput(event)
			return
		}

		if a.showInputModal {
			a.handleInputModalKeys(event)
			return
		}

		if a.showDocModal {
			a.handleDocInput(event)
			return
		}

		if a.showMeModal {
			a.handleMeInput(event)
			return
		}

		modAlt := event.Modifiers()&tcell.ModAlt != 0
		modCtrl := event.Modifiers()&tcell.ModCtrl != 0

		// Ctrl+B открывает список закладок (tcell может передать KeyCtrlB или Rune+ModCtrl).
		if event.Key() == tcell.KeyCtrlB || (modCtrl && event.Key() == tcell.KeyRune && (event.Rune() == 'b' || event.Rune() == 'B')) {
			a.bookmarks = loadBookmarks()
			a.bookmarkCursor = 0
			a.bookmarkQuery = ""
			a.bookmarkSearching = false
			a.showBookmarks = true
			return
		}

		if modAlt && event.Key() == tcell.KeyRune {
			switch event.Rune() {
			case 'b', 'B': // Alt+B -> добавить каталог под курсором в закладки
				a.addCurrentBookmark()
				return
			case '1', 't':
				a.OpenTerminal("")
				return
			case '2':
				a.meMethods = getMeMethods()
				a.meQuery = ""
				a.meCursor = 0
				a.meScroll = 0
				a.meEscapePending = false
				a.showMeModal = true
				return
			case 'c', 'C': // Alt+C: отмеченные файлы либо файл под курсором
				paths := a.currentMarkedPaths()
				if len(paths) == 0 {
					a.statusMessage = "Alt+C: нечего копировать"
					return
				}
				if err := copyFileObjectsToClipboard(paths); err != nil {
					a.statusMessage = "Alt+C: " + err.Error()
				} else {
					a.statusMessage = fmt.Sprintf("Alt+C: файлов в буфере: %d", len(paths))
				}
				return
			case 'v', 'V': // Alt+V: вставить файлы из системного буфера в активную панель
				sources, err := clipboardFilePaths()
				if err != nil {
					a.statusMessage = "Alt+V: " + err.Error()
					return
				}
				dstDir := a.GetCurrentDir()
				pairs := make([]transferPair, 0, len(sources))
				for _, src := range sources {
					pairs = append(pairs, transferPair{src: src, dst: filepath.Join(dstDir, filepath.Base(src))})
				}
				a.startTransferOperation("Alt+V: вставка", pairs, false)
				return
			case '4': // Alt+4 -> Copy selected absolute path to clipboard
				sel := a.GetSelectedEntry()
				if sel == nil {
					a.statusMessage = "Alt+4: нечего копировать — нет выбранного файла"
					return
				}
				selectedPath, err := filepath.Abs(filepath.Join(a.GetCurrentDir(), sel.Name))
				if err != nil {
					a.statusMessage = "Alt+4: ошибка пути: " + err.Error()
					return
				}
				pathText := filepath.Clean(selectedPath)
				clipErr := copyToClipboard(pathText)
				primaryErr := copyToPrimary(pathText)
				switch {
				case clipErr == nil && primaryErr == nil:
					a.statusMessage = "Alt+4: путь скопирован в CLIPBOARD и PRIMARY"
				case clipErr != nil && primaryErr != nil:
					a.statusMessage = "Alt+4: ошибки: " + clipErr.Error() + "; " + primaryErr.Error()
				case clipErr != nil:
					a.statusMessage = "Alt+4: PRIMARY готов, CLIPBOARD: " + clipErr.Error()
				default:
					a.statusMessage = "Alt+4: CLIPBOARD готов, PRIMARY: " + primaryErr.Error()
				}
				return
			case '3': // Alt+3 -> Touch
				a.inputTitle = "Создать файл"
				a.inputValue = ""
				a.inputAction = func(name string) {
					if name != "" {
						target := filepath.Join(a.GetCurrentDir(), name)
						f, _ := os.Create(target)
						if f != nil {
							f.Close()
						}
					}
				}
				a.showInputModal = true
				return
			case '5': // Alt+5 -> копирование отмеченных объектов (или текущего)
				sources := a.currentMarkedPaths()
				if len(sources) == 0 {
					a.statusMessage = "Alt+5: нечего копировать"
					return
				}
				dstDir := a.GetOtherDir()
				pairs := make([]transferPair, 0, len(sources))
				for _, src := range sources {
					pairs = append(pairs, transferPair{src: src, dst: filepath.Join(dstDir, filepath.Base(src))})
				}
				a.startTransferOperation("Alt+5: копирование", pairs, false)
				return
			case '6': // Alt+6 -> переименование одного или перемещение отмеченных
				sources := a.currentMarkedPaths()
				if len(sources) == 0 {
					a.statusMessage = "Alt+6: нечего перемещать"
					return
				}
				srcDir, dstDir := a.GetCurrentDir(), a.GetOtherDir()
				sameDir := filepath.Clean(srcDir) == filepath.Clean(dstDir)
				if len(sources) > 1 {
					if sameDir {
						a.statusMessage = "Alt+6: открой каталог назначения во второй панели"
						return
					}
					a.inputTitle = fmt.Sprintf("Переместить %d объектов в каталог", len(sources))
					a.inputValue = dstDir
					a.inputAction = func(value string) {
						if value == "" {
							return
						}
						destinationDir := value
						if !filepath.IsAbs(destinationDir) {
							destinationDir = filepath.Join(dstDir, destinationDir)
						}
						destinationDir = filepath.Clean(destinationDir)
						pairs := make([]transferPair, 0, len(sources))
						for _, src := range sources {
							pairs = append(pairs, transferPair{src: src, dst: filepath.Join(destinationDir, filepath.Base(src))})
						}
						a.startTransferOperation("Alt+6: перемещение", pairs, true)
					}
					a.showInputModal = true
					return
				}

				src := sources[0]
				sameDir = filepath.Clean(filepath.Dir(src)) == filepath.Clean(dstDir)
				if sameDir {
					a.inputTitle = "Переименовать: новое имя"
					a.inputValue = ""
				} else {
					a.inputTitle = "Переместить: путь назначения"
					a.inputValue = filepath.Join(dstDir, filepath.Base(src))
				}
				a.inputAction = func(value string) {
					if value == "" {
						return
					}
					destination := value
					if !filepath.IsAbs(destination) {
						baseDir := dstDir
						if sameDir {
							baseDir = srcDir
						}
						destination = filepath.Join(baseDir, destination)
					}
					destination = filepath.Clean(destination)
					if sameDir {
						if err := movePath(src, destination); err != nil {
							a.statusMessage = "Alt+6: ошибка: " + err.Error()
						} else {
							delete(a.marked, filepath.Clean(src))
							a.statusMessage = "Переименовано: " + filepath.Base(destination)
						}
						a.refreshPanes()
						return
					}
					a.startTransferOperation("Alt+6: перемещение", []transferPair{{src: src, dst: destination}}, true)
				}
				a.showInputModal = true
				return
			case '7': // Alt+7 -> MkDir
				a.inputTitle = "Создать папку"
				a.inputValue = ""
				a.inputAction = func(name string) {
					if name != "" {
						target := filepath.Join(a.GetCurrentDir(), name)
						_ = os.MkdirAll(target, 0755)
					}
				}
				a.showInputModal = true
				return
			case '9': // Alt+9 -> дублёр Insert: переключить отметку и перейти дальше
				p := a.activePane
				filtered := a.getFilteredEntries(p)
				if len(filtered) > 0 && a.cursors[p] < len(filtered) {
					entry := filtered[a.cursors[p]]
					path := filepath.Clean(filepath.Join(a.paths[p], entry.Name))
					if a.marked[path] {
						delete(a.marked, path)
					} else {
						a.marked[path] = true
					}
					if a.cursors[p] < len(filtered)-1 {
						a.cursors[p]++
					}
					a.statusMessage = fmt.Sprintf("Alt+9: отмечено в панели: %d", a.countMarkedInDir(a.paths[p]))
				} else {
					a.statusMessage = "Alt+9: нет объекта для отметки"
				}
				return
			case '8': // Alt+8 -> удаление только после подтверждения
				targets := a.currentMarkedPaths()
				if len(targets) == 0 {
					a.statusMessage = "Alt+8: нечего удалять"
					return
				}
				a.confirmTitle = "Подтверждение удаления"
				a.confirmLines = []string{fmt.Sprintf("Удалить %d объект(ов)?", len(targets))}
				for i, target := range targets {
					if i >= 4 {
						a.confirmLines = append(a.confirmLines, "...")
						break
					}
					a.confirmLines = append(a.confirmLines, "• "+filepath.Base(target))
				}
				a.confirmAction = func() {
					removed := 0
					var firstErr error
					for _, target := range targets {
						if err := os.RemoveAll(target); err != nil {
							if firstErr == nil {
								firstErr = fmt.Errorf("%s: %w", filepath.Base(target), err)
							}
							continue
						}
						removed++
						delete(a.marked, filepath.Clean(target))
					}
					a.queries[a.activePane] = ""
					a.reloadPane(a.activePane)
					if firstErr != nil {
						a.statusMessage = fmt.Sprintf("Удалено %d/%d; ошибка: %v", removed, len(targets), firstErr)
					} else {
						a.statusMessage = fmt.Sprintf("Удалено объектов: %d", removed)
					}
				}
				a.showConfirmModal = true
				return
			case '0':
				a.app.Stop()
				return
			default:
				// Показываем, какой символ фактически дошёл от терминала.
				a.statusMessage = fmt.Sprintf("Получена Alt-комбинация: Rune=%q Key=%v Modifiers=%v", event.Rune(), event.Key(), event.Modifiers())
				return
			}
		}

		if event.Key() == tcell.KeyRune && event.Rune() == '/' && event.Modifiers()&tcell.ModAlt == 0 && event.Modifiers()&tcell.ModCtrl == 0 {
			a.showSlashMenu = true
			a.slashQuery = ""
			a.slashCursor = 0
			return
		}
		p := a.activePane
		filtered := a.getFilteredEntries(p)

		switch event.Key() {
		case tcell.KeyInsert:
			if len(filtered) > 0 && a.cursors[p] < len(filtered) {
				entry := filtered[a.cursors[p]]
				if entry.Virtual {
					a.statusMessage = "tmp_mnt: открой Enter или стрелкой вправо"
					return
				}
				path := filepath.Clean(filepath.Join(a.paths[p], entry.Name))
				if a.marked[path] {
					delete(a.marked, path)
				} else {
					a.marked[path] = true
				}
				if a.cursors[p] < len(filtered)-1 {
					a.cursors[p]++
				}
				a.statusMessage = fmt.Sprintf("Отмечено в панели: %d", a.countMarkedInDir(a.paths[p]))
			}
		case tcell.KeyTab:
			a.activePane = 1 - a.activePane
		case tcell.KeyUp:
			if a.cursors[p] > 0 {
				a.cursors[p]--
			}
		case tcell.KeyDown:
			if a.cursors[p] < len(filtered)-1 {
				a.cursors[p]++
			}
		case tcell.KeyHome:
			a.cursors[p] = 0
		case tcell.KeyEnd:
			a.cursors[p] = max(0, len(filtered)-1)
		case tcell.KeyPgUp, tcell.KeyPgDn:
			// Page size equals the visible file rows, excluding title and status.
			_, _, _, height := a.GetInnerRect()
			page := max(1, height-2)
			if event.Key() == tcell.KeyPgUp {
				a.cursors[p] = max(0, a.cursors[p]-page)
			} else {
				a.cursors[p] = min(max(0, len(filtered)-1), a.cursors[p]+page)
			}
		case tcell.KeyRight: // Вход в директорию по стрелке вправо
			if len(filtered) > 0 && a.cursors[p] < len(filtered) {
				e := filtered[a.cursors[p]]
				if e.IsDir {
					a.enterPaneDir(p, e)
				}
			}
		case tcell.KeyLeft: // Выход на уровень вверх по стрелке влево
			a.leavePaneDir(p)
		case tcell.KeyEnter:
			if len(filtered) > 0 && a.cursors[p] < len(filtered) {
				e := filtered[a.cursors[p]]
				if e.IsDir {
					a.enterPaneDir(p, e)
				} else {
					path, err := filepath.Abs(filepath.Join(a.paths[p], e.Name))
					if err != nil {
						a.statusMessage = "Ошибка пути: " + err.Error()
						return
					}
					a.openFilePath = path
					a.openChoice = 0
					a.showOpenModal = true
				}
			}
		case tcell.KeyBackspace, tcell.KeyBackspace2:
			// Стираем символ из поиска. Если поиск пуст — выходим на уровень вверх
			if len(a.queries[p]) > 0 {
				a.queries[p] = a.queries[p][:len(a.queries[p])-1]
				a.cursors[p] = 0
			} else {
				a.leavePaneDir(p)
			}
		case tcell.KeyRune:
			if !modAlt {
				a.queries[p] += string(event.Rune())
				a.cursors[p] = 0
			}
		}
	})
}
