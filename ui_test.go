package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func simRows(cells []tcell.SimCell, width, height int) []string {
	rows := make([]string, height)
	for y := 0; y < height; y++ {
		var b strings.Builder
		for x := 0; x < width; x++ {
			cell := cells[y*width+x]
			if len(cell.Runes) == 0 {
				b.WriteRune(' ')
				continue
			}
			b.WriteRune(cell.Runes[0])
		}
		rows[y] = b.String()
	}
	return rows
}

func newSimScreen(t *testing.T, width, height int) tcell.SimulationScreen {
	t.Helper()
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatalf("init simulation screen: %v", err)
	}
	screen.SetSize(width, height)
	return screen
}

func TestMeModalScrollsToCursor(t *testing.T) {
	screen := newSimScreen(t, 100, 30)
	defer screen.Fini()

	methods := make([]string, 40)
	for i := range methods {
		methods[i] = fmt.Sprintf("method-%02d", i)
	}
	a := &AFM{meMethods: methods, meCursor: 35}
	a.drawMeModal(screen, 0, 0, 100, 30)
	screen.Show()

	cells, w, h := screen.GetContents()
	text := strings.Join(simRows(cells, w, h), "\n")
	if !strings.Contains(text, "method-35") {
		t.Fatalf("cursor item is not visible:\n%s", text)
	}
	if strings.Contains(text, "method-00") {
		t.Fatalf("scroll did not move list:\n%s", text)
	}
	if !strings.Contains(text, "method-23") {
		t.Fatalf("first visible item is not expected:\n%s", text)
	}
}

func TestProgressModalShowsCancel(t *testing.T) {
	screen := newSimScreen(t, 80, 24)
	defer screen.Fini()

	a := &AFM{
		showProgressModal: true,
		progress: &operationProgress{
			title:      "Тест",
			current:    "file.bin",
			done:       5,
			total:      10,
			filesDone:  1,
			filesTotal: 2,
		},
	}
	a.drawProgressModal(screen, 0, 0, 80, 24)
	screen.Show()

	cells, w, h := screen.GetContents()
	text := strings.Join(simRows(cells, w, h), "\n")
	for _, want := range []string{"Тест", "file.bin", "50%", "5B / 10B", "[Esc] Отмена"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in progress modal:\n%s", want, text)
		}
	}
}
