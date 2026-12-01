package kuma

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestSocketURL(t *testing.T) {
	tests := map[string]string{
		"http://kuma:3001":             "ws://kuma:3001/socket.io/?EIO=4&transport=websocket",
		"https://kuma.example.com/":    "wss://kuma.example.com/socket.io/?EIO=4&transport=websocket",
		"https://example.com/kuma":     "wss://example.com/kuma/socket.io/?EIO=4&transport=websocket",
		"http://kuma?x=1#frag":         "ws://kuma/socket.io/?EIO=4&transport=websocket",
		"https://kuma.example.com:443": "wss://kuma.example.com:443/socket.io/?EIO=4&transport=websocket",
	}

	for in, want := range tests {
		got, err := socketURL(in)
		if err != nil || got != want {
			t.Errorf("socketURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}

	for _, bad := range []string{"", "kuma:3001", "ftp://kuma", "ws://kuma", "http://", "http://[::1"} {
		if _, err := socketURL(bad); err == nil {
			t.Errorf("socketURL(%q) succeeded", bad)
		}
	}
}

func dialFake(t *testing.T, script func(f *fakeConn), onEvent eventFunc) (*socket, error) {
	t.Helper()

	url := fakeServer(t, script)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	s, err := dial(ctx, url, http.DefaultClient, nil, onEvent)
	if err == nil {
		t.Cleanup(func() { s.close(ErrClosed) })
	}

	return s, err
}

func TestDialHandshakeErrors(t *testing.T) {
	tests := map[string]struct {
		script func(f *fakeConn)
		want   string
	}{
		"not an open packet": {
			script: func(f *fakeConn) { f.send("40") },
			want:   "unexpected first packet",
		},
		"invalid open packet": {
			script: func(f *fakeConn) { f.send("0{") },
			want:   "invalid open packet",
		},
		"namespace refused": {
			script: func(f *fakeConn) {
				f.send(`0{"pingInterval":1000,"pingTimeout":1000}`)
				f.recv()
				f.send(`44{"message":"not allowed"}`)
			},
			want: `refused: {"message":"not allowed"}`,
		},
		"unexpected packet": {
			script: func(f *fakeConn) {
				f.send(`0{"pingInterval":1000,"pingTimeout":1000}`)
				f.recv()
				f.send(`42["hello"]`)
			},
			want: "unexpected packet",
		},
		"binary message": {
			script: func(f *fakeConn) {
				ctx := context.Background()
				_ = f.conn.Write(ctx, websocket.MessageBinary, []byte{1})
			},
			want: "unexpected binary message",
		},
		"closed during handshake": {
			script: func(f *fakeConn) {
				f.send(`0{"pingInterval":1000,"pingTimeout":1000}`)
				f.recv()
			},
			want: "connect to",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := dialFake(t, tt.script, nil)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestDialNotSocketIO(t *testing.T) {
	url := fakeServer(t, func(*fakeConn) {})

	_, err := dial(context.Background(), url+"/elsewhere", http.DefaultClient, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("err = %v, want HTTP 404", err)
	}

	_, err = dial(context.Background(), "http://127.0.0.1:1", http.DefaultClient, nil, nil)
	if err == nil {
		t.Fatal("dial to a closed port succeeded")
	}

	if _, err := dial(context.Background(), "ftp://x", http.DefaultClient, nil, nil); err == nil {
		t.Fatal("dial to an ftp address succeeded")
	}
}

func TestPingsAreAnswered(t *testing.T) {
	pongs := make(chan string, 2)

	_, err := dialFake(t, func(f *fakeConn) {
		f.send(`0{"pingInterval":1000,"pingTimeout":1000}`)
		f.recv()
		f.send("2") // during the handshake

		msg, _ := f.recv()
		pongs <- msg

		f.send(`40{"sid":"n"}`)
		f.send("6") // noop
		f.send("3") // stray pong
		f.send("")
		f.send("2") // after the handshake

		msg, _ = f.recv()
		pongs <- msg

		f.recv()
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	for range 2 {
		select {
		case msg := <-pongs:
			if msg != "3" {
				t.Fatalf("answer to ping = %q, want 3", msg)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("ping not answered")
		}
	}
}

func TestEventsReachTheHandler(t *testing.T) {
	var (
		mu     sync.Mutex
		events []string
	)

	done := make(chan struct{})

	s, err := dialFake(t, func(f *fakeConn) {
		f.open()
		f.send(`42["first",1]`)
		f.send(`42[]`)                  // no event name: ignored
		f.send(`45-["binary",{}]`)      // binary: not used by Uptime Kuma, ignored
		f.send(`4299["asks-ack",true]`) // the client never acknowledges
		f.send(`42["last"]`)
		// Open until the test is over: a hang-up once "last" is handled
		// would race the check below for it.
		<-f.t.Context().Done()
	}, func(event string, args []json.RawMessage) {
		mu.Lock()
		events = append(events, event+":"+itoa(len(args)))
		mu.Unlock()

		if event == "last" {
			close(done)
		}
	})
	if err != nil {
		t.Fatal(err)
	}

	select {
	case <-done:
	case <-s.done:
		t.Fatalf("closed: %v", s.err)
	case <-time.After(3 * time.Second):
		t.Fatal("events did not arrive")
	}

	mu.Lock()
	defer mu.Unlock()

	if got := strings.Join(events, " "); got != "first:1 asks-ack:1 last:0" {
		t.Fatalf("events = %q", got)
	}
}

func TestBrokenPacketsCloseTheConnection(t *testing.T) {
	for name, packet := range map[string]string{
		"server close":       "1",
		"unknown type":       "9",
		"empty packet":       "4",
		"disconnect":         "41",
		"connect error":      `44{"message":"bye"}`,
		"invalid payload":    "42[",
		"event name number":  "42[1]",
		"ack without id":     `43["x"]`,
		"ack with bad id":    `4399999999999999999999["x"]`,
		"no ping in time":    "",
		"binary after start": "binary",
	} {
		t.Run(name, func(t *testing.T) {
			s, err := dialFake(t, func(f *fakeConn) {
				f.open()

				switch packet {
				case "":
					// Silence: the client gives up after pingInterval + pingTimeout.
				case "binary":
					_ = f.conn.Write(context.Background(), websocket.MessageBinary, []byte{1})
				default:
					f.send(packet)
				}

				f.recv()
			}, nil)
			if err != nil {
				t.Fatal(err)
			}

			select {
			case <-s.done:
			case <-time.After(3 * time.Second):
				t.Fatal("connection still open")
			}

			if !errors.Is(s.err, ErrClosed) {
				t.Fatalf("err = %v, want ErrClosed", s.err)
			}

			if _, err := s.call(context.Background(), "late"); !errors.Is(err, ErrClosed) {
				t.Fatalf("call after close: %v, want ErrClosed", err)
			}
		})
	}
}

func TestCallTimesOutAndForgetsTheAck(t *testing.T) {
	s, err := dialFake(t, func(f *fakeConn) {
		f.open()
		f.serve(nil)
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	if _, err := s.call(ctx, "unanswered"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}

	s.mu.Lock()
	pending := len(s.acks)
	s.mu.Unlock()

	if pending != 0 {
		t.Fatalf("%d acknowledgements still waited for", pending)
	}
}

func TestCallFailsWhenTheConnectionDrops(t *testing.T) {
	s, err := dialFake(t, func(f *fakeConn) {
		f.open()
		f.recv() // the call
		f.send("1")
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.call(context.Background(), "dropped"); !errors.Is(err, ErrClosed) {
		t.Fatalf("err = %v, want ErrClosed", err)
	}
}

func TestCallCannotEncode(t *testing.T) {
	s, err := dialFake(t, func(f *fakeConn) {
		f.open()
		f.serve(nil)
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.call(context.Background(), "bad", make(chan int)); err == nil {
		t.Fatal("call with an argument JSON cannot hold succeeded")
	}

	s.close(ErrClosed)

	if err := s.write(context.Background(), "x"); err == nil {
		t.Fatal("write after close succeeded")
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("short"); got != "short" {
		t.Fatalf("truncate(short) = %q", got)
	}

	if got := truncate(strings.Repeat("x", 300)); len(got) != 203 || !strings.HasSuffix(got, "...") {
		t.Fatalf("truncate(300 x) = %d characters", len(got))
	}
}
