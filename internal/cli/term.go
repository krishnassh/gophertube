package cli

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
)

// Terminal state that must be put back no matter how we exit. Anything that
// changes it registers here so the signal handler can undo it.
var (
	inScreen  atomic.Bool
	sttyMu    sync.Mutex
	sttySaved string
)

// enterScreen switches to the alternate screen (like fzf does) with a hidden
// cursor. The returned func restores both.
func enterScreen() func() {
	fmt.Print("\033[?1049h\033[2J\033[H\033[?25l")
	inScreen.Store(true)
	return leaveScreen
}

func leaveScreen() {
	if inScreen.Swap(false) {
		fmt.Print("\033[?25h\033[?1049l")
	}
}

func stty(args ...string) (string, error) {
	c := exec.Command("stty", args...)
	c.Stdin = os.Stdin
	out, err := c.Output()
	return strings.TrimSpace(string(out)), err
}

// quietInput stops typed keys from echoing onto a screen we are drawing and,
// on restore, discards whatever was typed meanwhile so it cannot leak into the
// next menu. It is a no-op when stdin is not a terminal.
func quietInput() func() {
	saved, err := stty("-g")
	if err != nil {
		return func() {}
	}
	sttyMu.Lock()
	sttySaved = saved
	sttyMu.Unlock()
	// Keep signal generation on (Ctrl+C still works); read must not block.
	if _, err := stty("-echo", "-icanon", "min", "0", "time", "0"); err != nil {
		return func() {}
	}
	return func() {
		_, _ = io.Copy(io.Discard, os.Stdin) // drains until the empty read
		restoreTTY()
	}
}

func restoreTTY() {
	sttyMu.Lock()
	saved := sttySaved
	sttySaved = ""
	sttyMu.Unlock()
	if saved != "" {
		_, _ = stty(saved)
	}
}

// guardTerminal makes sure Ctrl+C, SIGTERM and hangups leave the terminal
// usable instead of stuck on the alternate screen with no cursor or echo.
func guardTerminal() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		sig := <-ch
		restoreTTY()
		leaveScreen()
		fmt.Print("\033[?25h")
		if sig == syscall.SIGINT {
			os.Exit(0) // Ctrl+C is a normal way to quit
		}
		os.Exit(130)
	}()
}

func printProgress(label string, current, total int) {
	if total <= 0 {
		return
	}
	const width = 30
	filled := min(current*width/total, width)
	bar := S.Accent.Render(strings.Repeat("█", filled)) + S.Muted.Render(strings.Repeat("░", width-filled))
	fmt.Printf("\033[3;4H\033[2K%s  %s  %3d%%", S.Muted.Render(label), bar, current*100/total)
}
