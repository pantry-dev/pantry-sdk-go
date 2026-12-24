package pantry

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// StorageClient manages buckets.
type StorageClient struct{ h *httpClient }

// From returns a bucket-scoped client.
func (s *StorageClient) From(bucket string) *BucketClient {
	return &BucketClient{h: s.h, bucket: bucket}
}

// ListBuckets lists buckets.
func (s *StorageClient) ListBuckets(ctx context.Context) ([]Bucket, error) {
	var out struct {
		Items []Bucket `json:"items"`
	}
	if err := s.h.doJSON(ctx, http.MethodGet, s.h.projectURL("storage", "/buckets"), nil, &out); err != nil {
		return nil, err
	}
	if out.Items == nil {
		return []Bucket{}, nil
	}
	return out.Items, nil
}

// CreateBucketOpts configures a new bucket.
type CreateBucketOpts struct {
	MaxFileMB    *int
	Public       *bool
	AllowedMimes []string
}

// CreateBucket creates a bucket.
func (s *StorageClient) CreateBucket(ctx context.Context, name string, opts CreateBucketOpts) (Bucket, error) {
	body := map[string]any{"name": name}
	if opts.MaxFileMB != nil {
		body["max_file_mb"] = *opts.MaxFileMB
	}
	if opts.Public != nil {
		body["public"] = *opts.Public
	}
	if opts.AllowedMimes != nil {
		body["allowed_mimes"] = opts.AllowedMimes
	}
	var out Bucket
	err := s.h.doJSON(ctx, http.MethodPost, s.h.projectURL("storage", "/buckets"), body, &out)
	return out, err
}

// UpdateBucketOpts patches a bucket.
type UpdateBucketOpts struct {
	Name         string
	MaxFileMB    *int
	Public       *bool
	AllowedMimes []string
}

// UpdateBucket patches a bucket.
func (s *StorageClient) UpdateBucket(ctx context.Context, name string, patch UpdateBucketOpts) (Bucket, error) {
	body := map[string]any{}
	if patch.Name != "" {
		body["name"] = patch.Name
	}
	if patch.MaxFileMB != nil {
		body["max_file_mb"] = *patch.MaxFileMB
	}
	if patch.Public != nil {
		body["public"] = *patch.Public
	}
	if patch.AllowedMimes != nil {
		body["allowed_mimes"] = patch.AllowedMimes
	}
	var out Bucket
	err := s.h.doJSON(ctx, http.MethodPatch, s.h.projectURL("storage", "/buckets/"+escapePath(name)), body, &out)
	return out, err
}

// BucketClient manages objects in one bucket.
type BucketClient struct {
	h      *httpClient
	bucket string
}

func (b *BucketClient) url(path string) string { return b.h.projectURL("storage", path) }
func (b *BucketClient) objectURL(path string) string {
	return b.url(storagePath(b.bucket, path))
}

// List lists objects in the bucket.
func (b *BucketClient) List(ctx context.Context, prefix string, limit, offset int) (BucketView, error) {
	vals := url.Values{}
	if prefix != "" {
		vals.Set("prefix", prefix)
	}
	if limit != 0 {
		vals.Set("limit", strconv.Itoa(limit))
	}
	if offset != 0 {
		vals.Set("offset", strconv.Itoa(offset))
	}
	u := b.url(storagePath(b.bucket, ""))
	if enc := vals.Encode(); enc != "" {
		u += "?" + enc
	}
	var out BucketView
	err := b.h.doJSON(ctx, http.MethodGet, u, nil, &out)
	return out, err
}

// UploadOpts configures an upload.
type UploadOpts struct{ ContentType string }

// Upload stores bytes at path. Nil reader uploads nothing (the caller data
// is the body); pass data and contentType via opts or the raw helpers.
func (b *BucketClient) Upload(ctx context.Context, path string, data []byte, opts UploadOpts) (StorageObject, error) {
	headers := map[string]string{}
	if opts.ContentType != "" {
		headers["Content-Type"] = opts.ContentType
	}
	status, payload, err := b.h.do(ctx, http.MethodPut, b.objectURL(path), data, headers)
	if err != nil {
		return StorageObject{}, err
	}
	var out StorageObject
	if err := b.h.decode(status, payload, &out); err != nil {
		return StorageObject{}, err
	}
	return out, nil
}

// UploadReader stores a stream at path.
func (b *BucketClient) UploadReader(ctx context.Context, path string, r io.Reader, opts UploadOpts) (StorageObject, error) {
	headers := map[string]string{}
	if opts.ContentType != "" {
		headers["Content-Type"] = opts.ContentType
	}
	status, payload, err := b.h.do(ctx, http.MethodPut, b.objectURL(path), r, headers)
	if err != nil {
		return StorageObject{}, err
	}
	var out StorageObject
	if err := b.h.decode(status, payload, &out); err != nil {
		return StorageObject{}, err
	}
	return out, nil
}

// Download fetches the object bytes.
func (b *BucketClient) Download(ctx context.Context, path string) ([]byte, error) {
	return b.h.Blob(ctx, http.MethodGet, b.objectURL(path))
}

// Remove deletes the object.
func (b *BucketClient) Remove(ctx context.Context, path string) error {
	return b.h.doJSON(ctx, http.MethodDelete, b.objectURL(path), nil, nil)
}

// Move renames an object.
func (b *BucketClient) Move(ctx context.Context, from, to string) (StorageObject, error) {
	var out StorageObject
	err := b.h.doJSON(ctx, http.MethodPatch, b.objectURL(from), map[string]any{"path": to}, &out)
	return out, err
}

// SignedURL mints a signed URL for one object.
func (b *BucketClient) SignedURL(ctx context.Context, path string, expiresIn int) (SignedURL, error) {
	var raw struct {
		SignedURL string `json:"signed_url"`
		URL       string `json:"url"`
		Path      string `json:"path"`
		ExpiresAt any    `json:"expires_at"`
	}
	if expiresIn == 0 {
		expiresIn = 3600
	}
	u := fmt.Sprintf("%s/buckets/%s/signed-url", b.h.projectURL("storage", ""), escapePath(b.bucket))
	_ = u
	if err := b.h.doJSON(ctx, http.MethodPost, b.url("/buckets/"+escapePath(b.bucket)+"/signed-url"),
		map[string]any{"path": path, "expires_in": expiresIn}, &raw); err != nil {
		return SignedURL{}, err
	}
	signed := raw.SignedURL
	if signed == "" {
		signed = raw.URL
	}
	if signed != "" && !strings.HasPrefix(signed, "http") {
		signed = b.h.baseURL + signed
	}
	var exp int64
	switch v := raw.ExpiresAt.(type) {
	case float64:
		exp = int64(v)
	case string:
		n, _ := strconv.ParseInt(v, 10, 64)
		exp = n
	}
	return SignedURL{SignedURL: signed, Path: firstNonEmpty(raw.Path, path), ExpiresAt: exp}, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
