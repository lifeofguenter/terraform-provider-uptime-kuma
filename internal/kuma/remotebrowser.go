package kuma

import "context"

// RemoteBrowser is a Chrome DevTools endpoint real-browser monitors can use
// instead of the browser on the server.
type RemoteBrowser struct {
	ID   Int    `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// RemoteBrowsers returns every remote browser of the user.
func (c *Client) RemoteBrowsers(ctx context.Context) ([]RemoteBrowser, error) {
	if err := c.Connect(ctx); err != nil {
		return nil, err
	}

	return decodeAll[RemoteBrowser](c.state.list("remoteBrowserList"))
}

// GetRemoteBrowser returns a remote browser, or ErrNotFound.
func (c *Client) GetRemoteBrowser(ctx context.Context, id int64) (RemoteBrowser, error) {
	if err := c.Connect(ctx); err != nil {
		return RemoteBrowser{}, err
	}

	return findByID[RemoteBrowser](c.state.list("remoteBrowserList"), id)
}

// SaveRemoteBrowser creates the remote browser when its ID is 0 and replaces
// it otherwise.
func (c *Client) SaveRemoteBrowser(ctx context.Context, b RemoteBrowser) (int64, error) {
	payload := map[string]any{"name": b.Name, "url": b.URL}

	var res struct {
		ID Int `json:"id"`
	}

	if err := c.do(ctx, &res, "addRemoteBrowser", payload, optionalID(int64(b.ID))); err != nil {
		return 0, notFoundIf(err, "Remote browser not found")
	}

	return int64(res.ID), nil
}

// DeleteRemoteBrowser deletes a remote browser.
func (c *Client) DeleteRemoteBrowser(ctx context.Context, id int64) error {
	return notFoundIf(c.do(ctx, nil, "deleteRemoteBrowser", id), "Remote browser not found")
}
