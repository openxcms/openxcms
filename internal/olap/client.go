// Package olap maintains and reads a disposable ClickHouse projection.
// The API has a Reader. Only cmd/olap gets a Loader and DDL credentials.
package olap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Config struct {
	URL, User, Password string
	Dev                 bool
}

type client struct {
	endpoint       string
	database       string
	user, password string
	http           *http.Client
}

type Reader struct{ c *client }
type Loader struct{ c *client }

func NewReader(cfg Config) (*Reader, error) {
	c, err := connect(cfg)
	if err != nil {
		return nil, err
	}
	return &Reader{c}, nil
}

func NewLoader(cfg Config) (*Loader, error) {
	c, err := connect(cfg)
	if err != nil {
		return nil, err
	}
	return &Loader{c}, nil
}

var identifier = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_]*$")

func connect(cfg Config) (*client, error) {
	u, err := url.Parse(cfg.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		!identifier.MatchString(strings.TrimPrefix(u.Path, "/")) || cfg.User == "" {
		return nil, errors.New("invalid ClickHouse endpoint or user, expected https://host:port/database and separate credentials")
	}
	local := cfg.Dev && (net.ParseIP(u.Hostname()).IsLoopback() || u.Hostname() == "localhost")
	if u.Scheme != "https" && !(local && u.Scheme == "http") || (!local && cfg.Password == "") {
		return nil, errors.New("ClickHouse requires HTTPS and a password outside local development")
	}
	return &client{endpoint: u.Scheme + "://" + u.Host + "/", database: u.Path[1:], user: cfg.User, password: cfg.Password,
		http: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// Never interpolate input records in a URL or log ClickHouse error bodies.
// The server can echo an offending row even in a parse error.
func (c *client) post(ctx context.Context, query string, body []byte, contentType string) ([]byte, error) {
	q := url.Values{"database": {c.database}, "query": {query}, "wait_end_of_query": {"1"}}
	if strings.HasPrefix(contentType, "multipart/") {
		q.Set("visible_structure", "case_id UUID, revision UInt32")
		q.Set("visible_format", "TabSeparated")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint+"?"+q.Encode(), bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("invalid ClickHouse request")
	}
	req.SetBasicAuth(c.user, c.password)
	req.Header.Set("Content-Type", contentType)
	res, err := c.http.Do(req)
	if err != nil {
		return nil, errors.New("ClickHouse unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("X-ClickHouse-Exception-Code") != "" {
		return nil, fmt.Errorf("ClickHouse request failed (HTTP %d)", res.StatusCode)
	}
	const maxResponse = 256 << 10
	b, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil || len(b) > maxResponse {
		return nil, errors.New("invalid ClickHouse response")
	}
	return b, nil
}

func (c *client) exec(ctx context.Context, query string, data []byte) error {
	b, err := c.post(ctx, query, data, "application/octet-stream")
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(b)) != 0 {
		return errors.New("unexpected ClickHouse command result")
	}
	return nil
}
