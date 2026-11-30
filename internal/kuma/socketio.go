package kuma

// A Socket.IO client for what Uptime Kuma's API uses: events and
// acknowledgements on the main namespace, over the WebSocket transport
// (Engine.IO protocol 4, Socket.IO protocol 5). No long-polling, no binary
// packets and no other namespaces: the server never sends them to this client.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Engine.IO packet types.
const (
	eioOpen    = '0'
	eioClose   = '1'
	eioPing    = '2'
	eioPong    = '3'
	eioMessage = '4'
	eioNoop    = '6'
)

// Socket.IO packet types.
const (
	sioConnect      = '0'
	sioDisconnect   = '1'
	sioEvent        = '2'
	sioAck          = '3'
	sioConnectError = '4'
)

// Monitor and status page lists easily pass the library's 32 KiB default.
const readLimit = 64 << 20

// ErrClosed is returned for a call on a connection that has gone away.
var ErrClosed = errors.New("connection to Uptime Kuma closed")

type eventFunc func(event string, args []json.RawMessage)

type socket struct {
	conn    wsConn
	onEvent eventFunc

	// The server pings every pingInterval and gives up after pingTimeout
	// without an answer; no ping in their sum means the server is gone.
	idle time.Duration

	mu     sync.Mutex
	nextID uint64
	acks   map[uint64]chan []json.RawMessage

	done      chan struct{}
	closeOnce sync.Once
	err       error
}

// parseBase reads the address of an Uptime Kuma instance.
func parseBase(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid URL %q: %w", raw, err)
	}

	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("invalid URL %q: scheme must be http or https", raw)
	}

	if u.Host == "" {
		return nil, fmt.Errorf("invalid URL %q: no host", raw)
	}

	u.Path = strings.TrimSuffix(u.Path, "/")
	u.RawQuery = ""
	u.Fragment = ""

	return u, nil
}

// endpoint returns the address of path on the instance.
func endpoint(base *url.URL, path string) *url.URL {
	u := *base
	u.Path += path

	return &u
}

// socketURL turns the address of an Uptime Kuma instance into the address of
// its Socket.IO endpoint.
func socketURL(base string) (string, error) {
	b, err := parseBase(base)
	if err != nil {
		return "", err
	}

	u := endpoint(b, "/socket.io/")
	u.Scheme = "ws" + strings.TrimPrefix(u.Scheme, "http")
	u.RawQuery = url.Values{"EIO": {"4"}, "transport": {"websocket"}}.Encode()

	return u.String(), nil
}

// dial opens the connection and joins the main namespace. onEvent runs on
// the reader goroutine, in the order the server sent the events, and before
// the acknowledgement of any call answered after them.
func dial(ctx context.Context, base string, httpClient *http.Client, header http.Header, onEvent eventFunc) (*socket, error) {
	endpoint, err := socketURL(base)
	if err != nil {
		return nil, err
	}

	conn, resp, err := websocket.Dial(ctx, endpoint, &websocket.DialOptions{
		HTTPClient: httpClient,
		HTTPHeader: header,
	})
	if err != nil {
		if resp != nil {
			return nil, fmt.Errorf("connect to %s: HTTP %d: %w", base, resp.StatusCode, err)
		}

		return nil, fmt.Errorf("connect to %s: %w", base, err)
	}

	conn.SetReadLimit(readLimit)

	s, err := open(ctx, conn, onEvent)
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", base, err)
	}

	return s, nil
}

// wsConn is what the socket uses of a WebSocket connection. Tests put a
// connection that fails on demand in its place.
type wsConn interface {
	Read(ctx context.Context) (websocket.MessageType, []byte, error)
	Write(ctx context.Context, typ websocket.MessageType, p []byte) error
	Close(code websocket.StatusCode, reason string) error
}

// open does the handshake on a connected WebSocket and starts reading.
func open(ctx context.Context, conn wsConn, onEvent eventFunc) (*socket, error) {
	s := &socket{
		conn:    conn,
		onEvent: onEvent,
		acks:    map[uint64]chan []json.RawMessage{},
		done:    make(chan struct{}),
	}

	if err := s.handshake(ctx); err != nil {
		_ = conn.Close(websocket.StatusProtocolError, "handshake failed")

		return nil, err
	}

	go s.readLoop()

	return s, nil
}

func (s *socket) handshake(ctx context.Context) error {
	msg, err := s.read(ctx)
	if err != nil {
		return err
	}

	if len(msg) == 0 || msg[0] != eioOpen {
		return fmt.Errorf("unexpected first packet %q", truncate(msg))
	}

	var open struct {
		PingInterval int `json:"pingInterval"`
		PingTimeout  int `json:"pingTimeout"`
	}

	if err := json.Unmarshal([]byte(msg[1:]), &open); err != nil {
		return fmt.Errorf("invalid open packet: %w", err)
	}

	s.idle = time.Duration(open.PingInterval+open.PingTimeout) * time.Millisecond
	if s.idle <= 0 {
		s.idle = 45 * time.Second
	}

	if err := s.write(ctx, string([]byte{eioMessage, sioConnect})); err != nil {
		return err
	}

	for {
		msg, err := s.read(ctx)
		if err != nil {
			return err
		}

		switch {
		case msg == string(eioPing):
			if err := s.write(ctx, string(eioPong)); err != nil {
				return err
			}
		case strings.HasPrefix(msg, string([]byte{eioMessage, sioConnect})):
			return nil
		case strings.HasPrefix(msg, string([]byte{eioMessage, sioConnectError})):
			return fmt.Errorf("refused: %s", msg[2:])
		default:
			return fmt.Errorf("unexpected packet %q", truncate(msg))
		}
	}
}

func (s *socket) read(ctx context.Context) (string, error) {
	typ, data, err := s.conn.Read(ctx)
	if err != nil {
		return "", err
	}

	if typ != websocket.MessageText {
		return "", errors.New("unexpected binary message")
	}

	return string(data), nil
}

func (s *socket) write(ctx context.Context, msg string) error {
	return s.conn.Write(ctx, websocket.MessageText, []byte(msg))
}

func (s *socket) readLoop() {
	for {
		ctx, cancel := context.WithTimeout(context.Background(), s.idle)
		msg, err := s.read(ctx)
		cancel()

		if err != nil {
			s.close(fmt.Errorf("%w: %w", ErrClosed, err))

			return
		}

		if err := s.handle(msg); err != nil {
			s.close(fmt.Errorf("%w: %w", ErrClosed, err))

			return
		}
	}
}

func (s *socket) handle(msg string) error {
	if msg == "" {
		return nil
	}

	switch msg[0] {
	case eioPing:
		ctx, cancel := context.WithTimeout(context.Background(), s.idle)
		defer cancel()

		return s.write(ctx, string(eioPong))
	case eioClose:
		return errors.New("closed by server")
	case eioNoop, eioPong:
		return nil
	case eioMessage:
		return s.handlePacket(msg[1:])
	default:
		return fmt.Errorf("unexpected packet %q", truncate(msg))
	}
}

func (s *socket) handlePacket(pkt string) error {
	if pkt == "" {
		return errors.New("empty packet")
	}

	typ, rest := pkt[0], pkt[1:]

	switch typ {
	case sioEvent, sioAck:
	case sioDisconnect:
		return errors.New("disconnected by server")
	case sioConnectError:
		return fmt.Errorf("refused: %s", rest)
	default:
		// Binary and namespace packets: Uptime Kuma does not send them.
		return nil
	}

	// The acknowledgement id, if any, is the run of digits before the payload.
	i := 0
	for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
		i++
	}

	idText, payload := rest[:i], rest[i:]

	var args []json.RawMessage
	if err := json.Unmarshal([]byte(payload), &args); err != nil {
		return fmt.Errorf("invalid payload %q: %w", truncate(pkt), err)
	}

	if typ == sioAck {
		id, err := strconv.ParseUint(idText, 10, 64)
		if err != nil {
			return fmt.Errorf("invalid acknowledgement %q", truncate(pkt))
		}

		s.mu.Lock()
		ch, ok := s.acks[id]
		delete(s.acks, id)
		s.mu.Unlock()

		if ok {
			ch <- args
		}

		return nil
	}

	if len(args) == 0 {
		return nil
	}

	var event string
	if err := json.Unmarshal(args[0], &event); err != nil {
		return fmt.Errorf("invalid event name in %q", truncate(pkt))
	}

	if s.onEvent != nil {
		s.onEvent(event, args[1:])
	}

	return nil
}

// call emits an event and waits for the server's acknowledgement.
func (s *socket) call(ctx context.Context, event string, args ...any) ([]json.RawMessage, error) {
	payload, err := json.Marshal(append([]any{event}, args...))
	if err != nil {
		return nil, fmt.Errorf("%s: encode arguments: %w", event, err)
	}

	ch := make(chan []json.RawMessage, 1)

	s.mu.Lock()
	if s.isClosed() {
		s.mu.Unlock()

		return nil, s.err
	}

	id := s.nextID
	s.nextID++
	s.acks[id] = ch
	s.mu.Unlock()

	msg := string([]byte{eioMessage, sioEvent}) + strconv.FormatUint(id, 10) + string(payload)
	if err := s.write(ctx, msg); err != nil {
		s.forget(id)

		return nil, fmt.Errorf("%s: %w", event, err)
	}

	select {
	case res := <-ch:
		return res, nil
	case <-ctx.Done():
		s.forget(id)

		return nil, fmt.Errorf("%s: no answer: %w", event, ctx.Err())
	case <-s.done:
		return nil, fmt.Errorf("%s: %w", event, s.err)
	}
}

func (s *socket) forget(id uint64) {
	s.mu.Lock()
	delete(s.acks, id)
	s.mu.Unlock()
}

func (s *socket) isClosed() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

func (s *socket) close(err error) {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.err = err
		close(s.done)
		s.mu.Unlock()

		_ = s.conn.Close(websocket.StatusNormalClosure, "")
	})
}

func truncate(s string) string {
	const max = 200
	if len(s) > max {
		return s[:max] + "..."
	}

	return s
}
