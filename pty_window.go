package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
	"github.com/creack/pty"
	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"github.com/rivo/tview"
)

type AFMShellWindow struct {
	*tview.Box

	app         *tview.Application
	onExit      func(*AFMShellWindow)
	wantsRedraw func() bool

	emu  *vt.SafeEmulator
	ptmx *os.File
	cmd  *exec.Cmd

	mu     sync.Mutex
	closed bool

	lastW, lastH   int
	bracketedPaste bool
	escapeTail     string
	redrawDirty    atomic.Bool
	redrawQueued   atomic.Bool
	cellCache      map[image.Point]afmCachedCell
}

func NewAFMShellWindow(app *tview.Application, cmdStr string, dir string, shell string, onExit func(*AFMShellWindow), wantsRedraw func() bool) (*AFMShellWindow, error) {
	w := &AFMShellWindow{
		Box:         tview.NewBox(),
		app:         app,
		onExit:      onExit,
		wantsRedraw: wantsRedraw,
		emu:         vt.NewSafeEmulator(80, 24),
		cellCache:   make(map[image.Point]afmCachedCell),
	}

	w.emu.SetScrollbackSize(2000)
	// VT всегда рисуется на чёрном фоне; светлый foreground по умолчанию
	// нужен, чтобы обычный текст не зависел от темы внешнего терминала.
	w.emu.SetForegroundColor(color.RGBA{R: 0xD9, G: 0xD9, B: 0xD9, A: 0xFF})
	w.emu.SetBackgroundColor(color.Black)
	w.SetBorder(true).SetTitle(" PTY Shell ")

	if shell == "" {
		shell = "/bin/bash"
	}
	cmd := exec.Command(shell)
	if cmdStr != "" {
		cmd = exec.Command(shell, "-c", cmdStr)
	}
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")

	ptmx, err := pty.Start(cmd)
	if err != nil {
		return nil, fmt.Errorf("pty start error: %w", err)
	}
	w.cmd = cmd
	w.ptmx = ptmx

	// Ограничиваем частоту перерисовки: вывод PTY может приходить сотнями мелких порций.
	// Вход с клавиатуры при этом не блокируется очередью перерисовок.
	go func() {
		ticker := time.NewTicker(25 * time.Millisecond)
		defer ticker.Stop()
		for range ticker.C {
			w.mu.Lock()
			closed := w.closed
			w.mu.Unlock()
			if closed {
				return
			}
			// Не накапливаем очередь полных перерисовок, если UI занят.
			if w.redrawDirty.Load() && w.redrawQueued.CompareAndSwap(false, true) {
				w.app.QueueUpdateDraw(func() {
					w.redrawDirty.Store(false)
					w.redrawQueued.Store(false)
				})
			}
		}
	}()

	// Goroutine 1: PTY Output -> VT Emulator
	go func() {
		buf := make([]byte, 4096)
		for {
			n, rerr := ptmx.Read(buf)
			if n > 0 {
				w.mu.Lock()
				if !w.closed {
					_, _ = w.emu.Write(buf[:n])
					w.trackBracketedPaste(buf[:n])
				}
				w.mu.Unlock()
				w.notifyOutput()
			}
			if rerr != nil {
				return
			}
		}
	}()

	// Goroutine 2: VT Emulator Responses -> PTY Input
	go func() { _, _ = io.Copy(ptmx, w.emu) }()

	// Goroutine 3: Process Reaper
	go func() {
		_ = cmd.Wait()
		w.mu.Lock()
		alreadyClosed := w.closed
		w.closed = true
		w.mu.Unlock()

		if !alreadyClosed && onExit != nil {
			app.QueueUpdateDraw(func() {
				onExit(w)
			})
		}
	}()

	return w, nil
}

func (w *AFMShellWindow) InjectInput(text string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.closed && w.ptmx != nil {
		_, _ = w.ptmx.Write([]byte(text))
	}
}

// trackBracketedPaste отслеживает DECSET 2004 в потоке вывода PTY.
// Вызывается под w.mu.
func (w *AFMShellWindow) trackBracketedPaste(chunk []byte) {
	data := w.escapeTail + string(chunk)
	for i := 0; i < len(data); i++ {
		if strings.HasPrefix(data[i:], "\x1b[?2004h") {
			w.bracketedPaste = true
			i += len("\x1b[?2004h") - 1
		}
		if strings.HasPrefix(data[i:], "\x1b[?2004l") {
			w.bracketedPaste = false
			i += len("\x1b[?2004l") - 1
		}
	}
	if len(data) > 7 {
		w.escapeTail = data[len(data)-7:]
	} else {
		w.escapeTail = data
	}
}

// readTextClipboard читает именно текст, не URI-объект файла.
func readTextClipboard() (string, error) {
	commands := [][]string{
		{"xclip", "-selection", "clipboard", "-o", "-t", "UTF8_STRING"},
		{"xclip", "-selection", "clipboard", "-o"},
		{"xsel", "--clipboard", "--output"},
		{"wl-paste", "--no-newline", "--type", "text/plain"},
	}
	var last error
	for _, spec := range commands {
		if _, err := exec.LookPath(spec[0]); err != nil {
			continue
		}
		cmd := exec.Command(spec[0], spec[1:]...)
		out, err := cmd.Output()
		if err == nil {
			return string(out), nil
		}
		last = err
	}
	if last == nil {
		return "", fmt.Errorf("нет xclip, xsel или wl-paste")
	}
	return "", last
}

// InjectPaste посылает вставку одной записью, не имитируя нажатия клавиш.
func (w *AFMShellWindow) InjectPaste(text string) {
	// Не допускаем в PTY посторонние escape-последовательности bracketed paste.
	text = strings.ReplaceAll(text, "\x1b[201~", "")
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.ptmx == nil {
		return
	}
	if w.bracketedPaste {
		var b bytes.Buffer
		b.WriteString("\x1b[200~")
		b.WriteString(text)
		b.WriteString("\x1b[201~")
		_, _ = w.ptmx.Write(b.Bytes())
	} else {
		_, _ = w.ptmx.Write([]byte(text))
	}
}

func (w *AFMShellWindow) notifyOutput() {
	w.redrawDirty.Store(true)
}

func (w *AFMShellWindow) Close() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	w.mu.Unlock()

	if w.cmd != nil && w.cmd.Process != nil {
		_ = w.cmd.Process.Kill()
	}
	if w.ptmx != nil {
		_ = w.ptmx.Close()
	}
}

func (w *AFMShellWindow) Draw(screen tcell.Screen) {
	w.Box.DrawForSubclass(screen, w)

	x, y, width, height := w.GetInnerRect()
	if width <= 0 || height <= 0 {
		return
	}

	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}

	if width != w.lastW || height != w.lastH {
		w.lastW, w.lastH = width, height
		w.emu.Resize(width, height)
		// После изменения размеров все координаты и ячейки считаются новыми.
		clear(w.cellCache)
		if w.ptmx != nil {
			_ = pty.Setsize(w.ptmx, &pty.Winsize{Rows: uint16(height), Cols: uint16(width)})
		}
	}

	area := image.Rect(x, y, x+width, y+height)
	// Эмулятор обновляется блоками из PTY. В tcell отправляем только
	// изменившиеся ячейки, не перерисовывая весь экран посимвольно.
	w.emu.Draw(&afmUVAdapter{screen: screen, cache: w.cellCache}, area)

	if !w.emu.CursorHidden() {
		pos := w.emu.CursorPosition()
		cx, cy := x+pos.X, y+pos.Y
		if cx < x+width && cy < y+height {
			screen.ShowCursor(cx, cy)
		}
	} else {
		screen.HideCursor()
	}
	w.mu.Unlock()
}

func (w *AFMShellWindow) InputHandler() func(*tcell.EventKey, func(tview.Primitive)) {
	return w.WrapInputHandler(func(event *tcell.EventKey, setFocus func(tview.Primitive)) {
		w.mu.Lock()
		closed := w.closed
		w.mu.Unlock()
		if closed {
			return
		}

		// Alt+V читает системный CLIPBOARD и вставляет его в PTY одним блоком.
		// Bracketed paste включается только по запросу активного приложения.
		if event.Modifiers()&tcell.ModAlt != 0 && event.Key() == tcell.KeyRune {
			switch event.Rune() {
			case 'v', 'V':
				if value, err := readTextClipboard(); err == nil && value != "" {
					w.InjectPaste(value)
				}
				return
			case 'c', 'C':
				// В micro Ctrl+C копирует выделение. Для системного
				// буфера настрой в micro: set clipboard external.
				// В shell Ctrl+C по-прежнему прерывает процесс.
				_, _ = w.ptmx.Write([]byte{0x03})
				return
			}
		}

		b := translateKeyToBytes(event)
		if len(b) > 0 {
			_, _ = w.ptmx.Write(b)
		}
	})
}

type afmCachedCell struct {
	main  rune
	comb  string
	style tcell.Style
}

type afmUVAdapter struct {
	screen tcell.Screen
	cache  map[image.Point]afmCachedCell
}

func (a *afmUVAdapter) Bounds() uv.Rectangle {
	w, h := a.screen.Size()
	return image.Rect(0, 0, w, h)
}

func (a *afmUVAdapter) CellAt(x, y int) *uv.Cell { return nil }

func (a *afmUVAdapter) SetCell(x, y int, c *uv.Cell) {
	if c == nil {
		return
	}
	mainc := ' '
	var comb []rune
	if rs := []rune(c.Content); len(rs) > 0 {
		mainc = rs[0]
		comb = rs[1:]
	}
	style := convertStyle(c.Style)
	pos := image.Pt(x, y)
	next := afmCachedCell{main: mainc, comb: string(comb), style: style}
	if prev, ok := a.cache[pos]; ok && prev == next {
		return
	}
	a.cache[pos] = next
	a.screen.SetContent(x, y, mainc, comb, style)
}

func (a *afmUVAdapter) WidthMethod() uv.WidthMethod { return afmWidthMethod{} }

type afmWidthMethod struct{}

func (afmWidthMethod) StringWidth(s string) int { return runewidth.StringWidth(s) }

// vtANSI16 — читаемая палитра базовых ANSI-цветов для встроенного VT.
// Стандартные тёмно-синий (#000080) и тёмно-зелёный (#008000) почти не
// видны на чёрном фоне, а приглашение bash использует именно bold green
// и bold blue. Палитра Tango сохраняет привычные оттенки, но даёт контраст.
var vtANSI16 = [16]tcell.Color{
	tcell.NewRGBColor(0x00, 0x00, 0x00), // black
	tcell.NewRGBColor(0xCC, 0x55, 0x55), // red
	tcell.NewRGBColor(0x4E, 0x9A, 0x06), // green
	tcell.NewRGBColor(0xC4, 0xA0, 0x00), // yellow
	tcell.NewRGBColor(0x4A, 0x7D, 0xBF), // blue (светлее)
	tcell.NewRGBColor(0x75, 0x50, 0x7B), // magenta
	tcell.NewRGBColor(0x06, 0x98, 0x9A), // cyan
	tcell.NewRGBColor(0xD3, 0xD7, 0xCF), // white
	tcell.NewRGBColor(0x55, 0x57, 0x53), // bright black
	tcell.NewRGBColor(0xEF, 0x29, 0x29), // bright red
	tcell.NewRGBColor(0x8A, 0xE2, 0x34), // bright green
	tcell.NewRGBColor(0xFC, 0xE9, 0x4F), // bright yellow
	tcell.NewRGBColor(0xA6, 0xC8, 0xF0), // bright blue (светлее для читаемости)
	tcell.NewRGBColor(0xAD, 0x7F, 0xA8), // bright magenta
	tcell.NewRGBColor(0x34, 0xE2, 0xE2), // bright cyan
	tcell.NewRGBColor(0xEE, 0xEE, 0xEC), // bright white
}

// convertVTColor переводит цвет эмулятора в tcell. Для базовых ANSI-цветов
// используется читаемая палитра; bold-цвета 0–7 рендерятся яркими (8–15),
// как в обычных терминалах. Это и делает приглашение shell читаемым.
func convertVTColor(c color.Color, bold bool) tcell.Color {
	idx := -1
	switch v := c.(type) {
	case ansi.BasicColor:
		idx = int(v)
	case ansi.IndexedColor:
		idx = int(v)
	}
	if idx >= 0 && idx < 16 {
		if bold && idx < 8 {
			idx += 8
		}
		return vtANSI16[idx]
	}
	r, g, b, _ := c.RGBA()
	return tcell.NewRGBColor(int32(r>>8), int32(g>>8), int32(b>>8))
}

func convertStyle(s uv.Style) tcell.Style {
	st := tcell.StyleDefault
	bold := s.Attrs&uv.AttrBold != 0
	if s.Fg != nil {
		st = st.Foreground(convertVTColor(s.Fg, bold))
	}
	if s.Bg != nil {
		st = st.Background(convertVTColor(s.Bg, false))
	}
	if bold {
		st = st.Bold(true)
	}
	if s.Attrs&uv.AttrReverse != 0 {
		st = st.Reverse(true)
	}
	if s.Attrs&uv.AttrItalic != 0 {
		st = st.Italic(true)
	}
	return st
}

func translateKeyToBytes(e *tcell.EventKey) []byte {
	switch e.Key() {
	case tcell.KeyRune:
		b := make([]byte, 0, 4)
		if e.Modifiers()&tcell.ModAlt != 0 {
			b = append(b, 0x1b)
		}
		return utf8.AppendRune(b, e.Rune())
	case tcell.KeyEnter:
		return []byte{'\r'}
	case tcell.KeyTab:
		return []byte{'\t'}
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		return []byte{0x7f}
	case tcell.KeyEscape:
		return []byte{0x1b}
	case tcell.KeyPgUp:
		return []byte("\x1b[5~")
	case tcell.KeyPgDn:
		return []byte("\x1b[6~")
	case tcell.KeyHome:
		return []byte("\x1b[H")
	case tcell.KeyEnd:
		return []byte("\x1b[F")
	case tcell.KeyDelete:
		return []byte("\x1b[3~")
	case tcell.KeyInsert:
		return []byte("\x1b[2~")
	case tcell.KeyUp:
		return []byte("\x1b[A")
	case tcell.KeyDown:
		return []byte("\x1b[B")
	case tcell.KeyRight:
		return []byte("\x1b[C")
	case tcell.KeyLeft:
		return []byte("\x1b[D")
	}
	if e.Key() >= tcell.KeyCtrlA && e.Key() <= tcell.KeyCtrlZ {
		return []byte{byte(e.Key() - tcell.KeyCtrlA + 1)}
	}
	return nil
}
