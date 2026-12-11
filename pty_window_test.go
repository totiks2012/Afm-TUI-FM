package main

import (
	"image/color"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
	"github.com/gdamore/tcell/v2"
)

func TestConvertVTColorBoldBasicColorsAreBright(t *testing.T) {
	cases := []struct {
		name string
		in   color.Color
		bold bool
		want tcell.Color
	}{
		{"blue", ansi.Blue, false, vtANSI16[4]},
		{"bold blue", ansi.Blue, true, vtANSI16[12]},
		{"green", ansi.Green, false, vtANSI16[2]},
		{"bold green", ansi.Green, true, vtANSI16[10]},
		{"already bright blue", ansi.BrightBlue, true, vtANSI16[12]},
		{"indexed blue", ansi.IndexedColor(4), false, vtANSI16[4]},
	}
	for _, c := range cases {
		if got := convertVTColor(c.in, c.bold); got != c.want {
			t.Errorf("%s: convertVTColor = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestConvertVTColorKeepsTrueColor(t *testing.T) {
	in := ansi.RGBColor{R: 0x12, G: 0x34, B: 0x56}
	want := tcell.NewRGBColor(0x12, 0x34, 0x56)
	if got := convertVTColor(in, true); got != want {
		t.Fatalf("truecolor changed: got %v, want %v", got, want)
	}
}

func TestConvertStyleBoldBlueIsReadable(t *testing.T) {
	st := convertStyle(uv.Style{Fg: ansi.Blue, Attrs: uv.AttrBold})
	fg, _, _ := st.Decompose()
	if fg != vtANSI16[12] {
		t.Fatalf("bold blue foreground = %v, want %v", fg, vtANSI16[12])
	}
}

// Реальный путь bash-приглашения: SGR 01;34 (bold blue) должен дать
// читаемый ярко-синий цвет, а не тёмно-синий #000080.
func TestEmulatorBoldBluePromptBecomesBright(t *testing.T) {
	emu := vt.NewEmulator(40, 2)
	if _, err := emu.Write([]byte("\x1b[01;34m~/dev\x1b[0m $ ")); err != nil {
		t.Fatalf("write to emulator: %v", err)
	}
	cell := emu.CellAt(0, 0)
	if cell == nil {
		t.Fatal("no cell at 0,0")
	}
	fg, _, _ := convertStyle(cell.Style).Decompose()
	if fg != vtANSI16[12] {
		t.Fatalf("prompt foreground = %v, want %v", fg, vtANSI16[12])
	}
}
