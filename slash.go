package main

import (
	"fmt"
	"github.com/gdamore/tcell/v2"
	"strings"
)

var slashItems = []struct{ key, title string }{{"h", "Справка по клавишам"}, {"t", "Цветовые темы"}, {"r", "Переименовать объект"}}

func (a *AFM) slashMatches() []int {
	var result []int
	q := strings.ToLower(a.slashQuery)
	for i, item := range slashItems {
		if strings.Contains(item.key, q) || strings.Contains(strings.ToLower(item.title), q) {
			result = append(result, i)
		}
	}
	return result
}
func (a *AFM) drawSlashMenu(screen tcell.Screen, x, y, w, h int) {
	mw := min(54, w)
	mh := min(8, h)
	if mw < 10 || mh < 5 {
		return
	}
	mx, my := x+(w-mw)/2, y+(h-mh)/2
	bg := tcell.StyleDefault.Background(themeColor("Black")).Foreground(themeColor("White"))
	for r := 0; r < mh; r++ {
		for c := 0; c < mw; c++ {
			screen.SetContent(mx+c, my+r, ' ', nil, bg)
		}
	}
	drawBox(screen, mx, my, mw, mh, themeColor("Yellow"), " /  Команды AFM ")
	drawThemeText(screen, mx+2, my+1, mw-4, "/"+a.slashQuery+"_", bg.Foreground(themeColor("Green")))
	matches := a.slashMatches()
	for i, idx := range matches {
		if i >= mh-4 {
			break
		}
		st := bg
		if i == a.slashCursor {
			st = st.Background(themeColor("White")).Foreground(themeColor("Black"))
		}
		drawThemeText(screen, mx+2, my+2+i, mw-4, fmt.Sprintf("/%s  %s", slashItems[idx].key, slashItems[idx].title), st)
	}
	drawThemeText(screen, mx+2, my+mh-2, mw-4, "[Enter] Выбрать  [Esc] Закрыть", bg.Foreground(themeColor("Yellow")))
}
func drawThemeText(screen tcell.Screen, x, y, width int, s string, st tcell.Style) {
	for i, r := range []rune(s) {
		if i >= width {
			break
		}
		screen.SetContent(x+i, y, r, nil, st)
	}
}
func (a *AFM) handleSlashInput(e *tcell.EventKey) {
	matches := a.slashMatches()
	switch e.Key() {
	case tcell.KeyEscape:
		a.showSlashMenu = false
	case tcell.KeyUp:
		if a.slashCursor > 0 {
			a.slashCursor--
		}
	case tcell.KeyDown:
		if a.slashCursor < len(matches)-1 {
			a.slashCursor++
		}
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		r := []rune(a.slashQuery)
		if len(r) > 0 {
			a.slashQuery = string(r[:len(r)-1])
			a.slashCursor = 0
		}
	case tcell.KeyRune:
		if e.Modifiers()&tcell.ModAlt == 0 && e.Modifiers()&tcell.ModCtrl == 0 {
			a.slashQuery += string(e.Rune())
			a.slashCursor = 0
		}
	case tcell.KeyEnter:
		if len(matches) == 0 {
			return
		}
		idx := matches[min(a.slashCursor, len(matches)-1)]
		a.showSlashMenu = false
		if slashItems[idx].key == "h" {
			a.docTitle = "Справка AFM"
			a.docText = afmHelpText
			a.docScroll = 0
			a.showDocModal = true
		} else if slashItems[idx].key == "r" {
			a.startRename()
		} else {
			a.themeCursor = 0
			a.showThemeMenu = true
		}
	}
}
func (a *AFM) drawThemeMenu(screen tcell.Screen, x, y, w, h int) {
	names := themeNames()
	mw := min(58, w)
	mh := min(max(7, len(names)+4), min(20, h))
	if mw < 10 || mh < 5 {
		return
	}
	mx, my := x+(w-mw)/2, y+(h-mh)/2
	bg := tcell.StyleDefault.Background(themeColor("Black")).Foreground(themeColor("White"))
	for r := 0; r < mh; r++ {
		for c := 0; c < mw; c++ {
			screen.SetContent(mx+c, my+r, ' ', nil, bg)
		}
	}
	drawBox(screen, mx, my, mw, mh, themeColor("Aqua"), " Цветовые темы ")
	start := max(0, a.themeCursor-(mh-4)+1)
	for i := 0; i < mh-3 && start+i < len(names); i++ {
		idx := start + i
		st := bg
		if idx == a.themeCursor {
			st = st.Background(themeColor("White")).Foreground(themeColor("Black"))
		}
		prefix := "  "
		if names[idx] == activeTheme {
			prefix = "* "
		}
		drawThemeText(screen, mx+2, my+1+i, mw-4, prefix+names[idx], st)
	}
	drawThemeText(screen, mx+2, my+mh-2, mw-4, "[Enter] Применить  [Esc] Назад", bg.Foreground(themeColor("Yellow")))
}
func (a *AFM) handleThemeInput(e *tcell.EventKey) {
	names := themeNames()
	switch e.Key() {
	case tcell.KeyEscape:
		a.showThemeMenu = false
	case tcell.KeyUp:
		if a.themeCursor > 0 {
			a.themeCursor--
		}
	case tcell.KeyDown:
		if a.themeCursor < len(names)-1 {
			a.themeCursor++
		}
	case tcell.KeyEnter:
		if len(names) == 0 {
			return
		}
		name := names[min(a.themeCursor, len(names)-1)]
		if err := applyTheme(name); err != nil {
			a.statusMessage = "Тема: " + err.Error()
		} else {
			a.statusMessage = "Тема: " + name
			if err := saveTheme(name); err != nil {
				a.statusMessage += " (не сохранена: " + err.Error() + ")"
			}
			a.showThemeMenu = false
		}
	}
}

const afmHelpText = `AFM — горячие клавиши

Tab          Переключить активную панель
Стрелки      Навигация, вход и выход из каталогов
Home/End     Первый / последний объект
PgUp/PgDn    На страницу вверх / вниз
Enter        Открыть каталог или файл
Backspace    Стереть фильтр; при пустом фильтре — выше
Буквы        Инкрементальный фильтр активной панели
Insert       Отметить объект и перейти ниже
Alt+9        Дублёр Insert
Alt+1/t      Терминал VT
Alt+0        Выйти из VT / AFM
Alt+2        Методы me (Alt+H — справка метода)
Alt+3        Создать файл
Alt+4        Скопировать путь в CLIPBOARD и PRIMARY
Alt+5        Копировать отмеченные объекты (Esc — отмена)
Alt+6        Переместить / переименовать (Esc — отмена)
Alt+7        Создать каталог
Alt+8        Удалить с подтверждением
Alt+C        Скопировать файлы в буфер (URI)
Alt+V        Вставить файлы из буфера в активную панель
Alt+B        Добавить закладку
Ctrl+B       Список закладок
/            Справка (/h), темы (/t), переименование (/r)

В селекторе методов: буквы — фильтр, Alt+H — справка, Esc — выход.
В списке тем Enter применяет выбранную тему.
Тема Classic встроена и доступна без файлов конфигурации.`
