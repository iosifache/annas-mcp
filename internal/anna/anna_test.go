package anna

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeBookFormat(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{name: "lowercases format", input: "PDF", want: "pdf"},
		{name: "accepts leading dot", input: ".epub", want: "epub"},
		{name: "defaults empty format", input: "", want: "bin"},
		{name: "rejects path traversal", input: "../../outside", wantErr: true},
		{name: "rejects backslash", input: `..\\outside`, wantErr: true},
		{name: "rejects punctuation", input: "pdf/other", wantErr: true},
		{name: "rejects non ASCII", input: "épub", wantErr: true},
		{name: "rejects long extension", input: strings.Repeat("a", 17), wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := normalizeBookFormat(test.input)
			if (err != nil) != test.wantErr {
				t.Fatalf("normalizeBookFormat(%q) error = %v, wantErr %v", test.input, err, test.wantErr)
			}
			if err == nil && got != test.want {
				t.Fatalf("normalizeBookFormat(%q) = %q, want %q", test.input, got, test.want)
			}
		})
	}
}

func TestBookOutputPathStaysWithinDownloadDirectory(t *testing.T) {
	root := t.TempDir()
	path, err := bookOutputPath(root, "title", "pdf")
	if err != nil {
		t.Fatalf("bookOutputPath returned error: %v", err)
	}

	relative, err := filepath.Rel(root, path)
	if err != nil {
		t.Fatalf("filepath.Rel returned error: %v", err)
	}
	if relative != "title.pdf" {
		t.Fatalf("relative output path = %q, want title.pdf", relative)
	}

	if _, err := bookOutputPath(root, "title", "../../outside"); err == nil {
		t.Fatal("expected traversal format to be rejected")
	}
}
