package kumatest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"
)

// Relay sits between a client and the test instance and fails what a test
// tells it to: it refuses a call, holds back a list the server pushes, turns
// away plain HTTP requests, or cuts every connection. The instance itself
// never fails, so the other tests sharing it carry on.
type Relay struct {
	// URL is the address to point the client at instead of the instance's.
	URL string

	target *url.URL
	proxy  *httputil.ReverseProxy

	mu         sync.Mutex
	refused    map[string]string
	dropped    map[string]bool
	refuseHTTP bool
	conns      map[*relayConn]struct{}
}

var (
	relayOnce sync.Once
	relay     *Relay
)

// SharedRelay returns the relay of the test binary, in front of the test
// instance. Tests that use it must not run in parallel: what one refuses,
// the others see refused too.
func SharedRelay(t testing.TB) *Relay {
	t.Helper()

	cfg := Require(t)

	relayOnce.Do(func() {
		target, err := url.Parse(cfg.URL)
		if err != nil {
			t.Fatal(err)
		}

		relay = &Relay{
			target:  target,
			proxy:   httputil.NewSingleHostReverseProxy(target),
			refused: map[string]string{},
			dropped: map[string]bool{},
			conns:   map[*relayConn]struct{}{},
		}

		// Lives as long as the test binary: tests come and go, the client
		// the provider keeps stays connected.
		relay.URL = httptest.NewServer(relay).URL
	})

	relay.Reset()

	return relay
}

// Refuse answers calls of event with ok: false and msg, without passing
// them on.
func (r *Relay) Refuse(event, msg string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.refused[event] = msg
}

// Drop holds back the server's pushes of event.
func (r *Relay) Drop(event string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.dropped[event] = true
}

// RefuseHTTP answers plain HTTP requests with 503.
func (r *Relay) RefuseHTTP() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.refuseHTTP = true
}

// Reset passes everything on again.
func (r *Relay) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.refused = map[string]string{}
	r.dropped = map[string]bool{}
	r.refuseHTTP = false
}

// Cut closes every connection through the relay. Clients connect again on
// their next call.
func (r *Relay) Cut() {
	r.mu.Lock()
	defer r.mu.Unlock()

	for c := range r.conns {
		c.close()
	}
}

// CutAndLockOut cuts every connection and refuses the logins that would
// reconnect, until Reset.
func (r *Relay) CutAndLockOut() {
	r.Refuse("loginByToken", "locked out by the test relay")
	r.Refuse("login", "locked out by the test relay")
	r.Cut()
}

func (r *Relay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	if strings.HasSuffix(req.URL.Path, "/socket.io/") {
		r.serveSocket(w, req)

		return
	}

	r.mu.Lock()
	refuse := r.refuseHTTP
	r.mu.Unlock()

	if refuse {
		http.Error(w, "refused by the test relay", http.StatusServiceUnavailable)

		return
	}

	r.proxy.ServeHTTP(w, req)
}

type relayConn struct {
	client, server *websocket.Conn
	writeMu        sync.Mutex
}

func (c *relayConn) close() {
	_ = c.client.CloseNow()
	_ = c.server.CloseNow()
}

// toClient writes to the client: both directions of the relay do.
func (c *relayConn) toClient(ctx context.Context, msg string) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	return c.client.Write(ctx, websocket.MessageText, []byte(msg))
}

func (r *Relay) serveSocket(w http.ResponseWriter, req *http.Request) {
	client, err := websocket.Accept(w, req, nil)
	if err != nil {
		return
	}

	client.SetReadLimit(-1)

	upstream := *r.target
	upstream.Scheme = "ws" + strings.TrimPrefix(upstream.Scheme, "http")
	upstream.Path = req.URL.Path
	upstream.RawQuery = req.URL.RawQuery

	ctx := context.Background()

	server, _, err := websocket.Dial(ctx, upstream.String(), nil)
	if err != nil {
		_ = client.Close(websocket.StatusInternalError, "instance unreachable")

		return
	}

	server.SetReadLimit(-1)

	c := &relayConn{client: client, server: server}

	r.mu.Lock()
	r.conns[c] = struct{}{}
	r.mu.Unlock()

	defer func() {
		r.mu.Lock()
		delete(r.conns, c)
		r.mu.Unlock()
		c.close()
	}()

	go func() {
		defer c.close()

		for {
			_, msg, err := server.Read(ctx)
			if err != nil {
				return
			}

			if event, _, ok := parseEvent(string(msg)); ok && r.isDropped(event) {
				continue
			}

			if c.toClient(ctx, string(msg)) != nil {
				return
			}
		}
	}()

	for {
		_, msg, err := client.Read(ctx)
		if err != nil {
			return
		}

		if event, id, ok := parseEvent(string(msg)); ok && id != "" {
			if refusal, refused := r.refusal(event); refused {
				answer, _ := json.Marshal([]any{map[string]any{"ok": false, "msg": refusal}})
				if c.toClient(ctx, "43"+id+string(answer)) != nil {
					return
				}

				continue
			}
		}

		if server.Write(ctx, websocket.MessageText, msg) != nil {
			return
		}
	}
}

func (r *Relay) refusal(event string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	msg, ok := r.refused[event]

	return msg, ok
}

func (r *Relay) isDropped(event string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.dropped[event]
}

// parseEvent reads an event packet: its name and acknowledgement id.
func parseEvent(msg string) (string, string, bool) {
	if !strings.HasPrefix(msg, "42") {
		return "", "", false
	}

	rest := msg[2:]

	i := strings.IndexByte(rest, '[')
	if i < 0 {
		return "", "", false
	}

	var args []json.RawMessage
	if json.Unmarshal([]byte(rest[i:]), &args) != nil || len(args) == 0 {
		return "", "", false
	}

	var event string
	if json.Unmarshal(args[0], &event) != nil {
		return "", "", false
	}

	return event, rest[:i], true
}
