package dms

import (
	crand "crypto/rand"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"github.com/anacrolix/dms/upnp"
)

var catalogClient = &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type catalogEvents struct {
	id   atomic.Uint32
	mu   sync.Mutex
	subs map[string]*catalogSub
}
type catalogSub struct {
	peer    string
	urls    []*url.URL
	expires time.Time
	seq     uint32
	pending bool
}

func (c *catalogEvents) prune() {
	for sid, sub := range c.subs {
		if time.Now().After(sub.expires) {
			delete(c.subs, sid)
		}
	}
}

func (c *catalogEvents) handle(s *Server, w http.ResponseWriter, r *http.Request) {
	peer, _, _ := net.SplitHostPort(r.RemoteAddr)
	sid := r.Header.Get("SID")
	c.mu.Lock()
	defer c.mu.Unlock()
	c.prune()
	if sid != "" {
		sub := c.subs[sid]
		if sub == nil || sub.peer != peer {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		if r.Method == "UNSUBSCRIBE" {
			delete(c.subs, sid)
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Method != "SUBSCRIBE" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
	} else {
		if r.Method != "SUBSCRIBE" {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		var urls []*url.URL
		for _, u := range upnp.ParseCallbackURLs(r.Header.Get("CALLBACK")) {
			if u != nil && u.Scheme == "http" && u.User == nil && net.ParseIP(peer) != nil && net.ParseIP(peer).Equal(net.ParseIP(u.Hostname())) {
				urls = append(urls, u)
				break
			}
		}
		if len(urls) == 0 {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		if len(c.subs) >= 128 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if c.subs == nil {
			c.subs = make(map[string]*catalogSub)
		}
		var uuid [16]byte
		if _, err := crand.Read(uuid[:]); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		sid = upnp.FormatUUID(uuid[:])
		c.subs[sid] = &catalogSub{peer: peer, urls: urls}
		c.schedule(s, sid, c.subs[sid], 100*time.Millisecond)
	}
	seconds := 3600
	var requested int
	if _, err := fmt.Sscanf(r.Header.Get("TIMEOUT"), "Second-%d", &requested); err == nil && requested > 0 && requested < seconds {
		seconds = requested
	}
	c.subs[sid].expires = time.Now().Add(time.Duration(seconds) * time.Second)
	w.Header()["SID"] = []string{sid}
	w.Header()["TIMEOUT"] = []string{fmt.Sprintf("Second-%d", seconds)}
	w.WriteHeader(http.StatusOK)
}

// Coalesce batches and keep a single in-flight NOTIFY per subscription.
func (c *catalogEvents) schedule(s *Server, sid string, sub *catalogSub, delay time.Duration) {
	if sub.pending {
		return
	}
	sub.pending = true
	time.AfterFunc(delay, func() {
		c.mu.Lock()
		if c.subs[sid] != sub || time.Now().After(sub.expires) {
			c.mu.Unlock()
			return
		}
		id := c.id.Load()
		seq := sub.seq
		sub.seq++
		if sub.seq == 0 {
			sub.seq = 1
		}
		c.mu.Unlock()
		s.sendCatalogEvent(sub.urls, sid, seq, id)
		c.mu.Lock()
		defer c.mu.Unlock()
		sub.pending = false
		if id != c.id.Load() {
			c.schedule(s, sid, sub, 250*time.Millisecond)
		}
	})
}

// CatalogChanged advances the ContentDirectory update ID and queues a
// notification for each active subscriber. It never waits for a client.
func (s *Server) CatalogChanged() {
	c := &s.catalog
	c.mu.Lock()
	defer c.mu.Unlock()
	c.id.Add(1)
	c.prune()
	for sid, sub := range c.subs {
		c.schedule(s, sid, sub, 350*time.Millisecond)
	}
}
