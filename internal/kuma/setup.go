package kuma

import (
	"context"
	"fmt"
)

// Setup creates the first user of an instance that has none yet, the step
// Uptime Kuma's web interface asks for on first start. It does nothing on an
// instance that has a user.
func Setup(ctx context.Context, cfg Config) error {
	c, err := New(cfg)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()

	prompt := make(chan string, 1)

	s, err := dial(ctx, c.cfg.URL, c.http, c.header, c.onEvent(prompt))
	if err != nil {
		return err
	}
	defer s.close(ErrClosed)

	select {
	case <-prompt:
	case <-s.done:
		return s.err
	case <-ctx.Done():
		return fmt.Errorf("setup: no login prompt from the server: %w", ctx.Err())
	}

	if !c.state.needsSetup() {
		return nil
	}

	var res result
	if err := callInto(ctx, s, &res, "setup", cfg.Username, cfg.Password); err != nil {
		return err
	}

	if !res.OK {
		return &Error{Event: "setup", Message: message(res.Msg)}
	}

	return nil
}
