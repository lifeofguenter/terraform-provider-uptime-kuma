package kuma

import "context"

// DockerHost is a Docker daemon docker monitors look containers up on.
type DockerHost struct {
	ID           Int    `json:"id"`
	Name         string `json:"name"`
	DockerType   string `json:"dockerType"`
	DockerDaemon string `json:"dockerDaemon"`
}

// DockerHosts returns every Docker host of the user.
func (c *Client) DockerHosts(ctx context.Context) ([]DockerHost, error) {
	if err := c.Connect(ctx); err != nil {
		return nil, err
	}

	return decodeAll[DockerHost](c.state.list("dockerHostList"))
}

// GetDockerHost returns a Docker host, or ErrNotFound.
func (c *Client) GetDockerHost(ctx context.Context, id int64) (DockerHost, error) {
	if err := c.Connect(ctx); err != nil {
		return DockerHost{}, err
	}

	return findByID[DockerHost](c.state.list("dockerHostList"), id)
}

// SaveDockerHost creates the Docker host when its ID is 0 and replaces it
// otherwise.
func (c *Client) SaveDockerHost(ctx context.Context, h DockerHost) (int64, error) {
	payload := map[string]any{
		"name":         h.Name,
		"dockerType":   h.DockerType,
		"dockerDaemon": h.DockerDaemon,
	}

	var res struct {
		ID Int `json:"id"`
	}

	if err := c.do(ctx, &res, "addDockerHost", payload, optionalID(int64(h.ID))); err != nil {
		return 0, notFoundIf(err, "docker host not found")
	}

	return int64(res.ID), nil
}

// DeleteDockerHost deletes a Docker host and takes it off every monitor.
func (c *Client) DeleteDockerHost(ctx context.Context, id int64) error {
	return notFoundIf(c.do(ctx, nil, "deleteDockerHost", id), "docker host not found")
}
