//go:build unix

package cli

import (
	"os"

	"golang.org/x/sys/unix"
)

// cellSize is the size in pixels of one character cell of the terminal on f,
// as the terminal reports its window.
func cellSize(f *os.File) (cellW, cellH int, ok bool) {
	ws, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 || ws.Row == 0 || ws.Xpixel == 0 || ws.Ypixel == 0 {
		return 0, 0, false
	}
	return int(ws.Xpixel) / int(ws.Col), int(ws.Ypixel) / int(ws.Row), true
}
