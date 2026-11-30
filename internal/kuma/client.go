// Package kuma is a client for the Socket.IO API of Uptime Kuma 2.
//
// Uptime Kuma has no REST API for its configuration: its own web interface
// reads and changes everything over Socket.IO, after logging in with the
// user's name and password. API keys only open the Prometheus /metrics
// endpoint. This client speaks the same events as the web interface.
package kuma

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// DefaultTimeout bounds a single call when Config.Timeout is zero.
const DefaultTimeout = 60 * time.Second

// ErrNotFound is returned when the object asked for does not exist.
var ErrNotFound = errors.New("not found")

// Config holds what a Client needs to reach and log in to Uptime Kuma.
type Config struct {
	// URL is the address of the instance, e.g. https://status.example.com.
	URL string
	// Username and Password log in. Both may be empty when the instance has
	// authentication disabled.
	Username string
	Password string
	// TOTPSecret is the base32 secret of the user's two-factor
	// authentication, used to answer the server's request for a token.
	TOTPSecret string
	// Headers are sent with the connection request, e.g. for a reverse proxy
	// in front of the instance.
	Headers map[string]string
	// InsecureSkipVerify accepts any TLS certificate.
	InsecureSkipVerify bool
	// Timeout bounds every call; DefaultTimeout when zero.
	Timeout time.Duration
}

// Error is a call the server answered with ok: false.
type Error struct {
	Event   string
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Event, e.Message)
}

// Client talks to one Uptime Kuma instance. It connects on first use, keeps
// the connection open, and reconnects when it has dropped. A Client is safe
// for concurrent use.
type Client struct {
	cfg     Config
	base    *url.URL
	totpKey []byte
	http    *http.Client
	header  http.Header

	mu         sync.Mutex
	sock       *socket
	connecting chan struct{}
	connectErr error

	// Only touched by connect, of which one runs at a time.
	jwt string

	apiKeyMu sync.Mutex

	state *state
}

// New checks the configuration and returns a Client. It does not connect.
func New(cfg Config) (*Client, error) {
	base, err := parseBase(cfg.URL)
	if err != nil {
		return nil, err
	}

	if (cfg.Username == "") != (cfg.Password == "") {
		return nil, errors.New("username and password must be set together")
	}

	var totpKey []byte

	if cfg.TOTPSecret != "" {
		if totpKey, err = decodeTOTPSecret(cfg.TOTPSecret); err != nil {
			return nil, err
		}
	}

	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.InsecureSkipVerify {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // asked for in the configuration
	}

	header := http.Header{}
	for k, v := range cfg.Headers {
		header.Set(k, v)
	}

	return &Client{
		cfg:     cfg,
		base:    base,
		totpKey: totpKey,
		http:    &http.Client{Transport: transport},
		header:  header,
		state:   newState(),
	}, nil
}

// Connect opens the connection and logs in, unless that already happened.
func (c *Client) Connect(ctx context.Context) error {
	_, err := c.socket(ctx)

	return err
}

// Close ends the connection. A later call connects again.
func (c *Client) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.sock != nil {
		c.sock.close(ErrClosed)
		c.sock = nil
	}
}

func (c *Client) socket(ctx context.Context) (*socket, error) {
	for {
		c.mu.Lock()

		if c.sock != nil && !c.sock.isClosed() {
			s := c.sock
			c.mu.Unlock()

			return s, nil
		}

		// One connection attempt at a time; the others wait for it, but no
		// longer than their own context allows.
		if wait := c.connecting; wait != nil {
			c.mu.Unlock()

			select {
			case <-wait:
				c.mu.Lock()
				err := c.connectErr
				c.mu.Unlock()

				if err != nil {
					return nil, err
				}

				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}

		done := make(chan struct{})
		c.connecting = done
		c.mu.Unlock()

		connectCtx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
		s, err := c.connect(connectCtx)
		cancel()

		c.mu.Lock()
		c.connecting = nil
		c.connectErr = err

		if err == nil {
			c.sock = s
		}

		close(done)
		c.mu.Unlock()

		return s, err
	}
}

// connect dials and logs in. Only one runs at a time.
func (c *Client) connect(ctx context.Context) (*socket, error) {
	prompt := make(chan string, 1)

	c.state.resetSetup()

	s, err := dial(ctx, c.cfg.URL, c.http, c.header, c.onEvent(prompt))
	if err != nil {
		return nil, err
	}

	// The server registers its event handlers after the connection is up and
	// then asks for a login, or logs in by itself when authentication is
	// off. An event sent before that question is dropped.
	var ev string
	select {
	case ev = <-prompt:
	case <-s.done:
		return nil, s.err
	case <-ctx.Done():
		s.close(ErrClosed)

		return nil, fmt.Errorf("connect to %s: no login prompt from the server: %w", c.cfg.URL, ctx.Err())
	}

	if ev == "autoLogin" {
		return s, nil
	}

	if err := c.login(ctx, s); err != nil {
		s.close(ErrClosed)

		return nil, err
	}

	return s, nil
}

type loginResult struct {
	OK            bool   `json:"ok"`
	Msg           string `json:"msg"`
	Token         string `json:"token"`
	TokenRequired bool   `json:"tokenRequired"`
}

func (c *Client) login(ctx context.Context, s *socket) error {
	// A token from an earlier login does not count against the server's
	// login rate limit, so a reconnect tries it first.
	if c.jwt != "" {
		var res loginResult
		if err := callInto(ctx, s, &res, "loginByToken", c.jwt); err != nil {
			return err
		}

		if res.OK {
			return nil
		}

		c.jwt = ""
	}

	if c.state.needsSetup() {
		return errors.New("login: Uptime Kuma has no user yet, finish its setup first")
	}

	if c.cfg.Username == "" {
		return errors.New("login: Uptime Kuma asks for a login, set username and password")
	}

	creds := map[string]any{"username": c.cfg.Username, "password": c.cfg.Password}

	var res loginResult
	if err := callInto(ctx, s, &res, "login", creds); err != nil {
		return err
	}

	if res.TokenRequired {
		if c.totpKey == nil {
			return errors.New("login: the user has two-factor authentication on, set totp_secret")
		}

		// The server takes the codes of the windows next to the current one
		// too, but not the code it accepted last: a login moments after
		// another one, a plan followed by an apply, gets in with the next
		// window's code.
		now := time.Now()
		for _, t := range []time.Time{now, now.Add(30 * time.Second)} {
			creds["token"] = totp(c.totpKey, t)
			res = loginResult{}

			if err := callInto(ctx, s, &res, "login", creds); err != nil {
				return err
			}

			if res.OK || res.Msg != "authInvalidToken" {
				break
			}
		}
	}

	if !res.OK {
		return &Error{Event: "login", Message: message(res.Msg)}
	}

	c.jwt = res.Token

	return nil
}

func (c *Client) onEvent(prompt chan<- string) eventFunc {
	return func(event string, args []json.RawMessage) {
		switch event {
		case "loginRequired", "autoLogin":
			select {
			case prompt <- event:
			default:
			}
		default:
			c.state.apply(event, args)
		}
	}
}

// first returns the first argument of an answer, which is all the server
// sends back.
func first(event string, res []json.RawMessage, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}

	if len(res) == 0 {
		return nil, fmt.Errorf("%s: empty answer", event)
	}

	return res[0], nil
}

func decode(event string, raw json.RawMessage, out any) error {
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%s: decode answer: %w", event, err)
	}

	return nil
}

func callInto(ctx context.Context, s *socket, out any, event string, args ...any) error {
	res, err := s.call(ctx, event, args...)

	raw, err := first(event, res, err)
	if err != nil {
		return err
	}

	return decode(event, raw, out)
}

// call emits an event and returns the first argument of the answer.
func (c *Client) call(ctx context.Context, event string, args ...any) (json.RawMessage, error) {
	s, err := c.socket(ctx)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()

	res, err := s.call(ctx, event, args...)

	return first(event, res, err)
}

type result struct {
	OK  bool   `json:"ok"`
	Msg string `json:"msg"`
}

// do emits an event, fails on an answer without ok: true and decodes the
// answer into out unless out is nil.
func (c *Client) do(ctx context.Context, out any, event string, args ...any) error {
	raw, err := c.call(ctx, event, args...)
	if err != nil {
		return err
	}

	var res result
	if err := decode(event, raw, &res); err != nil {
		return err
	}

	if !res.OK {
		return &Error{Event: event, Message: message(res.Msg)}
	}

	if out == nil {
		return nil
	}

	return decode(event, raw, out)
}

// Uptime Kuma answers with translation keys where its web interface shows a
// translated text.
var messages = map[string]string{
	"authIncorrectCreds":        "incorrect username or password",
	"authInvalidToken":          "invalid token",
	"authUserInactiveOrDeleted": "user is inactive or deleted",
	"passwordTooWeak":           "password is too weak",
	"tagNotFound":               "tag not found",
}

func message(msg string) string {
	if m, ok := messages[msg]; ok {
		return m
	}

	if msg == "" {
		return "request refused"
	}

	return strings.TrimSpace(msg)
}

// Info is what the server tells about itself.
type Info struct {
	Version        string `json:"version"`
	ServerTimezone string `json:"serverTimezone"`
	PrimaryBaseURL string `json:"primaryBaseURL"`
}

// Info returns what the server sent about itself at login.
func (c *Client) Info(ctx context.Context) (Info, error) {
	if err := c.Connect(ctx); err != nil {
		return Info{}, err
	}

	return c.state.getInfo(), nil
}

// ServerLocation returns the time zone the server runs in, UTC when it did
// not say or the zone is unknown here.
func (c *Client) ServerLocation(ctx context.Context) (*time.Location, error) {
	info, err := c.Info(ctx)
	if err != nil {
		return nil, err
	}

	return LocationOrUTC(info.ServerTimezone), nil
}

// LocationOrUTC returns the named time zone, UTC for an empty name or one
// this system does not know.
func LocationOrUTC(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}

	return loc
}
