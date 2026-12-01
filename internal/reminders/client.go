package reminders

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// callTimeout bounds one request, well inside Ziggy's per-turn deadline.
const callTimeout = 8 * time.Second

var (
	// ErrBadToken means the service rejected the token.
	ErrBadToken = errors.New("the Mac's Reminders service refused the token")
	// ErrNotFound means the list or item isn't there (or the item is on
	// another list, or already done).
	ErrNotFound = errors.New("that list or item isn't in Reminders")
)

// Client talks to the Reminders service on the household Mac.
type Client struct {
	base  string
	host  string
	token string
	http  *http.Client
}

// New returns a client for the service at baseURL (scheme, host and port;
// any path is ignored).
func New(baseURL, token string) *Client {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		u = &url.URL{}
	}
	return &Client{
		base:  u.Scheme + "://" + u.Host,
		host:  u.Host,
		token: token,
		http:  &http.Client{Timeout: callTimeout},
	}
}

func (c *Client) Lists(ctx context.Context) ([]List, error) {
	var out []List
	err := c.do(ctx, http.MethodGet, "/lists", nil, &out)
	if errors.Is(err, ErrNotFound) {
		// The service always has /lists.
		return nil, c.notService()
	}
	return out, err
}

func (c *Client) notService() error {
	return fmt.Errorf("something answered at %s, but it isn't the Reminders service", c.host)
}

// Items returns a list's open items.
func (c *Client) Items(ctx context.Context, listID string) ([]Item, error) {
	var out []Item
	return out, c.do(ctx, http.MethodGet, "/lists/"+url.PathEscape(listID)+"/items", nil, &out)
}

func (c *Client) Add(ctx context.Context, listID, title string) (Item, error) {
	var out Item
	return out, c.do(ctx, http.MethodPost, "/lists/"+url.PathEscape(listID)+"/items", map[string]string{"title": title}, &out)
}

// Complete checks an item off; the item must be open and on listID.
func (c *Client) Complete(ctx context.Context, listID, itemID string) (Item, error) {
	var out Item
	return out, c.do(ctx, http.MethodPost, "/lists/"+url.PathEscape(listID)+"/items/"+url.PathEscape(itemID)+"/complete", nil, &out)
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return fmt.Errorf("couldn't reach the Reminders service at %s", c.host)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("couldn't reach the Reminders service at %s", c.host)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("couldn't reach the Reminders service at %s", c.host)
	}
	notService := c.notService()
	if !strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") {
		return notService
	}
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return ErrBadToken
	case res.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case res.StatusCode != http.StatusOK:
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &e) != nil || e.Error == "" {
			return notService
		}
		return errors.New(e.Error)
	}
	if json.Unmarshal(raw, out) != nil {
		return notService
	}
	return nil
}
