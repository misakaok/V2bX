package panel

import (
	"fmt"
	"strings"

	"github.com/go-resty/resty/v2"
)

// Debug set the client debug for client
func (c *Client) Debug() {
	c.client.SetDebug(true)
}

func (c *Client) assembleURL(path string) string {
	return strings.TrimRight(c.APIHost, "/") + "/" + strings.TrimLeft(path, "/")
}

func (c *Client) checkResponse(res *resty.Response, path string, err error) error {
	if err != nil {
		return fmt.Errorf("request %s failed: %w", c.assembleURL(path), err)
	}
	if res == nil {
		return fmt.Errorf("request %s failed: received nil response", c.assembleURL(path))
	}
	if res.StatusCode() >= 400 {
		body := res.Body()
		return fmt.Errorf("request %s failed (status %d): %s", c.assembleURL(path), res.StatusCode(), string(body))
	}
	return nil
}
