package pantry

import (
	"context"
	"encoding/json"
	"net/http"
)

// Field is one collection field, as returned by the API and as accepted by
// CreateCollection/AddField.
type Field struct {
	Name     string  `json:"name"`
	Type     string  `json:"type"` // string|text|integer|float|boolean|datetime|json
	Required bool    `json:"required"`
	Unique   bool    `json:"unique"`
	Default  *string `json:"default,omitempty"`
	Position int     `json:"position,omitempty"`
}

// Collection is a collection definition with its fields.
type Collection struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Fields    []Field `json:"fields"`
	CreatedAt string  `json:"created_at"`
	UpdatedAt string  `json:"updated_at"`
}

// Permission is one subject grant on a collection.
type Permission struct {
	Collection  string          `json:"collection"`
	SubjectType string          `json:"subject_type"` // user|team|any|anon|authenticated
	SubjectID   string          `json:"subject_id"`
	Actions     []string        `json:"actions"` // create|read|update|delete
	CreatedAt   string          `json:"created_at"`
	Using       json.RawMessage `json:"using,omitempty"`
	Check       json.RawMessage `json:"check,omitempty"`
}

// PermissionInput is the body of SetPermissions. Using/Check are row-filter
// groups (same JSON shape as query filters); nil means unrestricted.
type PermissionInput struct {
	SubjectType string   `json:"subject_type"`
	SubjectID   string   `json:"subject_id"`
	Actions     []string `json:"actions"`
	Using       any      `json:"using,omitempty"`
	Check       any      `json:"check,omitempty"`
}

func (c *Client) collectionsURL(suffix string) string {
	return c.http.projectURL("database", "/collections"+suffix)
}

// ListCollections lists the project's collections with their fields.
func (c *Client) ListCollections(ctx context.Context) ([]Collection, error) {
	var raw struct {
		Items []Collection `json:"items"`
	}
	if err := c.http.doJSON(ctx, http.MethodGet, c.collectionsURL(""), nil, &raw); err != nil {
		return nil, err
	}
	return raw.Items, nil
}

// GetCollection fetches one collection (with fields) by name.
func (c *Client) GetCollection(ctx context.Context, name string) (Collection, error) {
	var out Collection
	err := c.http.doJSON(ctx, http.MethodGet, c.collectionsURL("/"+escapePath(name)), nil, &out)
	return out, err
}

// CreateCollection creates a collection with the given fields. Service key
// required (enforced by the API).
func (c *Client) CreateCollection(ctx context.Context, name string, fields []Field) (Collection, error) {
	var out Collection
	err := c.http.doJSON(ctx, http.MethodPost, c.collectionsURL(""), map[string]any{
		"name": name, "fields": fields,
	}, &out)
	return out, err
}

// DeleteCollection deletes a collection and all of its rows.
func (c *Client) DeleteCollection(ctx context.Context, name string) error {
	return c.http.doJSON(ctx, http.MethodDelete, c.collectionsURL("/"+escapePath(name)), nil, nil)
}

// AddField adds one field to a collection and returns the updated collection.
func (c *Client) AddField(ctx context.Context, collection string, field Field) (Collection, error) {
	var out Collection
	err := c.http.doJSON(ctx, http.MethodPost,
		c.collectionsURL("/"+escapePath(collection)+"/fields"), field, &out)
	return out, err
}

func (c *Client) permissionsURL(collection string) string {
	return c.collectionsURL("/" + escapePath(collection) + "/permissions")
}

// ListPermissions lists the grants (permissions) of one collection.
func (c *Client) ListPermissions(ctx context.Context, collection string) ([]Permission, error) {
	var raw struct {
		Items []Permission `json:"items"`
	}
	if err := c.http.doJSON(ctx, http.MethodGet, c.permissionsURL(collection), nil, &raw); err != nil {
		return nil, err
	}
	return raw.Items, nil
}

// SetPermissions creates or replaces one subject's grant on a collection.
// For any/anon/authenticated subjects SubjectID may be empty; it is stored
// as "*".
func (c *Client) SetPermissions(ctx context.Context, collection string, in PermissionInput) (Permission, error) {
	if in.SubjectID == "" {
		in.SubjectID = "*"
	}
	var out Permission
	err := c.http.doJSON(ctx, http.MethodPut, c.permissionsURL(collection), in, &out)
	return out, err
}

// DeletePermissions removes every grant of one subject on a collection. For
// any/anon/authenticated role subjects, pass an empty subjectID (stored "*").
func (c *Client) DeletePermissions(ctx context.Context, collection, subjectType, subjectID string) error {
	if subjectID == "" {
		subjectID = "*"
	}
	return c.http.doJSON(ctx, http.MethodDelete, c.permissionsURL(collection), map[string]any{
		"subject_type": subjectType, "subject_id": subjectID,
	}, nil)
}
