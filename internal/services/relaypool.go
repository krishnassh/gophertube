package services

import (
	"context"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"
)

// Seeking is mostly waiting: for the address of the video server to be looked
// up, for a connection to it to be made, for the first byte to come back. The
// relay keeps those things done in advance.

type dnsEntry struct {
	ips     []net.IP
	expires time.Time
}

// countedConn counts the relay's open connections to video servers.
type countedConn struct {
	net.Conn
	r    *Relay
	once sync.Once
}

// Close closes the connection and takes it off the pool's count.
func (c *countedConn) Close() error {
	c.once.Do(func() { c.r.conns.Add(-1) })
	return c.Conn.Close()
}

// dial connects to the video server, with its address remembered from the
// last time: looking it up again costs tens to hundreds of milliseconds, a
// good part of what a new connection costs.
func (r *Relay) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	// Where IPv6 is advertised but doesn't work, the default wait before
	// trying IPv4 costs every new connection a good fraction of a second.
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second, FallbackDelay: 20 * time.Millisecond}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || net.ParseIP(host) != nil {
		return r.counted(d.DialContext(ctx, network, addr))
	}
	var ips []net.IP
	if v, ok := r.dns.Load(host); ok && time.Now().Before(v.(dnsEntry).expires) {
		ips = v.(dnsEntry).ips
	} else {
		found, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		// IPv4 first: it is the one that works where IPv6 is only advertised.
		slices.SortStableFunc(found, func(a, b net.IP) int {
			return btoi(a.To4() == nil) - btoi(b.To4() == nil)
		})
		ips = found
		r.dns.Store(host, dnsEntry{ips, time.Now().Add(10 * time.Minute)})
	}
	var last error
	for i, ip := range ips {
		dctx, cancel := ctx, context.CancelFunc(func() {})
		if i < len(ips)-1 {
			dctx, cancel = context.WithTimeout(ctx, 3*time.Second)
		}
		c, err := d.DialContext(dctx, network, net.JoinHostPort(ip.String(), port))
		cancel()
		if err == nil {
			return r.counted(c, nil)
		}
		last = err
		if ctx.Err() != nil {
			break
		}
	}
	r.dns.Delete(host)
	return nil, last
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (r *Relay) counted(c net.Conn, err error) (net.Conn, error) {
	if err != nil {
		return nil, err
	}
	r.conns.Add(1)
	return &countedConn{Conn: c, r: r}, nil
}

// topUp makes sure a few connections to the stream's server are open and idle.
// A seek drops the connections its abandoned pieces were using, and all the new
// pieces would otherwise start by making their own.
func (r *Relay) topUp(src source) {
	if r.client != r.ownClient || r.ctx.Err() != nil || !r.topping.CompareAndSwap(false, true) {
		return
	}
	r.gate.mu.Lock()
	busy := r.gate.busy
	r.gate.mu.Unlock()
	need := relaySpare - (int(r.conns.Load()) - busy)
	if need <= 0 {
		r.topping.Store(false)
		return
	}
	go func() {
		defer r.topping.Store(false)
		ctx, cancel := context.WithTimeout(r.ctx, 10*time.Second)
		defer cancel()
		var wg sync.WaitGroup
		for range need {
			wg.Add(1)
			go func() {
				defer wg.Done()
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.url+"&range=0-0", nil)
				if err != nil {
					return
				}
				src.apply(req)
				if resp, err := r.client.Do(req); err == nil {
					resp.Body.Close()
				}
			}()
		}
		wg.Wait()
	}()
}

// cached is a piece kept after it was fetched.
type cached struct {
	key string
	p   *piece
}

// remember keeps a piece that arrived whole, so that a player asking again for
// the same bytes (a seek back, a second look at an index, the same audio after
// the quality was switched) is served from memory. Pieces still arriving can be
// kept too, to be read as they come: see hold.
func (r *Relay) remember(key string, p *piece) { r.hold(key, p) }

// hold keeps a piece, unless it is kept already.
func (r *Relay) hold(key string, p *piece) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.cache {
		if c.p == p {
			return
		}
	}
	r.cache = append(r.cache, cached{key, p})
	r.cacheBytes += len(p.buf)
	for r.cacheBytes > relayCache && len(r.cache) > 1 {
		r.cacheBytes -= len(r.cache[0].p.buf)
		r.cache = r.cache[1:]
	}
}

// recall finds a kept piece that has byte pos, preferring the one that reaches
// furthest, and marks it as lately used.
func (r *Relay) recall(key string, pos int64) *piece {
	r.mu.Lock()
	defer r.mu.Unlock()
	best := -1
	for i, c := range r.cache {
		if c.key == key && c.p.from <= pos && pos <= c.p.to && (best < 0 || c.p.to > r.cache[best].p.to) && !c.p.failed() {
			best = i
		}
	}
	if best < 0 {
		return nil
	}
	c := r.cache[best]
	r.cache = slices.Delete(r.cache, best, best+1)
	r.cache = append(r.cache, c)
	return c.p
}
