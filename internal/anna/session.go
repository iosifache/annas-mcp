package anna

import (
	"context"
	"crypto/sha256"
	"errors"
	colly "github.com/gocolly/colly/v2"
	"github.com/iosifache/annas-mcp/internal/env"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"
)

// MemberSession binds an account key, verified cookie and membership decision to one HTTPS origin.
type MemberSession struct {
	origin, key string
	client      *http.Client
	mu          sync.Mutex
	cookie      *http.Cookie
	until       time.Time
	// Keep fingerprints, not expired bearer tokens, for late or concurrent results.
	fingerprints map[int]map[[32]byte]struct{}
}

func (s *MemberSession) host() string {
	if s == nil {
		return env.GetAnnasBaseURL()
	}
	return strings.TrimPrefix(s.origin, "https://")
}
func (s *MemberSession) configureCollector(c *colly.Collector, t time.Duration) {
	if s != nil {
		c.Async = false
		c.SetClient(&http.Client{Transport: s})
	}
	c.SetRequestTimeout(t)
}
func noAccountRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
func NewMemberSession(host, key string, timeout time.Duration) (*MemberSession, error) {
	if strings.TrimSpace(key) == "" {
		return nil, errors.New("membership key required")
	}
	switch host {
	case "annas-archive.gl", "annas-archive.pk", "annas-archive.gd":
	default:
		return nil, errors.New("untrusted membership origin")
	}
	return &MemberSession{origin: "https://" + host, key: key, client: &http.Client{Timeout: min(timeout, 30*time.Second), CheckRedirect: noAccountRedirect}}, nil
}
func (s *MemberSession) Authorize(ctx context.Context) error {
	_, err := s.verified(ctx, nil)
	return err
}
func (s *MemberSession) verified(ctx context.Context, rejected *http.Cookie) (*http.Cookie, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cookie != nil && s.cookie != rejected && time.Now().Before(s.until) {
		return s.cookie, nil
	}
	s.cookie = nil
	endpoint := s.origin + "/account/"
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(url.Values{"key": {s.key}}.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", BrowserUserAgent)
	res, err := s.client.Do(req)
	if err != nil {
		return nil, errors.New("membership sign-in unavailable")
	}
	res.Body.Close()
	var cookie *http.Cookie
	received := time.Now()
	cookieUntil := received.Add(5 * time.Minute)
	for _, c := range res.Cookies() {
		if c.Name == "aa_account_id2" && c.Value != "" {
			s.remember(c.Value)
			if res.StatusCode >= 200 && res.StatusCode < 400 && c.MaxAge >= 0 && cookie == nil {
				cookieUntil = boundCookieLifetime(cookieUntil, c, received)
				if received.Before(cookieUntil) {
					cookie = c
				}
			}
		}
	}
	if cookie == nil {
		return nil, errors.New("membership sign-in rejected")
	}
	req, _ = http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	req.AddCookie(cookie)
	req.Header.Set("User-Agent", BrowserUserAgent)
	res, err = s.client.Do(req)
	if err != nil {
		return nil, errors.New("membership verification unavailable")
	}
	defer res.Body.Close()
	if s.observeCookiesLocked(res, cookie, &cookieUntil) {
		return nil, errors.New("session changed during membership verification")
	}
	if res.StatusCode != 200 {
		return nil, errors.New("membership verification unavailable")
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil || len(body) > 1<<20 {
		return nil, errors.New("unreadable membership record")
	}
	deadline, err := membershipDeadline(string(body), time.Now())
	if err != nil {
		return nil, err
	}
	if cookieUntil.Before(deadline) {
		deadline = cookieUntil
	}
	if !time.Now().Before(deadline) {
		return nil, errors.New("session expired during membership verification")
	}
	s.cookie = cookie
	s.until = deadline
	return cookie, nil
}

// Never adopt a replacement from a content response. Invalidate its issuing
// session and require fresh key-based sign-in and tier verification instead.
// Caller holds mu. Record every issued value before reading any response body.
func (s *MemberSession) observeCookiesLocked(res *http.Response, used *http.Cookie, deadline *time.Time) bool {
	now := time.Now()
	changed := false
	for _, c := range res.Cookies() {
		if c.Name != "aa_account_id2" {
			continue
		}
		if c.Value != "" {
			s.remember(c.Value)
		}
		if used != nil {
			*deadline = boundCookieLifetime(*deadline, c, now)
			if c.Value != used.Value || !now.Before(*deadline) {
				changed = true
			}
		}
	}
	if changed && s.cookie == used {
		s.cookie = nil
	}
	return changed
}

// Max-Age takes precedence over Expires. Never extend an existing grant.
func boundCookieLifetime(limit time.Time, c *http.Cookie, now time.Time) time.Time {
	end := c.Expires
	switch {
	case c.MaxAge < 0:
		return now
	case c.MaxAge > 0:
		if int64(c.MaxAge) > int64(limit.Sub(now)/time.Second) {
			return limit
		}
		end = now.Add(time.Duration(c.MaxAge) * time.Second)
	}
	if !end.IsZero() && end.Before(limit) {
		return end
	}
	return limit
}
func (s *MemberSession) observeResponse(res *http.Response, used *http.Cookie) {
	s.mu.Lock()
	defer s.mu.Unlock()
	deadline := s.until
	s.observeCookiesLocked(res, used, &deadline)
	if s.cookie == used {
		// A refusal invalidates this grant even when no retry remains. A late
		// response must not invalidate a different, subsequently verified session.
		if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
			s.cookie = nil
			s.until = time.Time{}
			return
		}
		s.until = deadline
	}
}

// The key-authenticated download API does not use a session cookie, but an
// archive response (including a redirect) may still issue one.
type downloadTransport struct{ session *MemberSession }

func (t downloadTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	// DOI lookup or an earlier download response may have invalidated the
	// grant since the tool started. Check before sending the key or fetching a file.
	grant, err := t.session.verified(r.Context(), nil)
	if err != nil {
		return nil, err
	}
	tr := t.session.client.Transport
	if tr == nil {
		tr = http.DefaultTransport
	}
	res, err := tr.RoundTrip(r)
	if err == nil && r.URL.Scheme+"://"+r.URL.Host == t.session.origin {
		t.session.observeResponse(res, grant)
	}
	return res, err
}
func (s *MemberSession) remember(cookie string) {
	if s.fingerprints == nil {
		s.fingerprints = make(map[int]map[[32]byte]struct{})
	}
	for _, v := range []string{cookie, url.QueryEscape(cookie), url.PathEscape(cookie)} {
		n := len(v)
		if s.fingerprints[n] == nil {
			s.fingerprints[n] = make(map[[32]byte]struct{})
		}
		s.fingerprints[n][sha256.Sum256([]byte(v))] = struct{}{}
	}
}
func (s *MemberSession) ContainsCredential(text string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, key := range []string{s.key, url.QueryEscape(s.key), url.PathEscape(s.key)} {
		if key != "" && strings.Contains(text, key) {
			return true
		}
	}
	for n, hashes := range s.fingerprints {
		for i := 0; i+n <= len(text); i++ {
			if _, ok := hashes[sha256.Sum256([]byte(text[i:i+n]))]; ok {
				return true
			}
		}
	}
	return false
}

var membershipAllowance = regexp.MustCompile(`\s+\([0-9]+\)$`)
var membershipEnd = regexp.MustCompile(`(?i)\buntil\s+([a-z]+\s+[0-9]{1,2},\s+[0-9]{4})\b`)
var inactiveMembership = regexp.MustCompile(`(?i)\b(expired|inactive|cancelled|canceled|revoked|suspended|terminated)\b`)

func membershipDeadline(body string, now time.Time) (time.Time, error) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(body))
	if err != nil || doc.Find(`a[href='/account/secret_key']`).Length() == 0 {
		return time.Time{}, errors.New("cannot verify signed-in membership")
	}
	var latest time.Time
	lower := false
	doc.Find(`a[href^='/donate?tier=']`).Each(func(_ int, a *goquery.Selection) {
		row := a.Parent()
		if row.HasClass("line-through") || !strings.HasPrefix(strings.TrimSpace(row.Text()), "Membership:") || strings.TrimSpace(row.Find("strong").First().Text()) == "" {
			return
		}
		n, e := strconv.Atoi(strings.TrimPrefix(a.AttrOr("href", ""), "/donate?tier="))
		label := strings.ToLower(strings.TrimSpace(row.Find("strong").First().Text()))
		text := strings.Join(strings.Fields(row.Text()), " ")
		end := membershipEnd.FindStringSubmatch(text)
		if inactiveMembership.MatchString(text) || len(end) != 2 || a.Parents().Filter(".line-through,del,s").Length() > 0 || row.Find(".line-through,del,s").Length() > 0 {
			return
		}
		expires, parseErr := time.Parse("January 2, 2006", end[1])
		expiry := expires.AddDate(0, 0, 1)
		if parseErr != nil || !now.Before(expiry) || e != nil {
			return
		}
		label = membershipAllowance.ReplaceAllString(label, "")
		switch {
		case n == 2 && label == "brilliant bookworm":
			lower = true
			return
		case n == 3 && label == "lucky librarian", n == 4 && label == "dazzling datahoarder", n == 5 && label == "amazing archivist":
			if expiry.After(latest) {
				latest = expiry
			}
		}
	})
	if latest.IsZero() {
		if lower {
			return time.Time{}, errors.New("membership level insufficient")
		}
		return time.Time{}, errors.New("cannot verify active membership")
	}
	if ttl := now.Add(5 * time.Minute); ttl.Before(latest) {
		latest = ttl
	}
	return latest, nil

}
func (s *MemberSession) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme+"://"+req.URL.Host != s.origin || req.URL.User != nil || req.Method != "GET" {
		return nil, errors.New("refused out-of-scope session request")
	}
	var rejected *http.Cookie
	for attempt := 0; attempt < 2; attempt++ {
		c, err := s.verified(req.Context(), rejected)
		if err != nil {
			return nil, err
		}
		r := req.Clone(req.Context())
		r.Header.Del("Cookie")
		r.AddCookie(c)
		tr := s.client.Transport
		if tr == nil {
			tr = http.DefaultTransport
		}
		res, err := tr.RoundTrip(r)
		if err != nil {
			return nil, err
		}
		s.observeResponse(res, c)
		if res.StatusCode != 403 {
			return res, nil
		}
		res.Body.Close()
		rejected = c
	}
	return nil, errors.New("upstream refused the authenticated request (403)")
}
