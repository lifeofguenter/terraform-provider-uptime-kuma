package kuma

import (
	"context"
	"fmt"
	"time"
)

// The format the server stores and compares dates in, in its own time zone.
const sqlDateTime = "2006-01-02 15:04:05"

// APIKey is a key for Uptime Kuma's /metrics endpoint.
type APIKey struct {
	ID          Int     `json:"id"`
	Name        string  `json:"name"`
	Active      Bool    `json:"active"`
	Expires     *string `json:"expires"`
	CreatedDate string  `json:"createdDate"`
	Status      string  `json:"status"`
}

// APIKeys returns every API key of the user. The keys themselves are only
// shown once, when created.
func (c *Client) APIKeys(ctx context.Context) ([]APIKey, error) {
	if err := c.refreshAPIKeys(ctx); err != nil {
		return nil, err
	}

	return decodeAll[APIKey](c.state.list("apiKeyList"))
}

// GetAPIKey returns an API key, or ErrNotFound.
func (c *Client) GetAPIKey(ctx context.Context, id int64) (APIKey, error) {
	if err := c.refreshAPIKeys(ctx); err != nil {
		return APIKey{}, err
	}

	return findByID[APIKey](c.state.list("apiKeyList"), id)
}

// The server sends the list again after turning a key on or off, but only
// after it answered; asking for it gets it before the answer.
func (c *Client) refreshAPIKeys(ctx context.Context) error {
	return c.do(ctx, nil, "getAPIKeyList")
}

// AddAPIKey creates an API key and returns its id and the key, which the
// server does not show again. A nil expires never expires.
func (c *Client) AddAPIKey(ctx context.Context, name string, expires *time.Time, active bool) (int64, string, error) {
	payload := map[string]any{"name": name, "active": active, "expires": nil}

	if expires != nil {
		loc, err := c.ServerLocation(ctx)
		if err != nil {
			return 0, "", err
		}

		payload["expires"] = expires.In(loc).Format(sqlDateTime)
	}

	var res struct {
		Key   string `json:"key"`
		KeyID Int    `json:"keyID"`
	}

	// The server turns API keys on with every new key, and two keys at once
	// on an instance that never had one both try to insert that setting:
	// the second fails after its key was stored.
	c.apiKeyMu.Lock()
	defer c.apiKeyMu.Unlock()

	if err := c.do(ctx, &res, "addAPIKey", payload); err != nil {
		return 0, "", err
	}

	return int64(res.KeyID), res.Key, nil
}

// SetAPIKeyActive turns an API key on or off.
func (c *Client) SetAPIKeyActive(ctx context.Context, id int64, active bool) error {
	event := "disableAPIKey"
	if active {
		event = "enableAPIKey"
	}

	return c.do(ctx, nil, event, id)
}

// DeleteAPIKey deletes an API key.
func (c *Client) DeleteAPIKey(ctx context.Context, id int64) error {
	if err := c.do(ctx, nil, "deleteAPIKey", id); err != nil {
		return err
	}

	// The server sends the new list only after its answer.
	c.state.removeFromList("apiKeyList", id)

	return nil
}

// ParseServerTime reads a date the server stores in its own time zone.
func (c *Client) ParseServerTime(ctx context.Context, s string) (time.Time, error) {
	loc, err := c.ServerLocation(ctx)
	if err != nil {
		return time.Time{}, err
	}

	return parseLocalTime(s, loc)
}

// The layouts dates without a zone come back in: as stored by SQLite and as
// Uptime Kuma's date pickers send them.
var localLayouts = []string{
	sqlDateTime,
	"2006-01-02T15:04:05",
	"2006-01-02 15:04",
	"2006-01-02T15:04",
}

// parseLocalTime reads a date in loc, unless it names its own zone (MariaDB
// dates arrive as UTC timestamps).
func parseLocalTime(s string, loc *time.Location) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}

	for _, layout := range localLayouts {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, nil
		}
	}

	return time.Time{}, fmt.Errorf("unknown date format %q", s)
}
