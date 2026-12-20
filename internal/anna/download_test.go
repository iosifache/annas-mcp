package anna

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPaperDownload(t *testing.T) {
	for _, tc := range []struct{ name, disposition, contentType, ext string }{
		{"untrusted filename", `attachment; filename="paper.desktop"`, "application/octet-stream", "pdf"},
		{"untrusted MIME", "", "text/html", "pdf"},
		{"allowed filename", `attachment; filename="paper.EPUB"`, "application/octet-stream", "epub"},
		{"allowed MIME", "", "text/plain; charset=utf-8", "txt"},
		{"existing file", "", "application/pdf", "pdf"},
		{"symlink", "", "application/pdf", "pdf"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.contentType)
				if tc.disposition != "" {
					w.Header().Set("Content-Disposition", tc.disposition)
				}
				io.WriteString(w, "document")
			}))
			defer server.Close()
			s := &MemberSession{origin: server.URL, client: server.Client(), cookie: &http.Cookie{Name: "session", Value: "test"}, until: time.Now().Add(time.Minute)}
			dir := t.TempDir()
			path := filepath.Join(dir, "title."+tc.ext)
			existing := tc.name == "existing file" || tc.name == "symlink"
			if existing {
				target := path
				if tc.name == "symlink" {
					target = filepath.Join(t.TempDir(), "original")
				}
				if err := os.WriteFile(target, []byte("original"), 0600); err != nil {
					t.Fatal(err)
				}
				if target != path {
					if err := os.Symlink(target, path); err != nil {
						t.Skip(err)
					}
				}
			}
			err := s.DownloadPaper(&Paper{Title: "title", DownloadURL: server.URL + "/paper"}, dir, 5*time.Second)
			want := "document"
			if existing {
				if !errors.Is(err, os.ErrExist) {
					t.Fatalf("expected existing file error, got %v", err)
				}
				want = "original"
			} else if err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != want {
				t.Fatalf("read %q, %v, want %q", got, err, want)
			}
		})
	}
}

func TestDownloadSizeLimit(t *testing.T) {
	const limit = 4
	for _, tc := range []struct {
		name, body string
		length     int64
		wantErr    bool
	}{
		{"exact limit", "1234", -1, false},
		{"known oversize", "12345", 5, true},
		{"unknown length", "12345", -1, true},
		{"underreported length", "12345", 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			resp := &http.Response{ContentLength: tc.length, Body: io.NopCloser(strings.NewReader(tc.body))}
			err := saveDownload(resp, dir, "title", "pdf", limit)
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "exceeds") {
					t.Fatalf("expected size error, got %v", err)
				}
				if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
					t.Fatalf("expected empty directory, got %v, %v", files, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(filepath.Join(dir, "title.pdf")); err != nil || string(got) != tc.body {
				t.Fatalf("read %q, %v", got, err)
			}
		})
	}
}
