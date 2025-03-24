package drive

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClientPutSendsMultipartRelated(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("uploadType") != "multipart" {
			t.Errorf("uploadType = %q", r.URL.Query().Get("uploadType"))
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		mt, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mt != "multipart/related" {
			t.Fatalf("content type = %q (%v)", mt, err)
		}
		mr := multipart.NewReader(r.Body, params["boundary"])

		p, err := mr.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		var meta struct {
			Name    string   `json:"name"`
			Parents []string `json:"parents"`
		}
		if err := json.NewDecoder(p).Decode(&meta); err != nil {
			t.Fatal(err)
		}
		if meta.Name != "brief.txt" || len(meta.Parents) != 1 || meta.Parents[0] != "folder-1" {
			t.Errorf("metadata = %+v", meta)
		}

		p, err = mr.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(p)
		if string(data) != "hello" || p.Header.Get("Content-Type") != "text/plain" {
			t.Errorf("media part = %q (%s)", data, p.Header.Get("Content-Type"))
		}
		_, _ = io.WriteString(w, `{"id":"file-123"}`)
	}))
	defer srv.Close()

	c := &Client{UploadURL: srv.URL, FolderID: "folder-1",
		Token: func(context.Context) (string, error) { return "tok", nil }}
	id, err := c.Put(context.Background(), "brief.txt", "text/plain", []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if id != "file-123" {
		t.Errorf("id = %q", id)
	}
}

func TestClientPutHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"code":403}}`, http.StatusForbidden)
	}))
	defer srv.Close()
	c := &Client{UploadURL: srv.URL, Token: func(context.Context) (string, error) { return "t", nil }}
	_, err := c.Put(context.Background(), "a", "text/plain", nil)
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("err = %v", err)
	}
}

func TestDirPut(t *testing.T) {
	d := Dir{Path: t.TempDir()}
	id, err := d.Put(context.Background(), "../../etc/brief.txt", "text/plain", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	name := strings.TrimPrefix(id, "local:")
	if strings.Contains(name, "/") {
		t.Fatalf("id escapes the dir: %q", id)
	}
	if b, _ := os.ReadFile(filepath.Join(d.Path, name)); string(b) != "x" {
		t.Errorf("content = %q", b)
	}
}
