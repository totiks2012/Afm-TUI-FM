package main

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

func (a *AFM) drawConfirmModal(screen tcell.Screen, x, y, w, h int) {
	mw := 58
	if w < mw {
		mw = w
	}
	mh := 10
	if h < mh {
		mh = h
	}
	mx, my := x+(w-mw)/2, y+(h-mh)/2
	bg := themeStyle().Background(themeColor("Black")).Foreground(themeColor("White"))
	for row := 0; row < mh; row++ {
		for col := 0; col < mw; col++ {
			screen.SetContent(mx+col, my+row, ' ', nil, bg)
		}
	}
	drawBox(screen, mx, my, mw, mh, themeColor("Red"), " "+a.confirmTitle+" ")
	line := 1
	for _, item := range a.confirmLines {
		if line >= mh-2 {
			break
		}
		runes := []rune(item)
		for i := 0; i < mw-4 && i < len(runes); i++ {
			screen.SetContent(mx+2+i, my+line, runes[i], nil, themeStyle().Foreground(themeColor("White")))
		}
		line++
	}
	hint := "[Enter] Удалить   [Esc] Отмена"
	for i, r := range []rune(hint) {
		if i < mw-4 {
			screen.SetContent(mx+2+i, my+mh-2, r, nil, themeStyle().Foreground(themeColor("Yellow")).Bold(true))
		}
	}
}

func (a *AFM) drawInputModal(screen tcell.Screen, x, y, w, h int) {
	mw, mh := 50, 7
	mx, my := x+(w-mw)/2, y+(h-mh)/2

	bgSt := themeStyle().Background(themeColor("Black")).Foreground(themeColor("White"))
	for r := 0; r < mh; r++ {
		for c := 0; c < mw; c++ {
			screen.SetContent(mx+c, my+r, ' ', nil, bgSt)
		}
	}

	drawBox(screen, mx, my, mw, mh, themeColor("Green"), " "+a.inputTitle+" ")

	valStr := fmt.Sprintf("Имя: %s_", a.inputValue)
	for i, r := range []rune(valStr) {
		if i < mw-4 {
			screen.SetContent(mx+2+i, my+2, r, nil, themeStyle().Foreground(themeColor("Yellow")))
		}
	}

	hint := "[Enter] Подтвердить  [Esc] Отмена"
	for i, r := range []rune(hint) {
		if i < mw-4 {
			screen.SetContent(mx+2+i, my+4, r, nil, themeStyle().Foreground(themeColor("DarkGray")))
		}
	}
}

func (a *AFM) drawMeModal(screen tcell.Screen, x, y, w, h int) {
	mw, mh := 60, 18
	mx, my := x+(w-mw)/2, y+(h-mh)/2

	bgSt := themeStyle().Background(themeColor("Black")).Foreground(themeColor("White"))
	for r := 0; r < mh; r++ {
		for c := 0; c < mw; c++ {
			screen.SetContent(mx+c, my+r, ' ', nil, bgSt)
		}
	}

	drawBox(screen, mx, my, mw, mh, themeColor("Yellow"), " Селектор методов [me] ")

	qStr := fmt.Sprintf("QUERY> %s_", a.meQuery)
	for i, r := range []rune(qStr) {
		screen.SetContent(mx+2+i, my+1, r, nil, themeStyle().Foreground(themeColor("Green")))
	}

	filtered := a.getFilteredMe()
	visible := max(1, mh-5)
	if a.meCursor < 0 {
		a.meCursor = 0
	}
	if len(filtered) == 0 {
		a.meCursor = 0
		a.meScroll = 0
	} else {
		if a.meCursor >= len(filtered) {
			a.meCursor = len(filtered) - 1
		}
		maxScroll := max(0, len(filtered)-visible)
		if a.meScroll > maxScroll {
			a.meScroll = maxScroll
		}
		if a.meScroll < 0 {
			a.meScroll = 0
		}
		// Держим курсор внутри видимой области, прокручивая список.
		if a.meCursor < a.meScroll {
			a.meScroll = a.meCursor
		}
		if a.meCursor >= a.meScroll+visible {
			a.meScroll = a.meCursor - visible + 1
		}
	}
	for i := 0; i < visible; i++ {
		idx := a.meScroll + i
		if idx >= len(filtered) {
			break
		}
		st := themeStyle()
		if idx == a.meCursor {
			st = st.Background(themeColor("Yellow")).Foreground(themeColor("Black"))
		}
		item := filtered[idx]
		for c, r := range item {
			if c < mw-4 {
				screen.SetContent(mx+2+c, my+3+i, r, nil, st)
			}
		}
	}

	hint := "[Alt+h] Справка (me -m)  [Enter] Вставить в VT  [Esc] Выход"
	for i, r := range []rune(hint) {
		if i < mw-4 {
			screen.SetContent(mx+2+i, my+mh-2, r, nil, themeStyle().Foreground(themeColor("DarkGray")))
		}
	}
}

// docModalSize использует почти всю доступную область экрана.
func docModalSize(w, h int) (int, int) {
	return min(w, max(5, w-2)), min(h, max(5, h-2))
}

// docWrappedLines переносит длинные строки, не обрезая описание метода.
func (a *AFM) docWrappedLines(width int) []string {
	if width < 1 {
		width = 1
	}
	text := strings.ReplaceAll(a.docText, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "")
	var result []string
	for _, line := range strings.Split(text, "\n") {
		if line == "" {
			result = append(result, "")
			continue
		}
		var cur []rune
		curW := 0
		for _, r := range line {
			w := runewidth.RuneWidth(r)
			if w < 0 {
				w = 0
			}
			if curW > 0 && curW+w > width {
				result = append(result, string(cur))
				cur = cur[:0]
				curW = 0
			}
			cur = append(cur, r)
			curW += w
		}
		result = append(result, string(cur))
	}
	return result
}

func (a *AFM) drawDocModal(screen tcell.Screen, x, y, w, h int) {
	mw, mh := docModalSize(w, h)
	if mw < 5 || mh < 5 {
		return
	}
	mx, my := x+(w-mw)/2, y+(h-mh)/2
	bg := themeStyle().Background(themeColor("Black")).Foreground(themeColor("White"))
	for r := 0; r < mh; r++ {
		for c := 0; c < mw; c++ {
			screen.SetContent(mx+c, my+r, ' ', nil, bg)
		}
	}
	drawBox(screen, mx, my, mw, mh, themeColor("DarkCyan"), " "+a.docTitle+" ")
	lines := a.docWrappedLines(mw - 4)
	visible := max(1, mh-4)
	maxScroll := max(0, len(lines)-visible)
	if a.docScroll > maxScroll {
		a.docScroll = maxScroll
	}
	for i := 0; i < visible && a.docScroll+i < len(lines); i++ {
		for col, r := range []rune(lines[a.docScroll+i]) {
			if col >= mw-4 {
				break
			}
			screen.SetContent(mx+2+col, my+2+i, r, nil, bg)
		}
	}
	hint := fmt.Sprintf("[↑/↓ PgUp/PgDn] Прокрутка  [Esc] Назад  %d/%d", a.docScroll+1, len(lines))
	for i, r := range []rune(hint) {
		if i >= mw-4 {
			break
		}
		screen.SetContent(mx+2+i, my+mh-2, r, nil, themeStyle().Foreground(themeColor("Yellow")))
	}
}

func (a *AFM) getFilteredMe() []string {
	if a.meQuery == "" {
		return a.meMethods
	}
	var out []string
	lq := strings.ToLower(a.meQuery)
	for _, m := range a.meMethods {
		if strings.Contains(strings.ToLower(m), lq) {
			out = append(out, m)
		}
	}
	return out
}

// drawOpenModal предлагает системное приложение либо редактор из afm.conf внутри VT.
func (a *AFM) drawOpenModal(screen tcell.Screen, x, y, w, h int) {
	mw, mh := 62, 9
	if mw > w {
		mw = w
	}
	if mh > h {
		mh = h
	}
	if mw < 4 || mh < 5 {
		return
	}
	mx, my := x+(w-mw)/2, y+(h-mh)/2
	bg := themeStyle().Background(themeColor("Black")).Foreground(themeColor("White"))
	for row := 0; row < mh; row++ {
		for col := 0; col < mw; col++ {
			screen.SetContent(mx+col, my+row, ' ', nil, bg)
		}
	}
	drawBox(screen, mx, my, mw, mh, themeColor("Green"), " Открыть файл ")
	write := func(row int, msg string, style tcell.Style) {
		if row >= mh-1 {
			return
		}
		for i, r := range []rune(msg) {
			if i >= mw-4 {
				break
			}
			screen.SetContent(mx+2+i, my+row, r, nil, style)
		}
	}
	write(1, filepath.Base(a.openFilePath), bg)
	openName := commandName(a.config.Open)
	editorName := commandName(a.config.Editor)
	choices := []string{
		fmt.Sprintf("Системное приложение (%s)", openName),
		fmt.Sprintf("%s (встроенный VT)", editorName),
	}
	for i, choice := range choices {
		style := bg
		prefix := "  "
		if a.openChoice == i {
			style = themeStyle().Background(themeColor("DarkBlue")).Foreground(themeColor("Yellow")).Bold(true)
			prefix = "> "
		}
		write(3+i, prefix+choice, style)
	}
	write(mh-2, "↑/↓ — выбор   Enter — открыть   Esc — отмена", themeStyle().Foreground(themeColor("Yellow")))
}

func (a *AFM) handleOpenInput(event *tcell.EventKey) {
	switch event.Key() {
	case tcell.KeyEscape:
		a.showOpenModal = false
		a.openFilePath = ""
	case tcell.KeyUp, tcell.KeyDown, tcell.KeyTab:
		a.openChoice = 1 - a.openChoice
	case tcell.KeyEnter:
		path, choice := a.openFilePath, a.openChoice
		a.showOpenModal = false
		a.openFilePath = ""
		openName := commandName(a.config.Open)
		if choice == 0 {
			args, err := splitArgs(a.config.Open)
			if err != nil {
				a.statusMessage = "afm.conf: open: " + err.Error()
				return
			}
			if _, err := exec.LookPath(args[0]); err != nil {
				a.statusMessage = openName + " не найден в PATH"
				return
			}
			cmd := exec.Command(args[0], append(args[1:], path)...)
			if err := cmd.Start(); err != nil {
				a.statusMessage = "Ошибка открытия: " + err.Error()
				return
			}
			go func() { _ = cmd.Wait() }()
			return
		}
		editorName := commandName(a.config.Editor)
		editorArgs, err := splitArgs(a.config.Editor)
		if err != nil {
			a.statusMessage = "afm.conf: editor: " + err.Error()
			return
		}
		if _, err := exec.LookPath(editorArgs[0]); err != nil {
			a.statusMessage = editorName + ": редактор не найден в PATH"
			return
		}
		sh := a.OpenTerminal("")
		if sh == nil {
			a.statusMessage = editorName + ": не удалось открыть VT"
			return
		}
		go func() {
			time.Sleep(100 * time.Millisecond)
			sh.InjectInput(a.config.Editor + " " + shellQuote(path) + "\n")
		}()
	}
}

func (a *AFM) handleConfirmKeys(event *tcell.EventKey) {
	switch event.Key() {
	case tcell.KeyEscape:
		a.showConfirmModal = false
		a.confirmAction = nil
		a.statusMessage = "Удаление отменено"
	case tcell.KeyEnter:
		action := a.confirmAction
		a.showConfirmModal = false
		a.confirmAction = nil
		if action != nil {
			action()
		}
	}
}

func (a *AFM) handleInputModalKeys(event *tcell.EventKey) {
	switch event.Key() {
	case tcell.KeyEscape:
		a.showInputModal = false
	case tcell.KeyEnter:
		if a.inputAction != nil {
			a.inputAction(strings.TrimSpace(a.inputValue))
		}
		a.showInputModal = false
		a.queries[0] = ""
		a.queries[1] = ""
		a.reloadPane(0)
		a.reloadPane(1)
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if len(a.inputValue) > 0 {
			a.inputValue = a.inputValue[:len(a.inputValue)-1]
		}
	case tcell.KeyRune:
		a.inputValue += string(event.Rune())
	}
}

var ansiEscapeRE = regexp.MustCompile(`\[[0-?]*[ -/]*[@-~]`)

func (a *AFM) showDocForMethod(methodName string) {
	// Сначала показываем окно, затем читаем справку без блокировки интерфейса.
	a.docTitle = "Справка метода: " + methodName
	a.docText = "Загрузка справки: me -m " + methodName + " ..."
	a.docScroll = 0
	a.showDocModal = true

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "me", "-m", methodName).CombinedOutput()
		doc := ansiEscapeRE.ReplaceAllString(string(out), "")
		if ctx.Err() == context.DeadlineExceeded {
			doc += "\nПревышено время ожидания справки (8 секунд)."
		} else if err != nil {
			doc += "\nОшибка вызова me -m: " + err.Error()
		}
		if strings.TrimSpace(doc) == "" {
			doc = "Справка для метода " + methodName + " отсутствует."
		}
		a.app.QueueUpdateDraw(func() {
			// Не перезаписываем справку, если пользователь уже вышел из окна.
			if a.showDocModal && a.docTitle == "Справка метода: "+methodName {
				a.docText = doc
				a.docScroll = 0
			}
		})
	}()
}

func (a *AFM) handleDocInput(event *tcell.EventKey) {
	_, _, w, h := a.GetInnerRect()
	mw, mh := docModalSize(w, h)
	lines := a.docWrappedLines(max(1, mw-4))
	visible := max(1, mh-4)
	maxScroll := max(0, len(lines)-visible)
	switch event.Key() {
	case tcell.KeyEscape:
		a.showDocModal = false
	case tcell.KeyUp:
		a.docScroll = max(0, a.docScroll-1)
	case tcell.KeyDown:
		a.docScroll = min(maxScroll, a.docScroll+1)
	case tcell.KeyPgUp:
		a.docScroll = max(0, a.docScroll-visible)
	case tcell.KeyPgDn:
		a.docScroll = min(maxScroll, a.docScroll+visible)
	case tcell.KeyHome:
		a.docScroll = 0
	case tcell.KeyEnd:
		a.docScroll = maxScroll
	}
}

func (a *AFM) handleMeInput(event *tcell.EventKey) {
	filtered := a.getFilteredMe()
	modAlt := event.Modifiers()&tcell.ModAlt != 0
	isH := event.Key() == tcell.KeyRune && (event.Rune() == 'h' || event.Rune() == 'H' || event.Rune() == 'р' || event.Rune() == 'Р')

	// Некоторые терминалы присылают Alt+H двумя событиями: Esc и h.
	// Даём короткое время на вторую часть, не закрывая селектор сразу.
	if a.meEscapePending {
		a.meEscapePending = false
		if isH {
			if a.meCursor >= 0 && a.meCursor < len(filtered) {
				a.showDocForMethod(filtered[a.meCursor])
			}
			return
		}
		// Если после Esc пришла другая клавиша, считаем Esc обычным выходом.
		a.showMeModal = false
		return
	}
	if modAlt && isH {
		if a.meCursor >= 0 && a.meCursor < len(filtered) {
			a.showDocForMethod(filtered[a.meCursor])
		}
		return
	}

	switch event.Key() {
	case tcell.KeyEscape:
		a.meEscapePending = true
		time.AfterFunc(120*time.Millisecond, func() {
			a.app.QueueUpdateDraw(func() {
				if a.meEscapePending {
					a.meEscapePending = false
					a.showMeModal = false
				}
			})
		})
	case tcell.KeyUp:
		if a.meCursor > 0 {
			a.meCursor--
		}
	case tcell.KeyDown:
		if a.meCursor < len(filtered)-1 {
			a.meCursor++
		}
	case tcell.KeyHome:
		a.meCursor = 0
	case tcell.KeyEnd:
		a.meCursor = max(0, len(filtered)-1)
	case tcell.KeyEnter:
		if a.meCursor >= 0 && a.meCursor < len(filtered) {
			selectedMethod := filtered[a.meCursor]
			a.showMeModal = false
			a.launchSelectedMethod(selectedMethod)
		}
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if len(a.meQuery) > 0 {
			a.meQuery = a.meQuery[:len(a.meQuery)-1]
			a.meCursor = 0
			a.meScroll = 0
		}
	case tcell.KeyRune:
		if !modAlt {
			a.meQuery += string(event.Rune())
			a.meCursor = 0
			a.meScroll = 0
		}
	}
}

func drawBox(screen tcell.Screen, x, y, w, h int, col tcell.Color, title string) {
	style := themeStyle().Foreground(col)
	screen.SetContent(x, y, '┌', nil, style)
	screen.SetContent(x+w-1, y, '┐', nil, style)
	screen.SetContent(x, y+h-1, '└', nil, style)
	screen.SetContent(x+w-1, y+h-1, '┘', nil, style)
	for i := 1; i < w-1; i++ {
		screen.SetContent(x+i, y, '─', nil, style)
		screen.SetContent(x+i, y+h-1, '─', nil, style)
	}
	for i := 1; i < h-1; i++ {
		screen.SetContent(x, y+i, '│', nil, style)
		screen.SetContent(x+w-1, y+i, '│', nil, style)
	}
	for i, r := range []rune(title) {
		screen.SetContent(x+2+i, y, r, nil, style.Bold(true))
	}
}
