// Package bai talks to a Backend.AI manager with keypair (HMAC-SHA256) request signing.
package bai

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// APIVersion is sent as X-BackendAI-Version and signed.
const APIVersion = "v9.20250722"

// Client signs every request with one keypair.
type Client struct {
	Endpoint  *url.URL
	AccessKey string
	SecretKey string
	HTTP      *http.Client
}

// New parses the endpoint and returns a client with a 30 s request timeout.
func New(endpoint, accessKey, secretKey string) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(endpoint, "/"))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("endpoint %q is not an http(s) URL", endpoint)
	}
	if accessKey == "" || secretKey == "" {
		return nil, fmt.Errorf("access key or secret key is empty")
	}
	return &Client{Endpoint: u, AccessKey: accessKey, SecretKey: secretKey, HTTP: &http.Client{Timeout: 30 * time.Second}}, nil
}

func hmacSHA256(key, data []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(data)
	return m.Sum(nil)
}

func isoformat(t time.Time) string {
	t = t.UTC()
	if t.Nanosecond()/1000 == 0 {
		return t.Format("2006-01-02T15:04:05") + "+00:00"
	}
	return t.Format("2006-01-02T15:04:05.000000") + "+00:00"
}

// sign sets Date, X-BackendAI-Version and Authorization the way
// ai.backend.common.auth.utils.generate_signature checks them (the body hash is always empty).
func (c *Client) sign(h http.Header, method string, u *url.URL) {
	c.signAt(h, method, u, time.Now())
}

func (c *Client) signAt(h http.Header, method string, u *url.URL, now time.Time) {
	now = now.UTC().Truncate(time.Microsecond)
	date := isoformat(now)
	ct := h.Get("Content-Type")
	if ct == "" {
		ct = "application/octet-stream"
	} else if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	empty := sha256.Sum256(nil)
	signStr := strings.Join([]string{
		strings.ToUpper(method), u.RequestURI(), date, "host:" + u.Host,
		"content-type:" + strings.ToLower(ct), "x-backendai-version:" + APIVersion,
		hex.EncodeToString(empty[:]),
	}, "\n")
	key := hmacSHA256([]byte(c.SecretKey), []byte(now.Format("20060102")))
	key = hmacSHA256(key, []byte(u.Host))
	sig := hex.EncodeToString(hmacSHA256(key, []byte(signStr)))
	h.Set("Date", date)
	h.Set("X-BackendAI-Version", APIVersion)
	h.Set("Authorization", fmt.Sprintf("BackendAI signMethod=HMAC-SHA256, credential=%s:%s", c.AccessKey, sig))
}

func (c *Client) url(path string, q url.Values) *url.URL {
	u := *c.Endpoint
	u.Path = strings.TrimRight(c.Endpoint.Path, "/") + path
	u.RawQuery = q.Encode()
	return &u
}

// APIError is a non-2xx answer from the manager.
type APIError struct {
	Status int
	Title  string
	Msg    string
}

func (e *APIError) Error() string {
	switch {
	case e.Msg != "" && e.Title != "":
		return fmt.Sprintf("manager answered %d: %s (%s)", e.Status, e.Title, e.Msg)
	case e.Title != "":
		return fmt.Sprintf("manager answered %d: %s", e.Status, e.Title)
	default:
		return fmt.Sprintf("manager answered %d", e.Status)
	}
}

func apiError(status int, body []byte) error {
	var p struct {
		Title string `json:"title"`
		Msg   string `json:"msg"`
	}
	_ = json.Unmarshal(body, &p)
	if p.Title == "" && p.Msg == "" {
		p.Title = strings.TrimSpace(string(body))
		if len(p.Title) > 200 {
			p.Title = p.Title[:200]
		}
	}
	return &APIError{Status: status, Title: p.Title, Msg: p.Msg}
}

func (c *Client) do(ctx context.Context, method string, u *url.URL, contentType string, body []byte) ([]byte, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), r)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	c.sign(req.Header, method, u)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		return nil, apiError(resp.StatusCode, b)
	}
	return b, nil
}

// GQL runs a query on the manager's legacy GraphQL schema and decodes data into out.
func (c *Client) GQL(ctx context.Context, query string, vars map[string]any, out any) error {
	body, _ := json.Marshal(map[string]any{"query": query, "variables": vars})
	b, err := c.do(ctx, "POST", c.url("/admin/gql", nil), "application/json", body)
	if err != nil {
		return err
	}
	var r struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return fmt.Errorf("graphql answer is not JSON: %w", err)
	}
	if len(r.Errors) > 0 {
		return fmt.Errorf("graphql: %s", r.Errors[0].Message)
	}
	return json.Unmarshal(r.Data, out)
}

// DownloadFile returns a file from a session's main kernel (POST /session/{id}/download_single).
func (c *Client) DownloadFile(ctx context.Context, session, path string) ([]byte, error) {
	u := c.url("/session/"+url.PathEscape(session)+"/download_single", url.Values{"file": {path}})
	return c.do(ctx, "POST", u, "", nil)
}

// DialTCPProxy opens /stream/session/{id}/tcpproxy?app={app}: binary frames carry the TCP bytes.
func (c *Client) DialTCPProxy(ctx context.Context, session, app string) (*websocket.Conn, error) {
	u := c.url("/stream/session/"+url.PathEscape(session)+"/tcpproxy", url.Values{"app": {app}})
	h := http.Header{}
	c.sign(h, "GET", u)
	ws := *u
	if ws.Scheme == "https" {
		ws.Scheme = "wss"
	} else {
		ws.Scheme = "ws"
	}
	conn, resp, err := websocket.Dial(ctx, ws.String(), &websocket.DialOptions{HTTPHeader: h})
	if err != nil {
		if resp != nil && resp.Body != nil {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			if resp.StatusCode/100 != 2 && resp.StatusCode != http.StatusSwitchingProtocols {
				return nil, apiError(resp.StatusCode, b)
			}
		}
		return nil, err
	}
	conn.SetReadLimit(-1)
	return conn, nil
}
