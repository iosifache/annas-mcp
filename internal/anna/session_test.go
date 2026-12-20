package anna

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMemberSession(t *testing.T) {
	tier := 3
	logins := 0
	calls := 0
	reject := false
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			if r.URL.Path != "/account/" || r.FormValue("key") != "test-key" {
				t.Error("incorrect login")
			}
			logins++
			http.SetCookie(w, &http.Cookie{Name: "aa_account_id2", Value: fmt.Sprint(logins)})
			w.WriteHeader(302)
			return
		}
		c, e := r.Cookie("aa_account_id2")
		if e != nil || c.Value != fmt.Sprint(logins) {
			t.Error("incorrect session")
		}
		if r.URL.Path == "/account/" {
			fmt.Fprintf(w, `<a href="/account/secret_key">show</a><div>Membership: <strong>Lucky Librarian</strong> until December 31, 2099 <a href="/donate?tier=%d">extend</a></div>`, tier)
			return
		}
		calls++
		if reject {
			w.WriteHeader(403)
		}
	}))
	defer server.Close()
	s := &MemberSession{origin: server.URL, key: "test-key", client: server.Client()}
	s.client.CheckRedirect = noAccountRedirect
	if err := s.Authorize(context.Background()); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("GET", server.URL+"/search", nil)
	r, err := s.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if logins != 1 || calls != 1 {
		t.Fatal(logins, calls)
	}
	reject = true
	tier = 2
	_, err = s.RoundTrip(req)
	if err == nil || logins != 2 || calls != 2 {
		t.Fatal("renewal did not deny downgrade", err, logins, calls)
	}
	s.until = time.Time{}
	if !s.ContainsCredential("new session 2") {
		t.Fatal("denied renewal cookie not protected")
	}
	if err = s.Authorize(context.Background()); err == nil {
		t.Fatal("allowed lower tier")
	}
}

func TestRotationRequiresFreshMembership(t *testing.T) {
	logins, operations := 0, 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			logins++
			http.SetCookie(w, &http.Cookie{Name: "aa_account_id2", Value: fmt.Sprintf("login-%d", logins)})
			return
		}
		c, err := r.Cookie("aa_account_id2")
		if err != nil || c.Value != fmt.Sprintf("login-%d", logins) {
			t.Error("used unverified cookie")
			return
		}
		if r.URL.Path == "/account/" {
			tier, name := 3, "Lucky Librarian"
			if logins > 1 {
				tier, name = 2, "Brilliant Bookworm"
			}
			fmt.Fprintf(w, `<a href='/account/secret_key'>show</a><div>Membership: <strong>%s</strong> until December 31, 2099 <a href='/donate?tier=%d'>extend</a></div>`, name, tier)
			return
		}
		operations++
		http.SetCookie(w, &http.Cookie{Name: "aa_account_id2", Value: "rotated-cookie"})
	}))
	defer server.Close()
	s := &MemberSession{origin: server.URL, key: "test-key", client: server.Client()}
	req, _ := http.NewRequest("GET", server.URL+"/search", nil)
	res, err := s.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if !s.ContainsCredential("rotated-cookie") {
		t.Fatal("replacement not protected")
	}
	if _, err = s.RoundTrip(req); err == nil || logins != 2 || operations != 1 {
		t.Fatal("rotation did not trigger membership recheck", err, logins, operations)
	}
}
func TestMembershipEvidence(t *testing.T) {
	const signed = `<a href='/account/secret_key'>show</a>`
	for _, tc := range []struct {
		prefix, class, tier string
		ok                  bool
	}{{signed, "", "3", true}, {signed, "", "4", true}, {signed, "", "2", false}, {signed, "line-through", "4", false}, {signed, "", "unknown", false}, {"", "", "3", false}} {
		row := fmt.Sprintf(`<div class='%s'>Membership: <strong>Lucky Librarian</strong> until December 31, 2099 <a href='/donate?tier=%s'>extend</a></div>`, tc.class, tc.tier)
		if tc.tier == "4" {
			row = strings.Replace(row, "Lucky Librarian", "Dazzling Datahoarder", 1)
		}
		if (verifyMembership(tc.prefix+row) == nil) != tc.ok {
			t.Errorf("wrong decision: %+v", tc)
		}
	}
}
func TestCrossOriginRedirect(t *testing.T) {
	visited := false
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { visited = true }))
	defer target.Close()
	src := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, 302) }))
	defer src.Close()
	s := &MemberSession{origin: src.URL, client: src.Client(), cookie: &http.Cookie{Name: "aa_account_id2", Value: "test"}, until: time.Now().Add(time.Minute)}
	c := http.Client{Transport: s}
	if _, err := c.Get(src.URL); err == nil || visited {
		t.Fatal("request followed external redirect")
	}
}
func TestRejectedKey(t *testing.T) {
	calls := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(401) }))
	defer server.Close()
	s := &MemberSession{origin: server.URL, key: "invalid", client: server.Client()}
	if s.Authorize(context.Background()) == nil || calls != 1 {
		t.Fatal("rejected key allowed")
	}
}
func TestCookieGrantBounds(t *testing.T) {
	now := time.Unix(10000, 0)
	limit := now.Add(5 * time.Minute)
	for _, tc := range []struct {
		cookie http.Cookie
		want   time.Time
	}{{http.Cookie{}, limit}, {http.Cookie{MaxAge: 2}, now.Add(2 * time.Second)}, {http.Cookie{MaxAge: 2, Expires: now.Add(-time.Hour)}, now.Add(2 * time.Second)}, {http.Cookie{Expires: now.Add(time.Minute)}, now.Add(time.Minute)}, {http.Cookie{MaxAge: 600}, limit}, {http.Cookie{MaxAge: -1}, now}} {
		if got := boundCookieLifetime(limit, &tc.cookie, now); !got.Equal(tc.want) {
			t.Fatalf("%+v: got %v want %v", tc.cookie, got, tc.want)
		}
	}
}
func TestMemberSessionOrigins(t *testing.T) {
	for _, v := range []string{"other.test", "annas-archive.gl.evil.example", "annas-archive.gl:444"} {
		if _, e := NewMemberSession(v, "test", time.Second); e == nil {
			t.Fatal(v)
		}
	}
	if _, e := NewMemberSession("annas-archive.gl", "", time.Second); e == nil {
		t.Fatal("accepted empty key")
	}
}

func TestContradictoryMembership(t *testing.T) {
	for _, row := range []string{"<strong>Expired</strong>", "<strong>Lucky Librarian</strong> until January 1, 2000", "<strong>Brilliant Bookworm</strong> until December 31, 2099", "<strong>Lucky Librarian</strong> until December 31, 2099 (expired)"} {
		if verifyMembership("<a href='/account/secret_key'>show</a><div>Membership: "+row+" <a href='/donate?tier=3'>extend</a></div>") == nil {
			t.Fatal(row)
		}
	}
}

func TestMembershipGrantDeadline(t *testing.T) {
	now := time.Date(2030, 1, 1, 23, 59, 59, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		tier  int
		valid bool
	}{{"Lucky Librarian (50)", 3, true}, {"Dazzling Datahoarder", 4, true}, {"Amazing Archivist", 5, true}, {"Free", 4, false}, {"Lucky Librarian", 5, false}, {"Free", 99, false}} {
		page := fmt.Sprintf("<a href='/account/secret_key'>show</a><div>Membership: <strong>%s</strong> until January 1, 2030 <a href='/donate?tier=%d'>extend</a></div>", tc.name, tc.tier)
		until, err := membershipDeadline(page, now)
		if tc.valid != (err == nil) || tc.valid && !until.Equal(now.Add(time.Second)) {
			t.Errorf("%s deadline %v error %v", tc.name, until, err)
		}
		if _, err = membershipDeadline(page, now.Add(time.Second)); err == nil {
			t.Fatal("expired grant accepted")
		}
	}
}

func verifyMembership(body string) error { _, err := membershipDeadline(body, time.Now()); return err }
