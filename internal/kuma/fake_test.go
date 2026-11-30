package kuma

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A stand-in Socket.IO server for what the real Uptime Kuma never does on
// purpose: broken handshakes, dropped connections, unanswered calls. The
// behaviour against the real server is tested in kuma_test.go.

type fakeConn struct {
	t    testing.TB
	conn *websocket.Conn
}

func (f *fakeConn) send(msg string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_ = f.conn.Write(ctx, websocket.MessageText, []byte(msg))
}

func (f *fakeConn) recv() (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, data, err := f.conn.Read(ctx)
	if err != nil {
		return "", false
	}

	return string(data), true
}

// open does the Engine.IO and Socket.IO handshake from the server's side.
func (f *fakeConn) open() bool {
	f.send(`0{"sid":"s","upgrades":[],"pingInterval":300,"pingTimeout":300}`)

	msg, ok := f.recv()
	if !ok || msg != "40" {
		return false
	}

	f.send(`40{"sid":"n"}`)

	return true
}

// emit sends an event to the client.
func (f *fakeConn) emit(event string, args ...any) {
	payload, _ := json.Marshal(append([]any{event}, args...))
	f.send("42" + string(payload))
}

type handlerFunc func(f *fakeConn, args []json.RawMessage) any

// What a handler returns for an answer that is not one value.
type (
	// hangUp closes the connection instead of answering.
	hangUp struct{}
	// noArgs answers with no arguments at all.
	noArgs struct{}
)

// serve answers calls with the handler for their event until the client
// goes away. An event without a handler is never answered.
func (f *fakeConn) serve(handlers map[string]handlerFunc) {
	for {
		msg, ok := f.recv()
		if !ok {
			return
		}

		if msg == "3" {
			continue
		}

		if !strings.HasPrefix(msg, "42") {
			continue
		}

		rest := msg[2:]
		i := strings.IndexByte(rest, '[')
		id, payload := rest[:i], rest[i:]

		var args []json.RawMessage
		_ = json.Unmarshal([]byte(payload), &args)

		var event string
		_ = json.Unmarshal(args[0], &event)

		h, ok := handlers[event]
		if !ok {
			continue
		}

		switch answer := h(f, args[1:]).(type) {
		case hangUp:
			f.send("1")

			return
		case noArgs:
			f.send("43" + id + "[]")
		default:
			res, _ := json.Marshal([]any{answer})
			f.send("43" + id + string(res))
		}
	}
}

// fakeServer starts a server that runs script on every connection.
func fakeServer(t testing.TB, script func(f *fakeConn)) string {
	t.Helper()

	return fakeServerWithHTTP(t, script, http.NotFound)
}

// fakeServerWithHTTP also answers plain HTTP requests with web.
func fakeServerWithHTTP(t testing.TB, script func(f *fakeConn), web http.HandlerFunc) string {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// An instance at the root, or under /kuma behind a proxy.
		if r.URL.Path != "/socket.io/" && r.URL.Path != "/kuma/socket.io/" {
			web(w, r)

			return
		}

		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()

		script(&fakeConn{t: t, conn: conn})
	}))
	t.Cleanup(srv.Close)

	return srv.URL
}

// kumaScript behaves like Uptime Kuma at connect: it asks for a login and
// answers calls.
func kumaScript(handlers map[string]handlerFunc) func(f *fakeConn) {
	return func(f *fakeConn) {
		if !f.open() {
			return
		}

		f.emit("info", map[string]any{"serverTimezone": "Europe/Berlin"})
		f.emit("loginRequired")
		f.serve(handlers)
	}
}

func ok(extra map[string]any) handlerFunc {
	return func(_ *fakeConn, _ []json.RawMessage) any {
		res := map[string]any{"ok": true}
		for k, v := range extra {
			res[k] = v
		}

		return res
	}
}

func refused(msg string) handlerFunc {
	return func(_ *fakeConn, _ []json.RawMessage) any {
		return map[string]any{"ok": false, "msg": msg}
	}
}

func loginOK() handlerFunc {
	return ok(map[string]any{"token": "jwt"})
}

func testConfig(url string) Config {
	return Config{URL: url, Username: "admin", Password: "secret", Timeout: 2 * time.Second}
}

func newTestClient(t testing.TB, cfg Config) *Client {
	t.Helper()

	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(c.Close)

	return c
}

func itoa(n int) string {
	return strconv.Itoa(n)
}
