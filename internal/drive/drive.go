// Package drive stores the original brief file. Client talks to the Google
// Drive v3 upload API; Dir keeps files on local disk for running without
// credentials.
package drive

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const DefaultUploadURL = "https://www.googleapis.com/upload/drive/v3/files"

// Client uploads with uploadType=multipart (metadata + content in one
// request), which is fine for files under 5 MB like a brief.
type Client struct {
	UploadURL string
	Token     func(ctx context.Context) (string, error) // OAuth access token
	FolderID  string
	HTTP      *http.Client
}

func (c *Client) Put(ctx context.Context, name, mimeType string, data []byte) (string, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)

	meta := map[string]any{"name": name, "mimeType": mimeType}
	if c.FolderID != "" {
		meta["parents"] = []string{c.FolderID}
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Type", "application/json; charset=UTF-8")
	pw, err := mw.CreatePart(h)
	if err != nil {
		return "", err
	}
	if err := json.NewEncoder(pw).Encode(meta); err != nil {
		return "", err
	}
	h = textproto.MIMEHeader{}
	h.Set("Content-Type", mimeType)
	pw, err = mw.CreatePart(h)
	if err != nil {
		return "", err
	}
	if _, err := pw.Write(data); err != nil {
		return "", err
	}
	if err := mw.Close(); err != nil {
		return "", err
	}

	url := c.UploadURL
	if url == "" {
		url = DefaultUploadURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url+"?uploadType=multipart&fields=id", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "multipart/related; boundary="+mw.Boundary())
	tok, err := c.Token(ctx)
	if err != nil {
		return "", fmt.Errorf("drive: token: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)

	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("drive: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode/100 != 2 {
		return "", fmt.Errorf("drive: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.ID == "" {
		return "", fmt.Errorf("drive: no file id in %q", raw)
	}
	return out.ID, nil
}

// Dir is a local stand-in for Drive.
type Dir struct{ Path string }

func (d Dir) Put(_ context.Context, name, _ string, data []byte) (string, error) {
	if err := os.MkdirAll(d.Path, 0o700); err != nil {
		return "", err
	}
	id := fmt.Sprintf("%d-%s", time.Now().UnixNano(), filepath.Base(name))
	if err := os.WriteFile(filepath.Join(d.Path, id), data, 0o600); err != nil {
		return "", err
	}
	return "local:" + id, nil
}
