package kuma

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
)

// Notification is a way to send alerts: Slack, e-mail, a webhook and about
// a hundred more. Config holds the settings of its type, under the names
// Uptime Kuma's notification form uses.
type Notification struct {
	ID        int64
	Name      string
	Type      string
	IsDefault bool
	Config    map[string]json.RawMessage
}

// Keys of a stored notification that are not settings of its type.
var notificationMetaKeys = []string{"id", "name", "type", "isDefault", "applyExisting", "active", "userId", "user_id"}

type notificationRow struct {
	ID     Int    `json:"id"`
	Name   string `json:"name"`
	Config string `json:"config"`
}

func (r notificationRow) decode() (Notification, error) {
	n := Notification{ID: int64(r.ID), Name: r.Name, Config: map[string]json.RawMessage{}}

	if r.Config != "" {
		if err := json.Unmarshal([]byte(r.Config), &n.Config); err != nil {
			return Notification{}, fmt.Errorf("notification %d: invalid config: %w", n.ID, err)
		}
	}

	_ = json.Unmarshal(n.Config["type"], &n.Type)

	var isDefault Bool
	_ = json.Unmarshal(n.Config["isDefault"], &isDefault)
	n.IsDefault = bool(isDefault)

	for _, k := range notificationMetaKeys {
		delete(n.Config, k)
	}

	return n, nil
}

// Notifications returns every notification of the user.
func (c *Client) Notifications(ctx context.Context) ([]Notification, error) {
	if err := c.Connect(ctx); err != nil {
		return nil, err
	}

	rows, err := decodeAll[notificationRow](c.state.list("notificationList"))
	if err != nil {
		return nil, err
	}

	out := make([]Notification, 0, len(rows))

	for _, r := range rows {
		n, err := r.decode()
		if err != nil {
			return nil, err
		}

		out = append(out, n)
	}

	return out, nil
}

// GetNotification returns a notification, or ErrNotFound.
func (c *Client) GetNotification(ctx context.Context, id int64) (Notification, error) {
	if err := c.Connect(ctx); err != nil {
		return Notification{}, err
	}

	row, err := findByID[notificationRow](c.state.list("notificationList"), id)
	if err != nil {
		return Notification{}, err
	}

	return row.decode()
}

// SaveNotification creates the notification when its ID is 0 and replaces it
// otherwise. applyExisting also turns it on for every existing monitor.
func (c *Client) SaveNotification(ctx context.Context, n Notification, applyExisting bool) (int64, error) {
	payload := make(map[string]any, len(n.Config)+4)
	for k, v := range n.Config {
		payload[k] = v
	}

	maps.Copy(payload, map[string]any{
		"name":          n.Name,
		"type":          n.Type,
		"isDefault":     n.IsDefault,
		"applyExisting": applyExisting,
	})

	var res struct {
		ID Int `json:"id"`
	}

	if err := c.do(ctx, &res, "addNotification", payload, optionalID(n.ID)); err != nil {
		return 0, notFoundIf(err, "notification not found")
	}

	return int64(res.ID), nil
}

// DeleteNotification deletes a notification.
func (c *Client) DeleteNotification(ctx context.Context, id int64) error {
	return notFoundIf(c.do(ctx, nil, "deleteNotification", id), "notification not found")
}

// notFoundIf turns the server's not found message into ErrNotFound. The
// server is not consistent in its capitals.
func notFoundIf(err error, msg string) error {
	if kerr, ok := err.(*Error); ok && strings.EqualFold(kerr.Message, msg) {
		return ErrNotFound
	}

	return err
}
