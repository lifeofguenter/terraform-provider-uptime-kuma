package kuma

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// Every call on a client that cannot reach its server fails, and says why.
func TestEveryCallFailsWithoutAServer(t *testing.T) {
	c := newTestClient(t, Config{URL: "http://127.0.0.1:1", Username: "a", Password: "b", Timeout: time.Second})
	ctx := context.Background()
	soon := time.Now()

	calls := map[string]func() error{
		"Info":           func() error { _, err := c.Info(ctx); return err },
		"ServerLocation": func() error { _, err := c.ServerLocation(ctx); return err },
		"Location":       func() error { _, err := c.Location(ctx, SameAsServer); return err },
		"APIKeys":        func() error { _, err := c.APIKeys(ctx); return err },
		"GetAPIKey":      func() error { _, err := c.GetAPIKey(ctx, 1); return err },
		"AddAPIKey":      func() error { _, _, err := c.AddAPIKey(ctx, "k", &soon, true); return err },
		"AddAPIKeyNoExp": func() error { _, _, err := c.AddAPIKey(ctx, "k", nil, true); return err },
		"DeleteAPIKey":   func() error { return c.DeleteAPIKey(ctx, 1) },
		"Proxies":        func() error { _, err := c.Proxies(ctx); return err },
		"GetProxy":       func() error { _, err := c.GetProxy(ctx, 1); return err },
		"DockerHosts":    func() error { _, err := c.DockerHosts(ctx); return err },
		"GetDockerHost":  func() error { _, err := c.GetDockerHost(ctx, 1); return err },
		"RemoteBrowsers": func() error { _, err := c.RemoteBrowsers(ctx); return err },
		"GetRemoteBrowser": func() error {
			_, err := c.GetRemoteBrowser(ctx, 1)

			return err
		},
		"Notifications":     func() error { _, err := c.Notifications(ctx); return err },
		"GetNotification":   func() error { _, err := c.GetNotification(ctx, 1); return err },
		"Monitors":          func() error { _, err := c.Monitors(ctx); return err },
		"GetMonitor":        func() error { _, err := c.GetMonitor(ctx, 1); return err },
		"EditMonitor":       func() error { return c.EditMonitor(ctx, 1, nil) },
		"DeleteMonitor":     func() error { return c.DeleteMonitor(ctx, 1) },
		"Tags":              func() error { _, err := c.Tags(ctx); return err },
		"GetTag":            func() error { _, err := c.GetTag(ctx, 1); return err },
		"EditTag":           func() error { return c.EditTag(ctx, Tag{ID: 1}) },
		"GetMaintenance":    func() error { _, _, _, err := c.GetMaintenance(ctx, 1); return err },
		"EditMaintenance":   func() error { return c.EditMaintenance(ctx, Maintenance{ID: 1}) },
		"DeleteMaintenance": func() error { return c.DeleteMaintenance(ctx, 1) },
		"GetStatusPage":     func() error { _, _, err := c.GetStatusPage(ctx, "x"); return err },
		"Setup":             func() error { return Setup(ctx, c.cfg) },
	}

	for name, call := range calls {
		if err := call(); err == nil {
			t.Errorf("%s succeeded without a server", name)
		}
	}
}

func TestLocation(t *testing.T) {
	c := newTestClient(t, Config{URL: "http://kuma"})

	if _, err := c.Location(context.Background(), "Mars/Olympus"); err == nil {
		t.Error("unknown time zone accepted")
	}

	if loc, err := c.Location(context.Background(), "Europe/Berlin"); err != nil || loc.String() != "Europe/Berlin" {
		t.Errorf("Location(Europe/Berlin) = %v, %v", loc, err)
	}

	if LocationOrUTC("Mars/Olympus") != time.UTC || LocationOrUTC("") != time.UTC {
		t.Error("an unknown or empty zone is not UTC")
	}

	if c.Zone() != time.UTC {
		t.Error("the zone before connecting is not UTC")
	}
}

func TestLoginCallsThatFail(t *testing.T) {
	ctx := context.Background()

	for name, tt := range map[string]struct {
		handlers map[string]handlerFunc
		jwt      string
		totp     string
		want     string
	}{
		"token login hangs up": {
			handlers: map[string]handlerFunc{"loginByToken": func(*fakeConn, []json.RawMessage) any { return hangUp{} }},
			jwt:      "jwt",
			want:     "closed",
		},
		"login hangs up": {
			handlers: map[string]handlerFunc{"login": func(*fakeConn, []json.RawMessage) any { return hangUp{} }},
			want:     "closed",
		},
		"login answers nothing": {
			handlers: map[string]handlerFunc{"login": func(*fakeConn, []json.RawMessage) any { return noArgs{} }},
			want:     "empty answer",
		},
		"login answers text": {
			handlers: map[string]handlerFunc{"login": func(*fakeConn, []json.RawMessage) any { return "welcome" }},
			want:     "decode answer",
		},
		"second factor hangs up": {
			handlers: map[string]handlerFunc{"login": func(_ *fakeConn, args []json.RawMessage) any {
				if strings.Contains(string(args[0]), `"token"`) {
					return hangUp{}
				}

				return map[string]any{"tokenRequired": true}
			}},
			totp: "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ",
			want: "closed",
		},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := testConfig(fakeServer(t, kumaScript(tt.handlers)))
			cfg.TOTPSecret = tt.totp

			c := newTestClient(t, cfg)
			c.jwt = tt.jwt

			if err := c.Connect(ctx); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

// A prompt that arrives while the last one is still unread is dropped: the
// read loop never waits for it to be taken.
func TestASecondPromptIsDropped(t *testing.T) {
	prompt := make(chan string, 1)
	on := (&Client{}).onEvent(prompt)

	on("autoLogin", nil)
	on("loginRequired", nil)

	if got := <-prompt; got != "autoLogin" {
		t.Fatalf("prompt %q, want the first one", got)
	}

	if n := len(prompt); n != 0 {
		t.Fatalf("%d prompts left, want none", n)
	}
}

func TestAnswersThatCannotBeUsed(t *testing.T) {
	url := fakeServer(t, func(f *fakeConn) {
		f.open()
		f.emit("autoLogin")
		f.serve(map[string]handlerFunc{
			"getTags":      func(*fakeConn, []json.RawMessage) any { return noArgs{} },
			"addTag":       ok(map[string]any{"tag": "not a tag"}),
			"pauseMonitor": func(*fakeConn, []json.RawMessage) any { return hangUp{} },
		})
	})

	c := newTestClient(t, Config{URL: url})
	ctx := context.Background()

	if _, err := c.Tags(ctx); err == nil || !strings.Contains(err.Error(), "empty answer") {
		t.Errorf("Tags: %v", err)
	}

	if _, err := c.AddTag(ctx, Tag{Name: "x"}); err == nil || !strings.Contains(err.Error(), "decode answer") {
		t.Errorf("AddTag: %v", err)
	}

	if err := c.PauseMonitor(ctx, 1); !errors.Is(err, ErrClosed) {
		t.Errorf("PauseMonitor: %v, want ErrClosed", err)
	}
}

func TestSetup(t *testing.T) {
	ctx := context.Background()

	needsSetup := func(handler handlerFunc) func(f *fakeConn) {
		return func(f *fakeConn) {
			f.open()
			f.emit("setup")
			f.emit("loginRequired")
			f.serve(map[string]handlerFunc{"setup": handler})
		}
	}

	for name, tt := range map[string]struct {
		script func(f *fakeConn)
		want   string
	}{
		"created": {
			script: needsSetup(ok(nil)),
		},
		"refused": {
			script: needsSetup(refused("passwordTooWeak")),
			want:   "password is too weak",
		},
		"hangs up": {
			script: needsSetup(func(*fakeConn, []json.RawMessage) any { return hangUp{} }),
			want:   "closed",
		},
		"closed before the prompt": {
			script: func(f *fakeConn) {
				f.open()
				f.send("1")
			},
			want: "closed",
		},
		"no prompt": {
			script: func(f *fakeConn) {
				f.open()
				f.serve(nil)
			},
			want: "no login prompt",
		},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := testConfig(fakeServer(t, tt.script))
			cfg.Timeout = 300 * time.Millisecond

			err := Setup(ctx, cfg)

			if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}

	if err := Setup(ctx, Config{URL: "kuma"}); err == nil {
		t.Error("Setup with an invalid URL succeeded")
	}
}

func TestMaintenanceHalfAnswered(t *testing.T) {
	ctx := context.Background()
	maintenance := ok(map[string]any{"maintenance": map[string]any{"id": 1, "title": "m"}})

	for name, handlers := range map[string]map[string]handlerFunc{
		"monitors refused": {
			"getMaintenance":        maintenance,
			"getMonitorMaintenance": refused("broken"),
		},
		"status pages refused": {
			"getMaintenance":           maintenance,
			"getMonitorMaintenance":    ok(map[string]any{"monitors": []any{map[string]any{"id": 2}}}),
			"getMaintenanceStatusPage": refused("broken"),
		},
	} {
		t.Run(name, func(t *testing.T) {
			handlers["login"] = loginOK()
			c := newTestClient(t, testConfig(fakeServer(t, kumaScript(handlers))))

			if _, _, _, err := c.GetMaintenance(ctx, 1); err == nil || !strings.Contains(err.Error(), "broken") {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestStatusPageDataFailures(t *testing.T) {
	ctx := context.Background()

	script := kumaScript(map[string]handlerFunc{
		"login":          loginOK(),
		"getStatusPage":  ok(map[string]any{"config": map[string]any{"slug": "s"}}),
		"saveStatusPage": ok(nil),
	})

	for name, tt := range map[string]struct {
		web  http.HandlerFunc
		want string
	}{
		"connection dropped": {
			web: func(w http.ResponseWriter, _ *http.Request) {
				conn, _, err := w.(http.Hijacker).Hijack()
				if err == nil {
					_ = conn.Close()
				}
			},
			want: "status page s",
		},
		"body cut short": {
			web: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Length", "100")
				_, _ = w.Write([]byte(`{"publicGroupList":`))
			},
			want: "status page s",
		},
		"not JSON": {
			web: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`<html>`))
			},
			want: "decode",
		},
		"groups": {
			web: func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Test") != "1" || r.URL.Path != "/kuma/api/status-page/s" {
					http.Error(w, "unexpected request", http.StatusBadRequest)

					return
				}

				_, _ = w.Write([]byte(`{"publicGroupList":[{"name":"g","monitorList":[{"id":7,"sendUrl":1,"url":"https://x"}]}]}`))
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			url := fakeServerWithHTTP(t, script, tt.web)

			cfg := testConfig(url + "/kuma")
			cfg.Headers = map[string]string{"X-Test": "1"}
			c := newTestClient(t, cfg)

			_, groups, err := c.GetStatusPage(ctx, "s")
			if tt.want == "" {
				if err != nil || len(groups) != 1 || groups[0].Monitors[0].URL == nil {
					t.Fatalf("groups = %+v, %v", groups, err)
				}

				// A group without monitors goes out with an empty list.
				if err := c.SaveStatusPage(ctx, "s", StatusPage{Slug: "s"}, []StatusPageGroup{{Name: "g"}}); err != nil {
					t.Fatal(err)
				}

				return
			}

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestMalformedLists(t *testing.T) {
	ctx := context.Background()

	for name, rows := range map[string][]any{
		"row not an object": {"x"},
		"config not JSON":   {map[string]any{"id": 1, "name": "n", "config": "{"}},
	} {
		t.Run(name, func(t *testing.T) {
			url := fakeServer(t, func(f *fakeConn) {
				f.open()
				f.emit("notificationList", rows)
				f.emit("autoLogin")
				f.serve(nil)
			})

			c := newTestClient(t, Config{URL: url})

			if _, err := c.Notifications(ctx); err == nil {
				t.Fatal("Notifications decoded a malformed list")
			}
		})
	}
}

// scriptedConn is a WebSocket connection that reads what it was given and
// fails writes after a number of them.
type scriptedConn struct {
	mu        sync.Mutex
	reads     []string
	writes    int
	failAfter int
}

func (c *scriptedConn) Read(ctx context.Context) (websocket.MessageType, []byte, error) {
	c.mu.Lock()
	if len(c.reads) > 0 {
		msg := c.reads[0]
		c.reads = c.reads[1:]
		c.mu.Unlock()

		return websocket.MessageText, []byte(msg), nil
	}
	c.mu.Unlock()

	<-ctx.Done()

	return 0, nil, ctx.Err()
}

func (c *scriptedConn) Write(_ context.Context, _ websocket.MessageType, _ []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.writes++
	if c.writes > c.failAfter {
		return net.ErrClosed
	}

	return nil
}

func (c *scriptedConn) Close(websocket.StatusCode, string) error {
	return nil
}

func TestWritesThatFail(t *testing.T) {
	ctx := context.Background()
	openPacket := `0{"pingInterval":1000,"pingTimeout":1000}`

	if _, err := open(ctx, &scriptedConn{reads: []string{openPacket}}, nil); !errors.Is(err, net.ErrClosed) {
		t.Errorf("joining the namespace: %v", err)
	}

	if _, err := open(ctx, &scriptedConn{reads: []string{openPacket, "2"}, failAfter: 1}, nil); !errors.Is(err, net.ErrClosed) {
		t.Errorf("answering a ping during the handshake: %v", err)
	}

	s, err := open(ctx, &scriptedConn{reads: []string{openPacket, "40"}, failAfter: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close(ErrClosed)

	if _, err := s.call(ctx, "x"); !errors.Is(err, net.ErrClosed) {
		t.Errorf("call: %v", err)
	}

	s.mu.Lock()
	pending := len(s.acks)
	s.mu.Unlock()

	if pending != 0 {
		t.Errorf("%d acknowledgements still waited for", pending)
	}
}

func TestServerWithoutPingSettings(t *testing.T) {
	s, err := open(context.Background(), &scriptedConn{reads: []string{"0{}", "40"}, failAfter: 10}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close(ErrClosed)

	if s.idle != 45*time.Second {
		t.Fatalf("idle = %v, want 45s", s.idle)
	}
}

func TestDayOfMonthUnterminatedText(t *testing.T) {
	var d DayOfMonth
	if err := d.UnmarshalJSON([]byte(`"lastDay1`)); err == nil {
		t.Fatal("unterminated text decoded")
	}
}
