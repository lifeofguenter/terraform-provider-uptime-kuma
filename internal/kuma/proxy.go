package kuma

import "context"

// ProxyProtocols are the protocols Uptime Kuma accepts for a proxy.
var ProxyProtocols = []string{"http", "https", "socks", "socks5", "socks5h", "socks4"}

// Proxy is a proxy HTTP monitors can send their requests through.
type Proxy struct {
	ID       Int    `json:"id"`
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     Int    `json:"port"`
	Auth     Bool   `json:"auth"`
	Username string `json:"username"`
	Password string `json:"password"`
	Default  Bool   `json:"default"`
}

// Proxies returns every proxy of the user.
func (c *Client) Proxies(ctx context.Context) ([]Proxy, error) {
	if err := c.Connect(ctx); err != nil {
		return nil, err
	}

	return decodeAll[Proxy](c.state.list("proxyList"))
}

// GetProxy returns a proxy, or ErrNotFound.
func (c *Client) GetProxy(ctx context.Context, id int64) (Proxy, error) {
	if err := c.Connect(ctx); err != nil {
		return Proxy{}, err
	}

	return findByID[Proxy](c.state.list("proxyList"), id)
}

// SaveProxy creates the proxy when its ID is 0 and replaces it otherwise.
// applyExisting also sets it on every existing monitor.
func (c *Client) SaveProxy(ctx context.Context, p Proxy, applyExisting bool) (int64, error) {
	payload := map[string]any{
		"protocol":      p.Protocol,
		"host":          p.Host,
		"port":          int64(p.Port),
		"auth":          bool(p.Auth),
		"username":      p.Username,
		"password":      p.Password,
		"active":        true,
		"default":       bool(p.Default),
		"applyExisting": applyExisting,
	}

	var res struct {
		ID Int `json:"id"`
	}

	if err := c.do(ctx, &res, "addProxy", payload, optionalID(int64(p.ID))); err != nil {
		return 0, notFoundIf(err, "proxy not found")
	}

	return int64(res.ID), nil
}

// DeleteProxy deletes a proxy and takes it off every monitor.
func (c *Client) DeleteProxy(ctx context.Context, id int64) error {
	return notFoundIf(c.do(ctx, nil, "deleteProxy", id), "proxy not found")
}
