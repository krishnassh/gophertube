package cli

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestSixelPictureFitsItsBlock(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 120, 90))
	for x := 0; x < 120; x++ {
		for y := 0; y < 90; y++ {
			img.Set(x, y, color.RGBA{uint8(x * 2), uint8(y * 2), 128, 255})
		}
	}
	path := filepath.Join(t.TempDir(), "p.png")
	f, _ := os.Create(path)
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	f.Close()

	pic, err := sixelPicture(path, 40, 12, 10, 20)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(pic, "\n")
	// 4:3 picture in 400x240 pixels: 320x240, so 32 cells by 12 rows.
	if len(lines) != 12 {
		t.Fatalf("%d rows, want 12", len(lines))
	}
	for i, l := range lines {
		if w := lipgloss.Width(l); w != 32 {
			t.Errorf("row %d is %d cells wide, want 32", i, w)
		}
	}
	if !strings.Contains(lines[11], "\x1bP") || strings.Contains(strings.Join(lines[:11], ""), "\x1b") {
		t.Error("the picture should be carried by the last row only")
	}
}

func TestSixelEnv(t *testing.T) {
	tests := []struct {
		name, term, termProgram, konsoleVersion string
		want                                    bool
	}{
		{"foot", "foot", "", "", true},
		{"foot-extra", "foot-extra", "", "", true},
		{"mlterm", "mlterm", "", "", true},
		{"WezTerm", "xterm-256color", "WezTerm", "", true},
		{"Konsole 24.02", "xterm-256color", "", "240200", true},
		{"Konsole 25.12", "xterm-256color", "", "251203", true},
		{"Konsole 24.01", "xterm-256color", "", "240100", false},
		{"Konsole invalid", "xterm-256color", "", "dev", false},
		{"other terminal", "xterm-256color", "", "", false},
		{"other TERM_PROGRAM", "xterm-256color", "iTerm.app", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sixelEnv(tt.term, tt.termProgram, tt.konsoleVersion); got != tt.want {
				t.Errorf("sixelEnv(%q, %q, %q) = %v, want %v", tt.term, tt.termProgram, tt.konsoleVersion, got, tt.want)
			}
		})
	}
}
