package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/krishnassh/gophertube/internal/services"
	"github.com/krishnassh/gophertube/internal/types"
)

const (
	mpvPollEvery  = 2 * time.Second  // how often mpv is asked where it is
	reportEvery   = 30 * time.Second // how often YouTube is told
	seekThreshold = 12.0             // a jump of more seconds than this between polls is a seek
)

// playVideo plays a YouTube video with mpv. If the account left off somewhere
// in it, playback resumes there, and with mark_watched what is played is
// reported to the account's history as it goes.
func (a *app) playVideo(np nowPlaying, v types.Video, args ...string) error {
	id := services.VideoID(v.URL)
	if id == "" { // a playlist: nothing to resume or report
		return playMpv(np, append(args, v.URL)...)
	}
	start, known := a.positions[id]
	if !known {
		start = float64(v.StartSeconds)
	}
	if start > 0 {
		args = append(args, "--start="+fmt.Sprintf("%.0f", start))
		np.Resume = clock(start)
	}

	var rec *recorder
	if a.markWatched() && a.cookiesFile() != "" {
		acc, err := a.signedIn()
		var w *services.Watching
		if err == nil {
			w, err = acc.OpenVideo(v.URL)
		}
		if err != nil {
			if dialog("History", S.Warning, "Not syncing with your YouTube history:\n"+describe(err)) != nil {
				return errQuit
			}
		} else {
			rec = &recorder{w: w}
		}
	}

	last, eof, err := playMpvTracked(np, rec.at, append(args, v.URL)...)
	if eof && rec != nil && rec.w.Length > 0 {
		last = rec.w.Length
	}
	rec.finish(last)
	if id != "" && last > 0 {
		if a.positions == nil {
			a.positions = map[string]float64{}
		}
		if eof {
			last = 0 // finished: next time starts over, as on the site
		}
		a.positions[id] = last
	}
	return err
}

// clock formats seconds as 1:02:03 or 2:03.
func clock(s float64) string {
	n := int(s)
	if n >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
	}
	return fmt.Sprintf("%d:%02d", n/60, n%60)
}

// recorder turns the positions mpv reports into the watched stretches
// YouTube's history wants. A nil recorder records nothing.
type recorder struct {
	w         *services.Watching
	started   bool
	from, pos float64 // the stretch being watched: where it began, where mpv is now
	reported  time.Time
}

// at takes mpv's current position.
func (r *recorder) at(pos float64) {
	if r == nil {
		return
	}
	if !r.started {
		r.started, r.from, r.pos, r.reported = true, pos, pos, time.Now()
		r.w.Started()
		return
	}
	if pos < r.pos || pos-r.pos > seekThreshold { // a seek ends the stretch
		r.report(false)
		r.from = pos
	}
	r.pos = pos
	if time.Since(r.reported) >= reportEvery {
		r.report(false)
	}
}

// finish sends the last report once mpv has exited at pos.
func (r *recorder) finish(pos float64) {
	if r == nil || !r.started {
		return
	}
	if pos >= r.pos && pos-r.pos <= seekThreshold {
		r.pos = pos
	}
	r.report(true)
}

func (r *recorder) report(last bool) {
	if r.pos > r.from || last {
		r.w.Watched(r.from, r.pos, last) // best effort: playback goes on regardless
	}
	r.from, r.reported = r.pos, time.Now()
}

// playMpvTracked is playMpv that also follows mpv through its IPC socket:
// onPos gets the playback position every couple of seconds. It returns the
// last position seen and whether the video played to its end.
func playMpvTracked(np nowPlaying, onPos func(float64), args ...string) (last float64, eof bool, err error) {
	dir, derr := os.MkdirTemp("", "gophertube-mpv-")
	if derr != nil {
		return 0, false, playMpv(np, args...)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "ipc")

	exited := make(chan struct{})
	followed := make(chan struct{})
	go func() {
		defer close(followed)
		last, eof = followMpv(sock, exited, onPos)
	}()
	err = playMpv(np, append([]string{"--input-ipc-server=" + sock}, args...)...)
	close(exited)
	<-followed
	return last, eof, err
}

// followMpv talks to mpv over its JSON IPC socket until mpv goes away.
func followMpv(sock string, exited <-chan struct{}, onPos func(float64)) (last float64, eof bool) {
	var conn net.Conn
	for conn == nil { // mpv creates the socket a moment after it starts
		var err error
		if conn, err = net.Dial("unix", sock); err != nil {
			conn = nil
			select {
			case <-exited:
				return 0, false
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	defer conn.Close()

	go func() { // ask for the position until the socket closes
		for {
			if _, err := conn.Write([]byte(`{"command":["get_property","time-pos"],"request_id":1}` + "\n")); err != nil {
				return
			}
			select {
			case <-exited:
				return
			case <-time.After(mpvPollEvery):
			}
		}
	}()

	sc := bufio.NewScanner(conn)
	for sc.Scan() {
		var msg struct {
			Event     string   `json:"event"`
			Reason    string   `json:"reason"`
			RequestID int      `json:"request_id"`
			Data      *float64 `json:"data"`
		}
		if json.Unmarshal(sc.Bytes(), &msg) != nil {
			continue
		}
		switch {
		case msg.Event == "end-file":
			eof = msg.Reason == "eof"
		case msg.RequestID == 1 && msg.Data != nil:
			last = *msg.Data
			onPos(last)
		}
	}
	return last, eof
}
