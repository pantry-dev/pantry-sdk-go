package pantry_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	pantry "github.com/shifyannnn/pantry-go"
)

func server(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(handler))
}

func writeEnvelope(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	raw, _ := json.Marshal(map[string]any{"request_id": "r1", "status": "success", "data": data})
	_, _ = w.Write(raw)
}

func TestSelectURLAndFilters(t *testing.T) {
	var gotURL, gotKey string
	srv := server(t, func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.String()
		gotKey = r.Header.Get("X-Pantry-Key")
		writeEnvelope(w, 200, map[string]any{
			"items": []map[string]any{{"_id": "rec_1", "title": "hi"}},
			"total": 1, "limit": 5, "offset": 0,
		})
	})
	defer srv.Close()

	c := pantry.NewClient(pantry.Options{URL: srv.URL + "/v1/projects/prj_1", Key: "key_anon"})
	rows, err := c.From("tasks").Eq("done", false).Gte("priority", 1).Order("title", false).Limit(5).Execute(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["_id"] != "rec_1" {
		t.Fatalf("rows = %v", rows)
	}
	if gotKey != "key_anon" {
		t.Fatalf("key = %q", gotKey)
	}
	if !strings.Contains(gotURL, "/database/collections/tasks/rows") || !strings.Contains(gotURL, "limit=5") {
		t.Fatalf("url = %s", gotURL)
	}
}

func TestInsertUsesPost(t *testing.T) {
	var method string
	srv := server(t, func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		writeEnvelope(w, 201, map[string]any{"_id": "rec_9", "title": "x"})
	})
	defer srv.Close()

	c := pantry.NewServiceClient(pantry.Options{URL: srv.URL + "/v1/projects/prj_1", Key: "key_service"})
	rows, err := c.From("tasks").Insert(map[string]any{"title": "x"}).Execute(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost {
		t.Fatalf("method = %s", method)
	}
	if rows[0]["_id"] != "rec_9" {
		t.Fatalf("rows = %v", rows)
	}
}

func TestInsertSlicePostsEachRow(t *testing.T) {
	var bodies []string
	srv := server(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(body))
		var row map[string]any
		_ = json.Unmarshal(body, &row)
		writeEnvelope(w, 201, map[string]any{"_id": "rec_" + fmt.Sprint(row["title"]), "title": row["title"]})
	})
	defer srv.Close()

	c := pantry.NewServiceClient(pantry.Options{URL: srv.URL + "/v1/projects/prj_1", Key: "key_service"})
	rows, err := c.From("tasks").Insert([]any{
		map[string]any{"title": "a"},
		map[string]any{"title": "b"},
	}).Execute(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 2 || len(rows) != 2 || rows[0]["title"] != "a" || rows[1]["title"] != "b" {
		t.Fatalf("bodies=%v rows=%v", bodies, rows)
	}
}

func TestCountReturnsTotal(t *testing.T) {
	var gotURL string
	srv := server(t, func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.String()
		writeEnvelope(w, 200, map[string]any{
			"items": []map[string]any{{"_id": "rec_1"}, {"_id": "rec_2"}},
			"total": 42, "limit": 25, "offset": 0,
		})
	})
	defer srv.Close()

	c := pantry.NewClient(pantry.Options{URL: srv.URL + "/v1/projects/prj_1", Key: "key_anon"})
	n, err := c.From("tasks").Eq("done", false).Limit(2).Count(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n != 42 {
		t.Fatalf("count = %d, want 42 (envelope total, not page size)", n)
	}
	if strings.Contains(gotURL, "limit=") || strings.Contains(gotURL, "offset=") {
		t.Fatalf("count request must drop pagination, url = %s", gotURL)
	}
	list, err := c.From("tasks").Limit(2).ExecuteList(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if list.Total != 42 || len(list.Items) != 2 {
		t.Fatalf("list = %+v", list)
	}
}

func TestErrorEnvelope(t *testing.T) {
	srv := server(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(403)
		_, _ = w.Write([]byte(`{"request_id":"r5","status":"error","error":{"code":"forbidden","message":"no"}}`))
	})
	defer srv.Close()

	c := pantry.NewClient(pantry.Options{URL: srv.URL + "/v1/projects/prj_1", Key: "key_anon"})
	_, err := c.From("tasks").Select().Execute(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	pe, ok := err.(*pantry.Error)
	if !ok {
		t.Fatalf("error type %T: %v", err, err)
	}
	if pe.Status != 403 || pe.Code != "forbidden" {
		t.Fatalf("error = %+v", pe)
	}
}

func TestSignInEmitsToken(t *testing.T) {
	srv := server(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "a@example.com") {
			t.Fatalf("body = %s", body)
		}
		writeEnvelope(w, 200, map[string]any{
			"user":         map[string]any{"id": "eu_1"},
			"access_token": "tok", "refresh_token": "ref",
		})
	})
	defer srv.Close()

	var gotAccess string
	c := pantry.NewClient(pantry.Options{
		URL: srv.URL + "/v1/projects/prj_1", Key: "key_anon",
		OnToken: func(access, refresh string, u *pantry.User) { gotAccess = access },
	})
	payload, err := c.Auth.SignIn(context.Background(), pantry.SignInInput{Email: "a@example.com", Password: "password-123"})
	if err != nil {
		t.Fatal(err)
	}
	if payload.AccessToken != "tok" || gotAccess != "tok" {
		t.Fatalf("payload=%+v onToken=%q", payload, gotAccess)
	}
}

func TestSQLServiceOnly(t *testing.T) {
	srv := server(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/database/sql/query") {
			t.Fatalf("path = %s", r.URL.Path)
		}
		writeEnvelope(w, 200, map[string]any{"columns": []string{"_id"}, "rows": []map[string]any{{"_id": "rec_1"}}, "total": 1})
	})
	defer srv.Close()

	svc := pantry.NewServiceClient(pantry.Options{URL: srv.URL + "/v1/projects/prj_1", Key: "key_service"})
	res, err := svc.SQL(context.Background(), "SELECT _id FROM c_tasks")
	if err != nil || len(res.Columns) != 1 {
		t.Fatalf("res=%+v err=%v", res, err)
	}

	anon := pantry.NewClient(pantry.Options{URL: srv.URL + "/v1/projects/prj_1", Key: "key_anon"})
	if _, err := anon.SQL(context.Background(), "SELECT 1"); err == nil {
		t.Fatal("anon sql() must refuse locally")
	}
}

func TestStorageUploadPath(t *testing.T) {
	var gotPath string
	srv := server(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		writeEnvelope(w, 201, map[string]any{"bucket": "assets", "path": "img/logo.png"})
	})
	defer srv.Close()

	c := pantry.NewClient(pantry.Options{URL: srv.URL + "/v1/projects/prj_1", Key: "key_anon"})
	_, err := c.Storage.From("assets").Upload(context.Background(), "img/logo.png", []byte("bytes"), pantry.UploadOpts{ContentType: "image/png"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotPath, "/storage/buckets/assets/objects/img/logo.png") {
		t.Fatalf("path = %s", gotPath)
	}
}
