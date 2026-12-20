package modes

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Exercise the real HTTP/2 debug logger from inside a CLI operation. In
// particular, on Windows its cached os.File is not rebound by SetStdHandle.
type debugTransport struct {
	client   *http.Client
	endpoint string
}

func (d debugTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	probe, err := http.NewRequestWithContext(r.Context(), "GET", d.endpoint+"/?key=simulated-http2-key", nil)
	if err != nil {
		return nil, err
	}
	probe.AddCookie(&http.Cookie{Name: "aa_account_id2", Value: "simulated-http2-cookie"})
	response, err := d.client.Do(probe)
	if err != nil {
		return nil, err
	}
	response.Body.Close()
	if response.ProtoMajor != 2 {
		return nil, fmt.Errorf("expected HTTP/2")
	}
	return (fixtureTransport{}).RoundTrip(r)
}
func TestStandardLoggerCredentials(t *testing.T) {
	if mode := os.Getenv("TEST_STANDARD_LOGGER_CHILD"); mode != "" {
		// Retain a second original destination, reproducing an independently held
		// handle even on Unix where dup2 changes what fd 2 points at.
		retained, err := os.Create("retained.log")
		if err != nil {
			t.Fatal(err)
		}
		log.SetOutput(io.MultiWriter(log.Writer(), retained))
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
		srv.EnableHTTP2 = true
		srv.StartTLS()
		defer srv.Close()
		http.DefaultTransport = debugTransport{srv.Client(), srv.URL}
		os.Args = []string{"catalog", "mcp"}
		if mode == "cli" {
			os.Args = []string{"catalog", "book-search", "example"}
		}
		StartCLI()
		return
	}
	for _, mode := range []string{"mcp", "cli"} {
		t.Run(mode, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestStandardLoggerCredentials$")
			cmd.Dir = t.TempDir()
			cmd.Env = append(os.Environ(), "TEST_STANDARD_LOGGER_CHILD="+mode, "GODEBUG=http2debug=2", "MCP_TEST_CLI=1", "ANNAS_SECRET_KEY=fixture-key-981", "ANNAS_AUTO_BASE_URL=false", "ANNAS_BASE_URL=annas-archive.gl")
			cmd.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}
`)
			var output, stderr bytes.Buffer
			cmd.Stdout = &output
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("child failed: %v", err)
			}
			retained, err := os.ReadFile(cmd.Dir + "/retained.log")
			if err != nil {
				t.Fatal(err)
			}
			for _, secret := range []string{"simulated-http2-key", "simulated-http2-cookie"} {
				for _, logs := range []string{stderr.String(), string(retained)} {
					if strings.Contains(logs, secret) != (mode == "cli") {
						t.Fatalf("unexpected %s debug credential visibility", mode)
					}
				}
			}
			if mode == "mcp" && !strings.Contains(output.String(), "serverInfo") {
				t.Fatal("missing handshake")
			}
		})
	}
}
