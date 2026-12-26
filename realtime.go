package pantry

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// PostgresChange is one realtime change event.
type PostgresChange struct {
	Type      string         `json:"type"`
	Module    string         `json:"module,omitempty"`
	Table     string         `json:"table"`
	Record    map[string]any `json:"record,omitempty"`
	OldRecord map[string]any `json:"old_record,omitempty"`
	Path      string         `json:"path,omitempty"`
}

// ChangeHandler receives change events.
type ChangeHandler func(PostgresChange)

// RealtimeChannel is a realtime subscription over SSE.
type RealtimeChannel struct {
	h        *httpClient
	name     string
	ClientID string
	handlers map[string][]ChangeHandler
}

type ChannelFilter struct {
	Event string
	Table string
}

// On registers a handler for a table/event pair.
func (c *RealtimeChannel) On(filter ChannelFilter, cb ChangeHandler) *RealtimeChannel {
	if c.handlers == nil {
		c.handlers = map[string][]ChangeHandler{}
	}
	table := filter.Table
	if table == "" {
		table = c.name
	}
	event := filter.Event
	if event == "" {
		event = "*"
	}
	key := table + "|" + event
	c.handlers[key] = append(c.handlers[key], cb)
	return c
}

func (c *RealtimeChannel) dispatch(p PostgresChange) {
	for key, cbs := range c.handlers {
		parts := strings.SplitN(key, "|", 2)
		table, event := parts[0], ""
		if len(parts) == 2 {
			event = parts[1]
		}
		if table != "" && table != "*" && table != p.Table {
			continue
		}
		if event != "" && event != "*" && event != p.Type {
			continue
		}
		for _, cb := range cbs {
			cb(p)
		}
	}
}

// Subscribe blocks until ctx is cancelled or the stream closes, dispatching
// events to registered handlers.
func (c *RealtimeChannel) Subscribe(ctx context.Context) error {
	return c.Stream(ctx, c.dispatch)
}

// Stream reads the SSE stream and calls fn for each event until ctx ends.
func (c *RealtimeChannel) Stream(ctx context.Context, fn func(PostgresChange)) error {
	filter := "*|*"
	for k := range c.handlers {
		filter = k
		break
	}
	parts := strings.SplitN(filter, "|", 2)
	table, event := parts[0], ""
	if len(parts) == 2 {
		event = parts[1]
	}
	if table == "" || table == "*" {
		table = c.name
	}
	vals := url.Values{}
	vals.Set("table", table)
	if event != "" && event != "*" {
		vals.Set("event", event)
	}
	if c.ClientID != "" {
		vals.Set("client", c.ClientID)
	}
	// Headers below are the primary credential transport; the query fallback
	// keeps behaviour identical to the JS SDK for transports that cannot set
	// headers (and behind proxies that strip them). The server only honours
	// a client key from the query string.
	if c.h.apiKey != "" {
		vals.Set("key", c.h.apiKey)
	}
	if tok := c.h.token(); tok != "" {
		vals.Set("access_token", tok)
	}
	reqURL := c.h.projectURL("realtime", "/subscribe") + "?" + vals.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	if c.h.apiKey != "" {
		req.Header.Set("X-Pantry-Key", c.h.apiKey)
	}
	if tok := c.h.token(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := c.h.doer.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &Error{Message: fmt.Sprintf("request failed (%d)", resp.StatusCode), Status: resp.StatusCode}
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var dataLines []string
	flush := func() {
		if len(dataLines) == 0 {
			return
		}
		raw := strings.Join(dataLines, "\n")
		dataLines = dataLines[:0]
		var p PostgresChange
		if err := json.Unmarshal([]byte(raw), &p); err == nil && fn != nil {
			fn(p)
		}
	}
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	flush()
	return scanner.Err()
}

// Send broadcasts a custom event to everyone subscribed to the channel.
func (c *RealtimeChannel) Send(ctx context.Context, event string, payload map[string]any) error {
	if payload == nil {
		payload = map[string]any{}
	}
	return c.h.doJSON(ctx, http.MethodPost, c.h.projectURL("realtime", "/broadcast"),
		map[string]any{"channel": c.name, "event": event, "payload": payload}, nil)
}

// Presence returns the presence map for the channel.
func (c *RealtimeChannel) Presence(ctx context.Context) (map[string]any, error) {
	var out struct {
		Presence map[string]any `json:"presence"`
	}
	if err := c.h.doJSON(ctx, http.MethodGet,
		c.h.projectURL("realtime", "/presence?channel="+url.QueryEscape(c.name)), nil, &out); err != nil {
		return nil, err
	}
	if out.Presence == nil {
		return map[string]any{}, nil
	}
	return out.Presence, nil
}
