// Package pantry is the official Go client for Pantry projects
// (database, auth, storage, realtime). Standard library only.
package pantry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	gopath "path"
	"regexp"
	"strings"
)

// Error is the typed failure returned by every client call. It carries the
// HTTP status, the server error code, and the request id from the envelope.
type Error struct {
	Message   string
	Status    int
	Code      string
	RequestID string
}

func (e *Error) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("pantry: %s (status %d, code %s)", e.Message, e.Status, e.Code)
	}
	return fmt.Sprintf("pantry: %s (status %d)", e.Message, e.Status)
}

// Row is one collection record. Pantry collections are schemaless at the
// client, so rows are decoded into maps.
type Row = map[string]any

// ListResult is a paginated list envelope.
type ListResult struct {
	Items  []Row `json:"items"`
	Total  int   `json:"total"`
	Limit  int   `json:"limit"`
	Offset int   `json:"offset"`
}

// User is an end-user account.
type User struct {
	ID            string         `json:"id"`
	Email         string         `json:"email"`
	Name          string         `json:"name"`
	Status        string         `json:"status"`
	EmailVerified bool           `json:"email_verified"`
	Metadata      map[string]any `json:"metadata,omitempty"`
	CreatedAt     string         `json:"created_at"`
	UpdatedAt     string         `json:"updated_at"`
}

// Session is an end-user session.
type Session struct {
	ID        string `json:"id"`
	UserID    string `json:"user_id"`
	ExpiresAt string `json:"expires_at"`
}

// TokenPayload is the sign-in/sign-up response.
type TokenPayload struct {
	User                 *User    `json:"user,omitempty"`
	Session              *Session `json:"session,omitempty"`
	AccessToken          string   `json:"access_token,omitempty"`
	RefreshToken         string   `json:"refresh_token,omitempty"`
	TokenType            string   `json:"token_type,omitempty"`
	ExpiresAt            string   `json:"expires_at,omitempty"`
	RefreshExpiresAt     string   `json:"refresh_expires_at,omitempty"`
	VerificationRequired bool     `json:"verification_required,omitempty"`
}

// Bucket is a storage bucket.
type Bucket struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	MaxFileMB *int   `json:"max_file_mb"`
	Public    bool   `json:"public"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// StorageObject is one stored file.
type StorageObject struct {
	Bucket      string `json:"bucket"`
	Path        string `json:"path"`
	SizeBytes   int64  `json:"size_bytes"`
	ContentType string `json:"content_type"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// BucketView is a bucket plus a page of its objects.
type BucketView struct {
	BucketID  string          `json:"id"`
	Name      string          `json:"name"`
	MaxFileMB *int            `json:"max_file_mb"`
	Public    bool            `json:"public"`
	CreatedAt string          `json:"created_at"`
	UpdatedAt string          `json:"updated_at"`
	Objects   []StorageObject `json:"objects"`
	Total     int             `json:"total"`
	Limit     int             `json:"limit"`
	Offset    int             `json:"offset"`
}

// SignedURL is a minted signed URL for one object.
type SignedURL struct {
	SignedURL string `json:"signed_url"`
	Path      string `json:"path"`
	ExpiresAt int64  `json:"expires_at"`
}

// Client is a Pantry project client.
type Client struct {
	Auth    *AuthClient
	Storage *StorageClient

	http *httpClient
}

// Options configures a Client. URL is a full project URL
// (https://host/v1/projects/<id>) or a bare origin with ProjectID set.
type Options struct {
	URL         string
	ProjectID   string
	ProjectPath string
	Key         string
	// AccessToken, when set, is sent as Authorization: Bearer. It may be a
	// fixed string or a func evaluated per request.
	AccessToken any // string | func() string
	// OnToken is called after a successful sign-in/sign-up/refresh/magic link.
	OnToken func(accessToken, refreshToken string, user *User)
	// HTTPClient overrides the transport (tests).
	HTTPClient *http.Client
	// ServiceKey marks the client as holding a privileged service key.
	ServiceKey bool
}

// NewClient creates an anon (publishable key) client.
func NewClient(opts Options) *Client { return newClient(opts, false) }

// NewServiceClient creates a privileged client (service key; never ship to a browser).
func NewServiceClient(opts Options) *Client { return newClient(opts, true) }

func newClient(opts Options, service bool) *Client {
	opts.ServiceKey = service
	h := newHTTPClient(opts)
	c := &Client{http: h}
	c.Auth = &AuthClient{h: h}
	c.Storage = &StorageClient{h: h}
	return c
}

// HTTPClient is the raw escape hatch for service-side administration.
func (c *Client) HTTPClient() *httpClient { return c.http }

// From starts a query builder for one collection.
func (c *Client) From(table string) *QueryBuilder { return &QueryBuilder{h: c.http, table: table} }

// SQLResult is the result of a read-only SQL query.
type SQLResult struct {
	Columns []string         `json:"columns"`
	Rows    []map[string]any `json:"rows"`
	Total   int              `json:"total"`
}

// SQL runs one read-only SELECT inside this project's schema. Service key
// only: the anon client refuses locally instead of making a round trip.
func (c *Client) SQL(ctx context.Context, query string) (SQLResult, error) {
	if !c.http.serviceKey {
		return SQLResult{}, errors.New("pantry: sql() requires a service (server) key: use NewServiceClient. Never embed it in a browser")
	}
	var out SQLResult
	err := c.http.doJSON(ctx, http.MethodPost, c.http.projectURL("database", "/sql/query"),
		map[string]any{"sql": query}, &out)
	if out.Columns == nil {
		out.Columns = []string{}
	}
	if out.Rows == nil {
		out.Rows = []map[string]any{}
	}
	return out, err
}

// Channel opens a realtime channel (requires the realtime module enabled).
func (c *Client) Channel(name string) *RealtimeChannel {
	return &RealtimeChannel{h: c.http, name: name}
}

// ---- HTTP plumbing -----------------------------------------------------

type httpClient struct {
	baseURL     string
	projectPath string
	apiKey      string
	accessToken any
	onToken     func(accessToken, refreshToken string, user *User)
	serviceKey  bool
	doer        *http.Client
}

var (
	projectPathRe = regexp.MustCompile(`^(.*?)(\/v1\/projects\/[^\/]+)\/?$`)
	projectIDRe   = regexp.MustCompile(`/projects/([^/]+)`)
)

func newHTTPClient(opts Options) *httpClient {
	trimmed := strings.TrimRight(opts.URL, "/")
	h := &httpClient{apiKey: opts.Key, accessToken: opts.AccessToken, onToken: opts.OnToken, serviceKey: opts.ServiceKey, doer: opts.HTTPClient}
	if h.doer == nil {
		h.doer = http.DefaultClient
	}
	if m := projectPathRe.FindStringSubmatch(trimmed); m != nil {
		h.baseURL = m[1]
		h.projectPath = m[2]
	} else {
		h.baseURL = trimmed
		pid := opts.ProjectID
		if pid == "" {
			if m := projectIDRe.FindStringSubmatch(trimmed); m != nil {
				pid = m[1]
			}
		}
		if pid == "" {
			panic("pantry: pass a project URL like `https://host/v1/projects/<projectID>` or set ProjectID")
		}
		h.projectPath = "/v1/projects/" + pid
	}
	if opts.ProjectPath != "" {
		h.projectPath = strings.TrimRight(opts.ProjectPath, "/")
	}
	return h
}

func (h *httpClient) isServiceKey() bool { return h.serviceKey }

func (h *httpClient) urlFor(path string) string {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return h.baseURL + path
}

func (h *httpClient) projectURL(module, suffix string) string {
	return h.urlFor(h.projectPath + "/" + module + suffix)
}

func (h *httpClient) token() string {
	switch t := h.accessToken.(type) {
	case string:
		return t
	case func() string:
		return t()
	}
	return ""
}

func (h *httpClient) emit(p TokenPayload) {
	if h.onToken != nil {
		h.onToken(p.AccessToken, p.RefreshToken, p.User)
	}
}

func (h *httpClient) do(ctx context.Context, method, rawURL string, body any, headers map[string]string) (int, []byte, error) {
	var rdr io.Reader
	if body != nil {
		switch b := body.(type) {
		case []byte:
			rdr = bytes.NewReader(b)
		case string:
			rdr = strings.NewReader(b)
		case io.Reader:
			rdr = b
		default:
			raw, err := json.Marshal(b)
			if err != nil {
				return 0, nil, err
			}
			rdr = bytes.NewReader(raw)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, rdr)
	if err != nil {
		return 0, nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if h.apiKey != "" && req.Header.Get("X-Pantry-Key") == "" {
		req.Header.Set("X-Pantry-Key", h.apiKey)
	}
	if tok := h.token(); tok != "" && req.Header.Get("Authorization") == "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if body != nil {
		switch body.(type) {
		case []byte, string, io.Reader:
		default:
			if req.Header.Get("Content-Type") == "" {
				req.Header.Set("Content-Type", "application/json")
			}
		}
	}
	resp, err := h.doer.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, payload, nil
}

func (h *httpClient) doJSON(ctx context.Context, method, rawURL string, body any, out any) error {
	status, payload, err := h.do(ctx, method, rawURL, body, nil)
	if err != nil {
		return err
	}
	return h.decode(status, payload, out)
}

func (h *httpClient) decode(status int, payload []byte, out any) error {
	if len(bytes.TrimSpace(payload)) == 0 {
		if status < 200 || status >= 300 {
			return &Error{Message: fmt.Sprintf("request failed (%d)", status), Status: status}
		}
		return nil
	}
	var env struct {
		RequestID string          `json:"request_id"`
		Status    string          `json:"status"`
		Data      json.RawMessage `json:"data"`
		Error     *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(payload, &env); err != nil {
		if status < 200 || status >= 300 {
			return &Error{Message: fmt.Sprintf("request failed (%d)", status), Status: status}
		}
		return nil
	}
	if status < 200 || status >= 300 || env.Status == "error" {
		msg := fmt.Sprintf("request failed (%d)", status)
		code := ""
		if env.Error != nil {
			if env.Error.Message != "" {
				msg = env.Error.Message
			}
			code = env.Error.Code
		}
		return &Error{Message: msg, Status: status, Code: code, RequestID: env.RequestID}
	}
	if out != nil && len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return err
		}
	}
	return nil
}

// Blob fetches raw bytes (storage download).
func (h *httpClient) Blob(ctx context.Context, method, rawURL string) ([]byte, error) {
	status, payload, err := h.do(ctx, method, rawURL, nil, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, &Error{Message: fmt.Sprintf("request failed (%d)", status), Status: status}
	}
	return payload, nil
}

func (h *httpClient) emitPayload(p TokenPayload) { h.emit(p) }

func storagePath(bucket, objectPath string) string {
	base := "/buckets/" + url.PathEscape(bucket)
	if objectPath == "" {
		return base
	}
	segs := strings.Split(objectPath, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return base + "/objects/" + strings.Join(segs, "/")
}

func escapePath(p string) string { return url.PathEscape(p) }

var _ = gopath.Join // keep path import for parity with helpers below
