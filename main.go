package main

import (
	"fmt"
	"os"

	"github.com/rivo/tview"
)

type AFM struct {
	*tview.Box
	app          *tview.Application
	paths        [2]string
	entries      [2][]Entry
	cursors      [2]int
	paneScroll   [2]int    // Первая видимая строка в каждой панели
	sbReturnPath [2]string // Каталог до входа через виртуальный tmp_mnt
	queries      [2]string // Поисковый промпт для каждой панели
	activePane   int
	shell        *AFMShellWindow
	config       Config

	// Выбор способа открытия файла по Enter.
	showSlashMenu bool
	slashQuery    string
	slashCursor   int
	showThemeMenu bool
	themeCursor   int
	showOpenModal bool
	openFilePath  string
	openChoice    int // 0 — системная ассоциация, 1 — редактор в VT

	// Modal State (me selector)
	showMeModal     bool
	showDocModal    bool
	docText         string
	docScroll       int
	docTitle        string
	meMethods       []string
	meQuery         string
	meCursor        int
	meScroll        int
	meEscapePending bool // Ожидаем продолжение Esc-последовательности Alt+H

	// Input Modal State (Touch / MkDir)
	renameActive     bool
	renameSource     string
	renameValue      []rune
	renameCursor     int
	showInputModal   bool
	inputTitle       string
	inputValue       string
	inputAction      func(string)
	statusMessage    string
	marked           map[string]bool // Полные пути отмеченных объектов
	showConfirmModal bool
	confirmTitle     string
	confirmLines     []string
	confirmAction    func()

	// Закладки каталогов хранятся между запусками AFM.
	bookmarks         []string
	showBookmarks     bool
	bookmarkCursor    int
	bookmarkQuery     string
	bookmarkSearching bool

	// Прогресс длительных операций (копирование/перемещение).
	showProgressModal bool
	progress          *operationProgress
}

func main() {
	dir := ""
	if len(os.Args) > 1 {
		dir = os.Args[1]
	}
	app := tview.NewApplication()
	afm := NewAFM(app, dir)
	app.SetRoot(afm, true)

	if err := app.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "afm error: %v\n", err)
		os.Exit(1)
	}
}
