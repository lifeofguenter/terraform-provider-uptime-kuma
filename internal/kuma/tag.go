package kuma

import "context"

// Tag is a label monitors can carry, with a value per monitor.
type Tag struct {
	ID    Int    `json:"id,omitempty"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

// Tags returns every tag.
func (c *Client) Tags(ctx context.Context) ([]Tag, error) {
	var res struct {
		Tags []Tag `json:"tags"`
	}

	if err := c.do(ctx, &res, "getTags"); err != nil {
		return nil, err
	}

	return res.Tags, nil
}

// GetTag returns a tag, or ErrNotFound.
func (c *Client) GetTag(ctx context.Context, id int64) (Tag, error) {
	tags, err := c.Tags(ctx)
	if err != nil {
		return Tag{}, err
	}

	for _, t := range tags {
		if int64(t.ID) == id {
			return t, nil
		}
	}

	return Tag{}, ErrNotFound
}

// AddTag creates a tag.
func (c *Client) AddTag(ctx context.Context, t Tag) (Tag, error) {
	var res struct {
		Tag Tag `json:"tag"`
	}

	t.ID = 0
	if err := c.do(ctx, &res, "addTag", t); err != nil {
		return Tag{}, err
	}

	return res.Tag, nil
}

// EditTag changes a tag's name and colour.
func (c *Client) EditTag(ctx context.Context, t Tag) error {
	if err := c.do(ctx, nil, "editTag", t); err != nil {
		if kerr, ok := err.(*Error); ok && kerr.Message == messages["tagNotFound"] {
			return ErrNotFound
		}

		return err
	}

	return nil
}

// DeleteTag deletes a tag and takes it off every monitor.
func (c *Client) DeleteTag(ctx context.Context, id int64) error {
	return c.do(ctx, nil, "deleteTag", id)
}
