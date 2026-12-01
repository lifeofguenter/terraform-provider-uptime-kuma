package kuma

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewChecksTheConfiguration(t *testing.T) {
	for name, cfg := range map[string]Config{
		"bad url":          {URL: "kuma"},
		"username alone":   {URL: "http://kuma", Username: "admin"},
		"password alone":   {URL: "http://kuma", Password: "secret"},
		"bad totp secret":  {URL: "http://kuma", Username: "a", Password: "b", TOTPSecret: "not base32!"},
		"empty totp after": {URL: "http://kuma", Username: "a", Password: "b", TOTPSecret: "===="},
	} {
		if _, err := New(cfg); err == nil {
			t.Errorf("%s: New succeeded", name)
		}
	}

	c, err := New(Config{
		URL: "https://kuma", InsecureSkipVerify: true, Headers: map[string]string{"X-Auth": "1"},
		TOTPSecret: "gezd gnbv", Username: "a", Password: "b",
	})
	if err != nil {
		t.Fatal(err)
	}

	if c.cfg.Timeout != DefaultTimeout || c.header.Get("X-Auth") != "1" {
		t.Fatalf("defaults not applied: %+v", c.cfg)
	}
}

func TestAutoLogin(t *testing.T) {
	url := fakeServer(t, func(f *fakeConn) {
		f.open()
		f.emit("info", map[string]any{"serverTimezone": "Not/AZone", "version": "2.5.12"})
		f.emit("autoLogin")
		f.serve(map[string]handlerFunc{"getTags": ok(map[string]any{"tags": []any{}})})
	})

	c := newTestClient(t, Config{URL: url})

	tags, err := c.Tags(context.Background())
	if err != nil || len(tags) != 0 {
		t.Fatalf("Tags = %v, %v", tags, err)
	}

	loc, err := c.ServerLocation(context.Background())
	if err != nil || loc != time.UTC {
		t.Fatalf("ServerLocation = %v, %v; want UTC for an unknown zone", loc, err)
	}
}

func TestLoginWithoutCredentials(t *testing.T) {
	url := fakeServer(t, kumaScript(nil))
	c := newTestClient(t, Config{URL: url})

	if err := c.Connect(context.Background()); err == nil || !strings.Contains(err.Error(), "set username and password") {
		t.Fatalf("err = %v", err)
	}
}

func TestLoginNeedsSetup(t *testing.T) {
	url := fakeServer(t, func(f *fakeConn) {
		f.open()
		f.emit("setup")
		f.emit("loginRequired")
		f.serve(nil)
	})
	c := newTestClient(t, testConfig(url))

	if err := c.Connect(context.Background()); err == nil || !strings.Contains(err.Error(), "finish its setup") {
		t.Fatalf("err = %v", err)
	}
}

func TestLoginRefused(t *testing.T) {
	var logins atomic.Int32

	url := fakeServer(t, kumaScript(map[string]handlerFunc{
		"login": func(f *fakeConn, args []json.RawMessage) any {
			logins.Add(1)

			return map[string]any{"ok": false, "msg": "authIncorrectCreds", "msgi18n": true}
		},
	}))
	c := newTestClient(t, testConfig(url))

	err := c.Connect(context.Background())

	var kerr *Error
	if !errors.As(err, &kerr) || kerr.Message != "incorrect username or password" {
		t.Fatalf("err = %v", err)
	}

	if kerr.Error() != "login: incorrect username or password" {
		t.Fatalf("Error() = %q", kerr.Error())
	}
}

func TestLoginWithTOTP(t *testing.T) {
	var sawToken atomic.Bool

	login := func(f *fakeConn, args []json.RawMessage) any {
		var creds struct {
			Token string `json:"token"`
		}

		_ = json.Unmarshal(args[0], &creds)

		if creds.Token == "" {
			return map[string]any{"tokenRequired": true}
		}

		sawToken.Store(len(creds.Token) == 6)

		return map[string]any{"ok": true, "token": "jwt"}
	}

	url := fakeServer(t, kumaScript(map[string]handlerFunc{"login": login}))

	c := newTestClient(t, testConfig(url))
	if err := c.Connect(context.Background()); err == nil || !strings.Contains(err.Error(), "set totp_secret") {
		t.Fatalf("without a secret: %v", err)
	}

	cfg := testConfig(url)
	cfg.TOTPSecret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	c = newTestClient(t, cfg)

	if err := c.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}

	if !sawToken.Load() {
		t.Fatal("second login had no six digit token")
	}
}

func TestLoginWithTOTPUsedMomentsAgo(t *testing.T) {
	var tokens []string

	var mu sync.Mutex

	url := fakeServer(t, kumaScript(map[string]handlerFunc{
		"login": func(f *fakeConn, args []json.RawMessage) any {
			var creds struct {
				Token string `json:"token"`
			}

			_ = json.Unmarshal(args[0], &creds)

			mu.Lock()
			defer mu.Unlock()

			if creds.Token == "" {
				return map[string]any{"tokenRequired": true}
			}

			tokens = append(tokens, creds.Token)

			// The current window's code was the last one used.
			if len(tokens) == 1 {
				return map[string]any{"ok": false, "msg": "authInvalidToken", "msgi18n": true}
			}

			return map[string]any{"ok": true, "token": "jwt"}
		},
	}))

	cfg := testConfig(url)
	cfg.TOTPSecret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

	if err := newTestClient(t, cfg).Connect(context.Background()); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()

	if len(tokens) != 2 || tokens[0] == tokens[1] {
		t.Fatalf("tokens tried = %v, want two different codes", tokens)
	}
}

func TestWaitingForAConnectionHonoursTheContext(t *testing.T) {
	release := make(chan struct{})

	url := fakeServer(t, func(f *fakeConn) {
		f.open()
		<-release
		f.emit("autoLogin")
		f.serve(map[string]handlerFunc{"getTags": ok(map[string]any{"tags": []any{}})})
	})
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})

	c := newTestClient(t, Config{URL: url, Timeout: 3 * time.Second})

	first := make(chan error, 1)
	go func() { first <- c.Connect(context.Background()) }()

	untilConnecting(t, c, first)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	if err := c.Connect(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiting caller: %v, want deadline exceeded", err)
	}

	close(release)

	if err := <-first; err != nil {
		t.Fatalf("first caller: %v", err)
	}

	// A caller arriving now shares the connection.
	if _, err := c.Tags(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// waitWatcher is a context that tells when a caller starts waiting on it.
type waitWatcher struct {
	context.Context
	once    sync.Once
	waiting chan struct{}
}

func (w *waitWatcher) Done() <-chan struct{} {
	w.once.Do(func() { close(w.waiting) })

	return w.Context.Done()
}

// untilConnecting returns once the first caller is connecting, and fails
// the test if that caller is already done.
func untilConnecting(t *testing.T, c *Client, first <-chan error) {
	t.Helper()

	for {
		c.mu.Lock()
		connecting := c.connecting != nil
		c.mu.Unlock()

		if connecting {
			return
		}

		select {
		case err := <-first:
			t.Fatalf("first caller done before it was connecting: %v", err)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// waitingCaller starts a second caller and returns once it waits for the
// connection under way: when that connection finishes, the second caller
// cannot find it ready instead.
func waitingCaller(t *testing.T, c *Client) <-chan error {
	t.Helper()

	ctx := &waitWatcher{Context: context.Background(), waiting: make(chan struct{})}

	done := make(chan error, 1)
	go func() { done <- c.Connect(ctx) }()

	select {
	case <-ctx.waiting:
	case <-time.After(3 * time.Second):
		t.Fatal("second caller did not wait for the connection")
	}

	return done
}

func TestWaitingCallerSharesTheConnection(t *testing.T) {
	release := make(chan struct{})

	var dials atomic.Int32

	url := fakeServer(t, func(f *fakeConn) {
		dials.Add(1)
		f.open()
		<-release
		f.emit("autoLogin")
		f.serve(nil)
	})
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})

	c := newTestClient(t, Config{URL: url, Timeout: 3 * time.Second})

	first := make(chan error, 1)
	go func() { first <- c.Connect(context.Background()) }()

	untilConnecting(t, c, first)
	second := waitingCaller(t, c)

	close(release)

	for name, done := range map[string]<-chan error{"first": first, "second": second} {
		if err := <-done; err != nil {
			t.Fatalf("%s caller: %v", name, err)
		}
	}

	if n := dials.Load(); n != 1 {
		t.Fatalf("%d connections, want 1", n)
	}
}

// What the server sends on its own reaches the client: a monitor deleted
// elsewhere and the maintenance windows.
func TestPushesReachTheState(t *testing.T) {
	url := fakeServer(t, func(f *fakeConn) {
		f.open()
		f.emit("monitorList", map[string]any{"1": map[string]any{"id": 1}, "2": map[string]any{"id": 2}})
		f.emit("deleteMonitorFromList", 1)
		f.emit("maintenanceList", map[string]any{"3": map[string]any{"id": 3}})
		f.emit("autoLogin")
		f.serve(nil)
	})

	c := newTestClient(t, Config{URL: url})

	if err := c.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}

	if _, ok := c.state.monitor(1); ok {
		t.Error("monitor 1 still known after the server deleted it")
	}

	if _, ok := c.state.monitor(2); !ok {
		t.Error("monitor 2 unknown")
	}

	if !c.state.maintenance(3) {
		t.Error("maintenance 3 unknown")
	}
}

func TestWaitingCallerGetsTheConnectError(t *testing.T) {
	release := make(chan struct{})

	url := fakeServer(t, func(f *fakeConn) {
		f.open()
		<-release
		f.send("1")
	})

	c := newTestClient(t, Config{URL: url, Timeout: 3 * time.Second})

	first := make(chan error, 1)
	go func() { first <- c.Connect(context.Background()) }()

	untilConnecting(t, c, first)
	second := waitingCaller(t, c)

	close(release)

	if err := <-first; !errors.Is(err, ErrClosed) {
		t.Fatalf("first caller: %v, want ErrClosed", err)
	}

	if err := <-second; err == nil {
		t.Fatal("second caller connected to a server that hung up")
	}
}

func TestReconnectUsesTheToken(t *testing.T) {
	var passwordLogins, tokenLogins atomic.Int32

	url := fakeServer(t, kumaScript(map[string]handlerFunc{
		"login": func(*fakeConn, []json.RawMessage) any {
			passwordLogins.Add(1)

			return map[string]any{"ok": true, "token": "jwt"}
		},
		"loginByToken": func(_ *fakeConn, args []json.RawMessage) any {
			tokenLogins.Add(1)

			var token string
			_ = json.Unmarshal(args[0], &token)

			return map[string]any{"ok": token == "jwt"}
		},
		"getTags": ok(map[string]any{"tags": []any{}}),
	}))

	c := newTestClient(t, testConfig(url))
	ctx := context.Background()

	if _, err := c.Tags(ctx); err != nil {
		t.Fatal(err)
	}

	c.Close()

	if _, err := c.Tags(ctx); err != nil {
		t.Fatal(err)
	}

	if passwordLogins.Load() != 1 || tokenLogins.Load() != 1 {
		t.Fatalf("password logins %d, token logins %d; want 1 and 1", passwordLogins.Load(), tokenLogins.Load())
	}

	// A token the server no longer takes falls back to the password.
	c.Close()
	c.jwt = "stale"

	if _, err := c.Tags(ctx); err != nil {
		t.Fatal(err)
	}

	if passwordLogins.Load() != 2 {
		t.Fatalf("password logins %d, want 2", passwordLogins.Load())
	}
}

func TestNoLoginPrompt(t *testing.T) {
	url := fakeServer(t, func(f *fakeConn) {
		f.open()
		f.serve(nil)
	})

	c := newTestClient(t, testConfig(url))

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	if err := c.Connect(ctx); err == nil || !strings.Contains(err.Error(), "no login prompt") {
		t.Fatalf("err = %v", err)
	}

	url = fakeServer(t, func(f *fakeConn) {
		f.open()
		f.send("1")
	})

	c = newTestClient(t, testConfig(url))
	if err := c.Connect(context.Background()); !errors.Is(err, ErrClosed) {
		t.Fatalf("err = %v, want ErrClosed", err)
	}
}

func TestAnswers(t *testing.T) {
	url := fakeServer(t, kumaScript(map[string]handlerFunc{
		"login":      loginOK(),
		"getTags":    func(*fakeConn, []json.RawMessage) any { return "not an object" },
		"addTag":     refused(""),
		"deleteTag":  func(*fakeConn, []json.RawMessage) any { return map[string]any{"ok": true} },
		"editTag":    refused("tagNotFound"),
		"getMonitor": refused("Cannot read properties of null (reading 'id')"),
		"pauseMonitor": func(*fakeConn, []json.RawMessage) any {
			return map[string]any{"ok": true, "msg": []int{1}}
		},
	}))

	c := newTestClient(t, testConfig(url))
	ctx := context.Background()

	if _, err := c.Tags(ctx); err == nil || !strings.Contains(err.Error(), "decode answer") {
		t.Errorf("Tags: %v", err)
	}

	if _, err := c.AddTag(ctx, Tag{Name: "x"}); err == nil || !strings.Contains(err.Error(), "request refused") {
		t.Errorf("AddTag: %v", err)
	}

	if err := c.EditTag(ctx, Tag{ID: 1}); !errors.Is(err, ErrNotFound) {
		t.Errorf("EditTag: %v, want ErrNotFound", err)
	}

	if _, err := c.GetMonitor(ctx, 7); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetMonitor: %v, want ErrNotFound", err)
	}

	if err := c.PauseMonitor(ctx, 7); err == nil || !strings.Contains(err.Error(), "decode answer") {
		t.Errorf("PauseMonitor: %v", err)
	}

	if err := c.DeleteTag(ctx, 1); err != nil {
		t.Errorf("DeleteTag: %v", err)
	}
}

func TestStatusPageGroupsOverHTTP(t *testing.T) {
	url := fakeServer(t, kumaScript(map[string]handlerFunc{
		"login":         loginOK(),
		"getStatusPage": ok(map[string]any{"config": map[string]any{"slug": "missing"}}),
	}))

	c := newTestClient(t, testConfig(url))

	// The fake serves nothing but Socket.IO: the public data is not found.
	if _, _, err := c.GetStatusPage(context.Background(), "missing"); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("err = %v", err)
	}
}

func TestMessage(t *testing.T) {
	for in, want := range map[string]string{
		"":                   "request refused",
		"authInvalidToken":   "invalid token",
		"  Something broke ": "Something broke",
	} {
		if got := message(in); got != want {
			t.Errorf("message(%q) = %q, want %q", in, got, want)
		}
	}
}

// Until the server sends its API key list again, which it does only after
// answering a delete, the client's own list loses the deleted key and keeps
// the others.
func TestDeletingAnAPIKeyKeepsTheOthers(t *testing.T) {
	url := fakeServer(t, func(f *fakeConn) {
		f.open()
		f.emit("apiKeyList", []map[string]any{{"id": 1}, {"id": 2}})
		f.emit("autoLogin")
		f.serve(map[string]handlerFunc{"deleteAPIKey": ok(nil)})
	})

	c := newTestClient(t, Config{URL: url})

	if err := c.DeleteAPIKey(context.Background(), 1); err != nil {
		t.Fatal(err)
	}

	var ids []int64

	for _, raw := range c.state.list("apiKeyList") {
		var k struct {
			ID int64 `json:"id"`
		}

		if err := json.Unmarshal(raw, &k); err != nil {
			t.Fatal(err)
		}

		ids = append(ids, k.ID)
	}

	if len(ids) != 1 || ids[0] != 2 {
		t.Fatalf("keys left = %v, want [2]", ids)
	}
}
