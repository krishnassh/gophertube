package cli

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"strconv"
	"strings"

	"github.com/mattn/go-sixel"
	"golang.org/x/image/draw"
)

// sixelTerminal reports whether the terminal can show real pictures, and the
// size in pixels of one of its character cells. Pictures are drawn only where
// that is known to work: not through tmux, which would swallow them.
func sixelTerminal() (cellW, cellH int, ok bool) {
	if os.Getenv("TMUX") != "" || os.Getenv("GOPHERTUBE_NO_SIXEL") != "" {
		return 0, 0, false
	}
	if !sixelEnv(os.Getenv("TERM"), os.Getenv("TERM_PROGRAM"), os.Getenv("KONSOLE_VERSION")) {
		return 0, 0, false
	}
	return cellSize(os.Stdout)
}

// sixelEnv reports whether the terminal is known to draw sixel pictures.
// Konsole sets KONSOLE_VERSION to a release number like 240200 for 24.02,
// the first release with sixel support.
func sixelEnv(term, termProgram, konsoleVersion string) bool {
	if strings.HasPrefix(term, "foot") || strings.HasPrefix(term, "mlterm") || termProgram == "WezTerm" {
		return true
	}
	kv, err := strconv.Atoi(konsoleVersion)
	return err == nil && kv >= 240200
}

// sixelPicture draws the image at path as a picture that fits in cols by rows
// of cells. It returns rows lines of blank cells; the last carries the escape
// codes that paint the picture over them, so the picture stays where the lines
// are and is painted again whenever they are.
func sixelPicture(path string, cols, rows, cellW, cellH int) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		return "", err
	}
	// The largest picture of the image's shape that fits, in whole cells.
	maxW, maxH := cols*cellW, rows*cellH
	b := src.Bounds()
	w, h := maxW, maxW*b.Dy()/b.Dx()
	if h > maxH {
		w, h = maxH*b.Dx()/b.Dy(), maxH
	}
	h -= h % 6 // sixel paints six pixel rows at a time
	if w < cellW || h < cellH {
		return "", fmt.Errorf("no room for a picture")
	}
	usedCols, usedRows := (w+cellW-1)/cellW, (h+cellH-1)/cellH

	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)

	var buf bytes.Buffer
	enc := sixel.NewEncoder(&buf)
	enc.Dither = true
	if err := enc.Encode(dst); err != nil {
		return "", err
	}

	lines := make([]string, usedRows)
	blank := strings.Repeat(" ", usedCols)
	for i := range lines {
		lines[i] = blank
	}
	// Save where the cursor is, go to the top left of the blank area, paint,
	// and come back: the lines after this one are drawn from where it was.
	lines[usedRows-1] += "\x1b7" + fmt.Sprintf("\x1b[%dA\x1b[%dD", usedRows-1, usedCols) + buf.String() + "\x1b8"
	return strings.Join(lines, "\n"), nil
}
