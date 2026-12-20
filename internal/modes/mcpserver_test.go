package modes

import (
	"bytes"
	"context"
	"fmt"
	"github.com/iosifache/annas-mcp/internal/anna"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

type fixtureTransport struct{}

func (fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	response := &http.Response{Request: r, StatusCode: 200, Header: make(http.Header)}
	body := ""
	if r.URL.Host == "files.test" && r.URL.Path == "/test.pdf" && r.Header.Get("Cookie") == "" && r.URL.RawQuery == "" {
		response.Body = io.NopCloser(strings.NewReader("test document"))
		return response, nil
	}
	if r.URL.Host != "annas-archive.gl" {
		return nil, fmt.Errorf("unexpected request")
	}
	switch {
	case r.URL.Path == "/dyn/api/fast_download.json" && r.URL.Query().Get("key") == "fixture-key-981" && r.URL.Query().Get("md5") == "0123456789abcdef0123456789abcdef":
		body = `{"download_url":"https://files.test/test.pdf"}`
	case r.Method == "POST" && r.URL.Path == "/account/":
		if r.FormValue("key") != "fixture-key-981" {
			response.StatusCode = 403
		} else {
			response.Header.Set("Set-Cookie", "aa_account_id2=579138674; Secure")
		}
	default:
		c, e := r.Cookie("aa_account_id2")
		if os.Getenv("MCP_TEST_CLI") == "1" && r.URL.Path == "/search" {
			if e == nil {
				return nil, fmt.Errorf("unexpected cli cookie")
			}
			response.Body = io.NopCloser(strings.NewReader("<html></html>"))
			return response, nil
		}
		if e != nil || c.Value != "579138674" {
			return nil, fmt.Errorf("missing session")
		}
		switch r.URL.Path {
		case "/account/":
			body = `<a href="/account/secret_key">show</a><div>Membership: <strong>Lucky Librarian</strong> until December 31, 2099 <a href="/donate?tier=3">extend</a></div>`
		case "/scidb/10.123/fixture":
			body = `<a href="/md5/0123456789abcdef0123456789abcdef">record</a>`
		case "/md5/0123456789abcdef0123456789abcdef":
			body = `<title>Anna Karenina - Anna's Archive</title>`
		case "/search":
			if r.URL.Query().Get("q") == "rotation" || r.URL.Query().Get("q") == "disclosure" || r.URL.Query().Get("q") == "key-disclosure" {
				body = `<div><a class="custom-a block mr-2 sm:mr-4 hover:opacity-80" href="/md5/deadbeef"></a><div class="max-w-full"><a href="/md5/deadbeef">579138674</a></div></div>`
				if r.URL.Query().Get("q") == "rotation" {
					response.Header.Set("Set-Cookie", "aa_account_id2=rotated-token-317; Secure")
					body = strings.ReplaceAll(body, "579138674", "rotated-token-317")
				}
				if r.URL.Query().Get("q") == "key-disclosure" {
					body = strings.ReplaceAll(body, "579138674", "fixture-key-981")
				}
				break
			}
			body = `<div><a class="custom-a block mr-2 sm:mr-4 hover:opacity-80" href="/md5/0123456789abcdef0123456789abcdef"></a><div class="max-w-full"><a href="/md5/0123456789abcdef0123456789abcdef">Anna Karenina</a><a href="/search?q=author"><span class="icon-[mdi--user-edit]"></span>Joanna Russ</a></div></div>`
			body += `<div><a class="custom-a block mr-2 sm:mr-4 hover:opacity-80" href="/md5/abcdef0123456789abcdef0123456789"></a><div class="max-w-full"><a href="/md5/abcdef0123456789abcdef0123456789">Anna’s&nbsp;Archive</a></div></div>`
			body += `<div><a class="custom-a block mr-2 sm:mr-4 hover:opacity-80" href="/md5/fedcba9876543210fedcba9876543210"></a><div class="max-w-full"><a href="/md5/fedcba9876543210fedcba9876543210">scan_Anna's Archive.pdf</a></div></div>`
		default:
			response.StatusCode = 403
		}
	}
	response.Body = io.NopCloser(strings.NewReader(body))
	return response, nil
}
func TestMCPProcess(t *testing.T) {
	if os.Getenv("MCP_PROCESS_FIXTURE") == "1" {
		http.DefaultTransport = fixtureTransport{}
		os.Args = []string{"catalog", "mcp"}
		if os.Getenv("MCP_TEST_CLI") == "1" {
			os.Args = []string{"catalog", "book-search", "example"}
		}
		StartCLI()
		os.Exit(0)
	}
	for _, downloads := range []bool{false, true} {
		t.Run(fmt.Sprintf("downloads=%t", downloads), func(t *testing.T) { runMemberProcess(t, downloads) })
	}
}
func TestStandaloneSearchWithoutKey(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestMCPProcess$")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "MCP_PROCESS_FIXTURE=1", "MCP_TEST_CLI=1", "ANNAS_BASE_URL=annas-archive.gl", "ANNAS_AUTO_BASE_URL=false", "ANNAS_SECRET_KEY=")
	b, e := cmd.Output()
	if e != nil || !strings.Contains(string(b), "No books found") {
		t.Fatalf("CLI: %s (%v)", b, e)
	}
}
func runMemberProcess(t *testing.T, downloads bool) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestMCPProcess$")
	cmd.Dir = t.TempDir()
	path := ""
	if downloads {
		path = cmd.Dir
	}
	cmd.Env = append(os.Environ(), "MCP_PROCESS_FIXTURE=1", "ANNAS_BASE_URL=annas-archive.gl", "ANNAS_AUTO_BASE_URL=false", "ANNAS_SECRET_KEY=fixture-key-981", "ANNAS_DOWNLOAD_PATH="+path)
	cmd.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"book_search","arguments":{"query":"example"}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"article_search","arguments":{"query":"example"}}}
{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"article_search","arguments":{"query":"10.123/fixture"}}}
{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"book_download","arguments":{"hash":"0123456789abcdef0123456789abcdef","title":"Book fixture","format":"pdf"}}}
{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"article_download","arguments":{"doi":"10.123/fixture"}}}
{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"book_search","arguments":{"query":"disclosure"}}}
{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"book_search","arguments":{"query":"rotation"}}}
{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"book_search","arguments":{"query":"key-disclosure"}}}
{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"579138674","arguments":{}}}
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"article_search","arguments":{"query":"10.123/annas-archive.gl"}}}
`)
	var out, diagnostics bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &diagnostics
	if err := cmd.Run(); err != nil {
		t.Fatal(err, diagnostics.String())
	}
	for _, marker := range []string{"fixture-key-981", "579138674", "rotated-token-317"} {
		if strings.Contains(out.String()+diagnostics.String(), marker) {
			t.Fatalf("MCP exposed credential %q", marker)
		}
	}
	wants := []string{`"serverInfo":{"name":"digital-library"`, "Search the library catalog", "Save an article by DOI", "DOI: 10.123/fixture", "library result unavailable"}
	if downloads {
		wants = append(wants, "Book downloaded successfully", "Paper downloaded successfully")
	} else if strings.Contains(out.String(), "downloaded successfully") {
		t.Fatal("download succeeded without directory")
	}
	for _, want := range wants {
		if !strings.Contains(out.String(), want) {
			t.Fatal(out.String())
		}
	}
	if strings.Count(out.String(), "library result unavailable") != 3 {
		t.Fatal(out.String())
	}
	if strings.Count(out.String(), "Anna Karenina") != 3 {
		t.Fatal(out.String())
	}
}

type downgradeAfterDetails struct {
	cookieHeader        string
	rotated             bool
	rechecks, downloads int
}

func (f *downgradeAfterDetails) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := (fixtureTransport{}).RoundTrip(req)
	if err != nil {
		return nil, err
	}
	switch {
	case strings.HasPrefix(req.URL.Path, "/md5/"):
		f.rotated = true
		res.Header.Set("Set-Cookie", f.cookieHeader)
	case f.rotated && req.URL.Path == "/account/" && req.Method == "GET":
		f.rechecks++
		res.Body.Close()
		res.Body = io.NopCloser(strings.NewReader(`<a href='/account/secret_key'>show</a><div>Membership: <strong>Brilliant Bookworm</strong> until December 31, 2099 <a href='/donate?tier=2'>extend</a></div>`))
	case req.URL.Path == "/dyn/api/fast_download.json":
		f.downloads++
	}
	return res, nil
}
func TestArticleDownloadDeniedAfterDetailRotation(t *testing.T) {
	testDetailDowngrade(t, "aa_account_id2=replacement; Secure")
}
func TestArticleDownloadDeniedAfterSameCookieExpiry(t *testing.T) {
	testDetailDowngrade(t, "aa_account_id2=579138674; Expires=Thu, 01 Jan 1970 00:00:00 GMT; Secure")
}
func testDetailDowngrade(t *testing.T, header string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ANNAS_DOWNLOAD_PATH", dir)
	f := &downgradeAfterDetails{cookieHeader: header}
	old := http.DefaultTransport
	http.DefaultTransport = f
	t.Cleanup(func() { http.DefaultTransport = old })
	s, err := anna.NewMemberSession("annas-archive.gl", "fixture-key-981", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	m := memberServer{session: s, timeout: time.Second}
	_, err = m.ArticleDownloadTool(context.Background(), nil, &mcp.CallToolParamsFor[ArticleDownloadParams]{Arguments: ArticleDownloadParams{DOI: "10.123/fixture"}})
	files, readErr := os.ReadDir(dir)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if err == nil || !f.rotated || f.rechecks == 0 || f.downloads != 0 || len(files) != 0 {
		t.Fatalf("error=%v rotated=%v rechecks=%d download requests=%d files=%d", err, f.rotated, f.rechecks, f.downloads, len(files))
	}
}

type refusedSearch struct {
	status, refusals, checks, downloads int
	downgraded                          bool
}

func (f *refusedSearch) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := (fixtureTransport{}).RoundTrip(req)
	if err != nil {
		return nil, err
	}
	switch req.URL.Path {
	case "/search":
		res.StatusCode = f.status
		f.refusals++
	case "/account/":
		if req.Method == "GET" && f.downgraded {
			f.checks++
			res.Body.Close()
			res.Body = io.NopCloser(strings.NewReader(`<a href='/account/secret_key'>show</a><div>Membership: <strong>Brilliant Bookworm</strong> until December 31, 2099 <a href='/donate?tier=2'>extend</a></div>`))
		}
	case "/dyn/api/fast_download.json":
		f.downloads++
	}
	return res, nil
}
func TestBookDownloadDeniedAfterSearchRefusal(t *testing.T) {
	for _, status := range []int{401, 403} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("ANNAS_DOWNLOAD_PATH", dir)
			f := &refusedSearch{status: status}
			old := http.DefaultTransport
			http.DefaultTransport = f
			t.Cleanup(func() { http.DefaultTransport = old })
			s, err := anna.NewMemberSession("annas-archive.gl", "fixture-key-981", time.Second)
			if err != nil {
				t.Fatal(err)
			}
			m := memberServer{session: s, timeout: time.Second}
			ctx := context.Background()
			_, err = m.BookSearchTool(ctx, nil, &mcp.CallToolParamsFor[BookSearchParams]{Arguments: BookSearchParams{Query: "test"}})
			want := 1
			if status == 403 {
				want = 2
			}
			if err == nil || f.refusals != want {
				t.Fatalf("search error=%v refusals=%d", err, f.refusals)
			}
			f.downgraded = true
			_, err = m.BookDownloadTool(ctx, nil, &mcp.CallToolParamsFor[BookDownloadParams]{Arguments: BookDownloadParams{Title: "test", Format: "pdf", BookHash: "0123456789abcdef0123456789abcdef"}})
			files, e := os.ReadDir(dir)
			if e != nil {
				t.Fatal(e)
			}
			if err == nil || f.checks == 0 || f.downloads != 0 || len(files) != 0 {
				t.Fatalf("download error=%v fresh checks=%d API requests=%d files=%d", err, f.checks, f.downloads, len(files))
			}
		})
	}
}

type refusedDownloadAPI struct{ status, refusals, checks, fallbacks int }

func (f *refusedDownloadAPI) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := (fixtureTransport{}).RoundTrip(req)
	if err != nil {
		return nil, err
	}
	switch req.URL.Path {
	case "/dyn/api/fast_download.json":
		res.StatusCode = f.status
		f.refusals++
	case "/account/":
		if req.Method == "GET" && f.refusals > 0 {
			f.checks++
			res.Body.Close()
			res.Body = io.NopCloser(strings.NewReader(`<a href='/account/secret_key'>show</a><div>Membership: <strong>Brilliant Bookworm</strong> until December 31, 2099 <a href='/donate?tier=2'>extend</a></div>`))
		}
	case "/scidb":
		f.fallbacks++
		res.StatusCode = 200
		res.Body.Close()
		res.Body = io.NopCloser(strings.NewReader("fixture document"))
	}
	return res, nil
}
func TestArticleFallbackDeniedAfterAPIRefusal(t *testing.T) {
	for _, status := range []int{401, 403} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("ANNAS_DOWNLOAD_PATH", dir)
			f := &refusedDownloadAPI{status: status}
			old := http.DefaultTransport
			http.DefaultTransport = f
			t.Cleanup(func() { http.DefaultTransport = old })
			s, err := anna.NewMemberSession("annas-archive.gl", "fixture-key-981", time.Second)
			if err != nil {
				t.Fatal(err)
			}
			m := memberServer{session: s, timeout: time.Second}
			_, err = m.ArticleDownloadTool(context.Background(), nil, &mcp.CallToolParamsFor[ArticleDownloadParams]{Arguments: ArticleDownloadParams{DOI: "10.123/fixture"}})
			files, e := os.ReadDir(dir)
			if e != nil {
				t.Fatal(e)
			}
			if err == nil || f.refusals != 1 || f.checks == 0 || f.fallbacks != 0 || len(files) != 0 {
				t.Fatalf("error=%v API refusals=%d rechecks=%d SciDB downloads=%d files=%d", err, f.refusals, f.checks, f.fallbacks, len(files))
			}
		})
	}
}

func TestNumericCredentialID(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestMCPProcess$")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "MCP_PROCESS_FIXTURE=1", "ANNAS_BASE_URL=annas-archive.gl", "ANNAS_AUTO_BASE_URL=false", "ANNAS_SECRET_KEY=fixture-key-981")
	cmd.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":579138674,"method":"tools/call","params":{"name":"unknown","arguments":{}}}
`)
	out, _ := cmd.CombinedOutput()
	if !bytes.Contains(out, []byte("serverInfo")) || bytes.Contains(out, []byte("579138674")) {
		t.Fatal(string(out))
	}
}
