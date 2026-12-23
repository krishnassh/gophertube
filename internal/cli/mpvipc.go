package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"time"
)

// mpvConn talks to a running mpv over its JSON IPC socket.
type mpvConn struct {
	conn    net.Conn
	mu      sync.Mutex
	nextID  int
	waiting map[int]chan json.RawMessage
}

// mpvEvent is something mpv reports: a property that changed, or an event.
type mpvEvent struct {
	Event string          `json:"event"`
	Name  string          `json:"name"`
	Data  json.RawMessage `json:"data"`
}

// dialMpv connects to mpv's socket, which appears shortly after it starts.
func dialMpv(path string, wait time.Duration) (*mpvConn, error) {
	deadline := time.Now().Add(wait)
	for {
		c, err := net.Dial("unix", path)
		if err == nil {
			return &mpvConn{conn: c, waiting: map[int]chan json.RawMessage{}}, nil
		}
		if time.Now().After(deadline) {
			return nil, err
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (m *mpvConn) close() { m.conn.Close() }

// send runs an mpv command without waiting for its answer.
func (m *mpvConn) send(args ...any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, _ := json.Marshal(map[string]any{"command": args})
	_, _ = m.conn.Write(append(b, '\n'))
}

// get reads a property, waiting briefly for mpv to answer.
func (m *mpvConn) get(name string) (json.RawMessage, error) {
	m.mu.Lock()
	m.nextID++
	id := m.nextID
	ch := make(chan json.RawMessage, 1)
	m.waiting[id] = ch
	b, _ := json.Marshal(map[string]any{"command": []any{"get_property", name}, "request_id": id})
	_, _ = m.conn.Write(append(b, '\n'))
	m.mu.Unlock()
	select {
	case d := <-ch:
		if d == nil {
			return nil, errors.New("no such property")
		}
		return d, nil
	case <-time.After(2 * time.Second):
		m.mu.Lock()
		delete(m.waiting, id)
		m.mu.Unlock()
		return nil, errors.New("mpv did not answer")
	}
}

func (m *mpvConn) observe(names ...string) {
	for i, n := range names {
		m.send("observe_property", i+1, n)
	}
}

// events passes what mpv reports to handle until the connection closes.
func (m *mpvConn) events(handle func(mpvEvent)) {
	sc := bufio.NewScanner(m.conn)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		var line struct {
			mpvEvent
			RequestID int             `json:"request_id"`
			Error     string          `json:"error"`
			Data      json.RawMessage `json:"data"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}
		if line.RequestID != 0 {
			m.mu.Lock()
			ch := m.waiting[line.RequestID]
			delete(m.waiting, line.RequestID)
			m.mu.Unlock()
			if ch != nil {
				if line.Error == "success" {
					ch <- line.Data
				} else {
					ch <- nil
				}
			}
			continue
		}
		ev := line.mpvEvent
		ev.Data = line.Data
		handle(ev)
	}
}

// number is the value of a property change, 0 if it is not a number.
func (ev mpvEvent) number() float64 {
	var f float64
	_ = json.Unmarshal(ev.Data, &f)
	return f
}

// flag is the value of a property change, false if it is not a yes or no.
func (ev mpvEvent) flag() bool {
	var b bool
	_ = json.Unmarshal(ev.Data, &b)
	return b
}
