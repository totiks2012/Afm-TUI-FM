package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gdamore/tcell/v2"
)

// operationProgress потокобезопасно хранит состояние длительной операции.
// Копирование идёт в отдельной горутине, а Draw читает снимок в главной.
type operationProgress struct {
	mu         sync.Mutex
	title      string
	current    string
	done       int64
	total      int64
	filesDone  int
	filesTotal int
	lastDraw   time.Time
	redraw     func()
	stopped    bool
	canceling  bool
	cancel     context.CancelFunc
}

func (p *operationProgress) addBytes(n int64) {
	if n <= 0 {
		return
	}
	p.mu.Lock()
	p.done += n
	p.mu.Unlock()
	p.maybeRedraw(false)
}

func (p *operationProgress) setFile(name string) {
	p.mu.Lock()
	p.current = name
	p.mu.Unlock()
	p.maybeRedraw(false)
}

func (p *operationProgress) setTotals(total int64, files int) {
	p.mu.Lock()
	p.total = total
	p.filesTotal = files
	p.mu.Unlock()
	p.maybeRedraw(true)
}

func (p *operationProgress) fileDone() {
	p.mu.Lock()
	p.filesDone++
	p.mu.Unlock()
	p.maybeRedraw(false)
}

func (p *operationProgress) bytesDone() int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.done
}

func (p *operationProgress) maybeRedraw(force bool) {
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return
	}
	if !force && time.Since(p.lastDraw) < 80*time.Millisecond {
		p.mu.Unlock()
		return
	}
	p.lastDraw = time.Now()
	fn := p.redraw
	p.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// requestCancel просит фоновую операцию остановиться.
func (p *operationProgress) requestCancel() {
	p.mu.Lock()
	p.canceling = true
	cancel := p.cancel
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	// Вызывающий уже находится в UI-цикле: tview перерисует экран после
	// возврата из обработчика. QueueUpdateDraw отсюда привёл бы к deadlock.
}

func (p *operationProgress) stop() {
	p.mu.Lock()
	p.stopped = true
	p.redraw = nil
	p.cancel = nil
	p.mu.Unlock()
}

func (p *operationProgress) snapshot() (title, current string, done, total int64, filesDone, filesTotal int, canceling bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.title, p.current, p.done, p.total, p.filesDone, p.filesTotal, p.canceling
}

type transferPair struct {
	src string
	dst string
}

// startTransferOperation запускает копирование или перемещение в фоне,
// показывая модальное окно с прогрессом.
func (a *AFM) startTransferOperation(title string, pairs []transferPair, move bool) {
	if len(pairs) == 0 {
		a.statusMessage = title + ": нечего обрабатывать"
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &operationProgress{
		title:  title,
		redraw: func() { a.app.QueueUpdateDraw(func() {}) },
		cancel: cancel,
	}
	a.progress = p
	a.showProgressModal = true
	a.statusMessage = ""

	go func() {
		defer cancel()
		sizes := make([]int64, len(pairs))
		var total int64
		for i, pair := range pairs {
			if ctx.Err() != nil {
				break
			}
			sizes[i], _ = totalSizeOfContext(ctx, []string{pair.src})
			total += sizes[i]
		}
		p.setTotals(total, len(pairs))

		done := make([]transferPair, 0, len(pairs))
		var firstErr error
		canceled := ctx.Err() != nil
		for i, pair := range pairs {
			if canceled {
				break
			}
			p.setFile(filepath.Base(pair.src))
			before := p.bytesDone()
			var err error
			if move {
				err = movePathContext(ctx, pair.src, pair.dst, p)
				// Rename не переносит байты через наблюдатель — учитываем размер сами.
				if err == nil && p.bytesDone() == before {
					p.addBytes(sizes[i])
				}
			} else {
				err = copyPathContext(ctx, pair.src, pair.dst, p)
			}
			if err != nil {
				if errors.Is(err, context.Canceled) || ctx.Err() != nil {
					canceled = true
					break
				}
				if firstErr == nil {
					firstErr = fmt.Errorf("%s: %w", filepath.Base(pair.src), err)
				}
				continue
			}
			done = append(done, pair)
			p.fileDone()
		}
		p.stop()

		a.app.QueueUpdateDraw(func() {
			a.showProgressModal = false
			a.progress = nil
			for _, pair := range done {
				delete(a.marked, filepath.Clean(pair.src))
			}
			a.refreshPanes()
			switch {
			case canceled:
				a.statusMessage = fmt.Sprintf("%s: отменено (готово %d/%d)", title, len(done), len(pairs))
			case firstErr != nil:
				a.statusMessage = fmt.Sprintf("%s: готово %d/%d; ошибка: %v", title, len(done), len(pairs), firstErr)
			default:
				a.statusMessage = fmt.Sprintf("%s: объектов %d", title, len(done))
			}
		})
	}()
}

func (a *AFM) drawProgressModal(screen tcell.Screen, x, y, w, h int) {
	p := a.progress
	if p == nil {
		return
	}
	title, current, done, total, filesDone, filesTotal, canceling := p.snapshot()

	mw := min(70, w-2)
	mh := 11
	if mh > h-2 {
		mh = h - 2
	}
	if mw < 12 || mh < 6 {
		return
	}
	mx, my := x+(w-mw)/2, y+(h-mh)/2
	bg := themeStyle().Background(themeColor("Black")).Foreground(themeColor("White"))
	for r := 0; r < mh; r++ {
		for c := 0; c < mw; c++ {
			screen.SetContent(mx+c, my+r, ' ', nil, bg)
		}
	}
	drawBox(screen, mx, my, mw, mh, themeColor("Yellow"), " "+title+" ")

	line := func(row int, text string, st tcell.Style) {
		for i, r := range []rune(text) {
			if i >= mw-4 {
				break
			}
			screen.SetContent(mx+2+i, my+row, r, nil, st)
		}
	}

	line(2, "Объект: "+current, themeStyle().Foreground(themeColor("Green")))
	percent := 0.0
	if total > 0 {
		percent = float64(done) / float64(total) * 100
		if percent > 100 {
			percent = 100
		}
	}
	line(4, fmt.Sprintf("%3.0f%% [%s]", percent, drawProgressBar(percent, max(4, mw-14))), bg)
	line(5, fmt.Sprintf("%s / %s", formatSize(done), formatSize(total)), bg.Foreground(themeColor("Aqua")))
	line(6, fmt.Sprintf("Объектов: %d / %d", filesDone, filesTotal), bg.Foreground(themeColor("DarkGray")))
	hint := "[Esc] Отмена"
	if canceling {
		hint = "Отмена…"
	}
	line(mh-2, hint, themeStyle().Foreground(themeColor("Yellow")))
}

func drawProgressBar(percent float64, width int) string {
	if width < 1 {
		width = 1
	}
	filled := int(percent / 100 * float64(width))
	if filled < 0 {
		filled = 0
	}
	if filled > width {
		filled = width
	}
	bar := strings.Repeat("=", filled)
	if filled < width {
		bar += ">" + strings.Repeat(" ", width-filled-1)
	}
	return bar
}

func formatSize(n int64) string {
	if n < 0 {
		n = 0
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%dB", n)
	}
	units := [...]string{"KiB", "MiB", "GiB", "TiB", "PiB"}
	v := float64(n)
	i := -1
	for v >= unit && i < len(units)-1 {
		v /= unit
		i++
	}
	if v < 10 {
		return fmt.Sprintf("%.1f%s", v, units[i])
	}
	return fmt.Sprintf("%.0f%s", v, units[i])
}
