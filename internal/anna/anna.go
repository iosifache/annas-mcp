package anna

import (
	"fmt"
	"net/url"

	"strings"
	"sync"
	"time"

	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"

	colly "github.com/gocolly/colly/v2"

	"github.com/iosifache/annas-mcp/internal/logger"
	"go.uber.org/zap"
)

const (
	AnnasSearchEndpointFormat   = "https://%s/search?q=%s&content=%s"
	AnnasSciDBEndpointFormat    = "https://%s/scidb/%s"
	AnnasDownloadEndpointFormat = "https://%s/dyn/api/fast_download.json?md5=%s&key=%s"
	DefaultHTTPTimeout          = time.Hour
	BrowserUserAgent            = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
)

var (
	// Regex to sanitize filenames - removes dangerous characters
	unsafeFilenameChars = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)
	validBookFormat     = regexp.MustCompile(`^[a-z0-9]{1,16}$`)
)

func extractMetaInformation(meta string) (language, format, size string) {
	// The meta format may be:
	// - "✅ English [en] · EPUB · 0.7MB · 2015 · ..."
	// - "✅ English [en] · Hindi [hi] · EPUB · 0.7MB · ..."
	parts := strings.Split(meta, " · ")
	if len(parts) < 3 {
		return "", "", ""
	}

	// Extract language from first part
	languagePart := strings.TrimSpace(parts[0])
	if idx := strings.Index(languagePart, "["); idx > 0 {
		language = strings.TrimSpace(languagePart[:idx])
		// Remove checkmark and leading spaces properly
		language = strings.TrimPrefix(language, "✅")
		language = strings.TrimSpace(language)
	}

	// Common ebook formats (case-insensitive search)
	formatRegex := regexp.MustCompile(`(?i)\b(EPUB|PDF|MOBI|AZW3|AZW|DJVU|CBZ|CBR|FB2|DOCX?|TXT)\b`)

	// Size indicators
	sizeRegex := regexp.MustCompile(`\d+\.?\d*\s*(MB|KB|GB|TB)`)

	// Search through parts for format and size
	for i := 1; i < len(parts); i++ {
		part := strings.TrimSpace(parts[i])

		// Check for size
		if size == "" && sizeRegex.MatchString(part) {
			size = part
		}

		// Check for format
		if format == "" && formatRegex.MatchString(part) {
			matches := formatRegex.FindStringSubmatch(part)
			if len(matches) > 0 {
				format = strings.ToUpper(matches[1])
			}
		}

		// Early exit if we found both
		if format != "" && size != "" {
			break
		}
	}

	return language, format, size
}

// sanitizeFilename removes dangerous characters and prevents path traversal
func normalizeBookFormat(format string) (string, error) {
	format = strings.ToLower(strings.TrimPrefix(format, "."))
	if format == "" {
		return "bin", nil
	}
	if !validBookFormat.MatchString(format) {
		return "", fmt.Errorf("invalid book format %q: use 1-16 ASCII letters or digits", format)
	}
	return format, nil
}

func bookOutputPath(folderPath, title, format string) (string, error) {
	format, err := normalizeBookFormat(format)
	if err != nil {
		return "", err
	}
	rootPath, err := filepath.Abs(folderPath)
	if err != nil {
		return "", fmt.Errorf("failed to resolve download directory: %w", err)
	}
	filePath := filepath.Join(rootPath, title+"."+format)
	relativePath, err := filepath.Rel(rootPath, filePath)
	if err != nil || relativePath == ".." || strings.HasPrefix(relativePath, ".."+string(filepath.Separator)) {
		return "", errors.New("download path escapes the configured directory")
	}
	return filePath, nil
}

func sanitizeFilename(filename string) string {
	// Replace unsafe characters with underscores
	safe := unsafeFilenameChars.ReplaceAllString(filename, "_")

	// Remove any path separators and ".." sequences
	safe = strings.ReplaceAll(safe, "..", "_")
	safe = filepath.Base(safe)

	// Limit filename length (255 is typical max, leave room for extension)
	if len(safe) > 200 {
		safe = safe[:200]
	}

	return safe
}

func FindBook(query string, timeout time.Duration) ([]*Book, error) {
	return (*MemberSession)(nil).FindBook(query, timeout)
}

func (s *MemberSession) FindBook(query string, timeout time.Duration) ([]*Book, error) {
	l := logger.GetLogger()

	// Use mutex to protect concurrent slice access
	var bookListMutex sync.Mutex
	bookList := make([]*colly.HTMLElement, 0)

	c := colly.NewCollector(
		colly.Async(true),
		// Set realistic User-Agent to avoid DDoS-Guard blocking
		colly.UserAgent(BrowserUserAgent),
	)
	s.configureCollector(c, timeout)

	c.OnHTML("a[href^='/md5/']", func(e *colly.HTMLElement) {
		// Only process the first link (the cover image link), not the duplicate title link
		if e.Attr("class") == "custom-a block mr-2 sm:mr-4 hover:opacity-80" {
			bookListMutex.Lock()
			bookList = append(bookList, e)
			bookListMutex.Unlock()
		}
	})

	c.OnRequest(func(r *colly.Request) {
		l.Info("Visiting URL", zap.String("url", r.URL.String()))
	})

	// Add error handler
	c.OnError(func(r *colly.Response, err error) {
		status := 0
		if r != nil {
			status = r.StatusCode
		}
		l.Error("Search request failed",
			zap.Int("statusCode", status),
			zap.Error(err),
		)
	})

	annasBaseURL := s.host()
	fullURL := fmt.Sprintf(AnnasSearchEndpointFormat, annasBaseURL, url.QueryEscape(query), "book_any")

	if err := c.Visit(fullURL); err != nil {
		l.Error("Failed to visit search URL", zap.String("url", fullURL), zap.Error(err))
		return nil, fmt.Errorf("failed to visit search URL: %w", err)
	}
	c.Wait()

	bookListParsed := make([]*Book, 0)
	for _, e := range bookList {
		// Validate that parent and container elements exist
		parent := e.DOM.Parent()
		if parent.Length() == 0 {
			l.Warn("Skipping book: no parent element found")
			continue
		}

		bookInfoDiv := parent.Find("div.max-w-full")
		if bookInfoDiv.Length() == 0 {
			l.Warn("Skipping book: book info container not found")
			continue
		}

		// Extract title
		titleElement := bookInfoDiv.Find("a[href^='/md5/']")
		title := strings.TrimSpace(titleElement.Text())
		if title == "" {
			l.Warn("Skipping book: title is empty")
			continue
		}

		// Extract authors (optional)
		authorsRaw := bookInfoDiv.Find("a[href^='/search'] span.icon-\\[mdi--user-edit\\]").Parent().Text()
		authors := strings.TrimSpace(authorsRaw)

		// Extract publisher (optional)
		publisherRaw := bookInfoDiv.Find("a[href^='/search'] span.icon-\\[mdi--company\\]").Parent().Text()
		publisher := strings.TrimSpace(publisherRaw)

		// Extract metadata
		meta := bookInfoDiv.Find("div.text-gray-800").Text()
		language, format, size := extractMetaInformation(meta)

		// Extract link and hash
		link := e.Attr("href")
		if link == "" {
			l.Warn("Skipping book: no link found", zap.String("title", title))
			continue
		}
		hash := strings.TrimPrefix(link, "/md5/")
		if hash == "" {
			l.Warn("Skipping book: no hash found", zap.String("title", title))
			continue
		}

		book := &Book{
			Language:  language,
			Format:    format,
			Size:      size,
			Title:     title,
			Publisher: publisher,
			Authors:   authors,
			URL:       e.Request.AbsoluteURL(link),
			Hash:      hash,
		}

		bookListParsed = append(bookListParsed, book)
	}

	// Log result count for debugging
	l.Info("Search completed",
		zap.Int("totalElements", len(bookList)),
		zap.Int("validBooks", len(bookListParsed)),
	)

	return bookListParsed, nil
}

func FindArticle(query string, timeout time.Duration) ([]*Paper, error) {
	return (*MemberSession)(nil).FindArticle(query, timeout)
}

func (s *MemberSession) FindArticle(query string, timeout time.Duration) ([]*Paper, error) {
	l := logger.GetLogger()

	// Use mutex to protect concurrent slice access
	var paperListMutex sync.Mutex
	paperList := make([]*colly.HTMLElement, 0)

	c := colly.NewCollector(
		colly.Async(true),
		// Set realistic User-Agent to avoid DDoS-Guard blocking
		colly.UserAgent(BrowserUserAgent),
	)
	s.configureCollector(c, timeout)

	c.OnHTML("a[href^='/md5/']", func(e *colly.HTMLElement) {
		// Only process the first link (the cover image link), not the duplicate title link
		if e.Attr("class") == "custom-a block mr-2 sm:mr-4 hover:opacity-80" {
			paperListMutex.Lock()
			paperList = append(paperList, e)
			paperListMutex.Unlock()
		}
	})

	c.OnRequest(func(r *colly.Request) {
		l.Info("Visiting URL", zap.String("url", r.URL.String()))
	})

	// Add error handler
	c.OnError(func(r *colly.Response, err error) {
		status := 0
		if r != nil {
			status = r.StatusCode
		}
		l.Error("Article search request failed",
			zap.Int("statusCode", status),
			zap.Error(err),
		)
	})

	annasBaseURL := s.host()
	fullURL := fmt.Sprintf(AnnasSearchEndpointFormat, annasBaseURL, url.QueryEscape(query), "journal")

	if err := c.Visit(fullURL); err != nil {
		l.Error("Failed to visit article search URL", zap.String("url", fullURL), zap.Error(err))
		return nil, fmt.Errorf("failed to visit article search URL: %w", err)
	}
	c.Wait()

	paperListParsed := make([]*Paper, 0)
	for _, e := range paperList {
		// Validate that parent and container elements exist
		parent := e.DOM.Parent()
		if parent.Length() == 0 {
			l.Warn("Skipping article: no parent element found")
			continue
		}

		paperInfoDiv := parent.Find("div.max-w-full")
		if paperInfoDiv.Length() == 0 {
			l.Warn("Skipping article: info container not found")
			continue
		}

		// Extract title
		titleElement := paperInfoDiv.Find("a[href^='/md5/']")
		title := strings.TrimSpace(titleElement.Text())
		if title == "" {
			l.Warn("Skipping article: title is empty")
			continue
		}

		// Extract authors (optional)
		authorsRaw := paperInfoDiv.Find("a[href^='/search'] span.icon-\\[mdi--user-edit\\]").Parent().Text()
		authors := strings.TrimSpace(authorsRaw)

		// Extract journal/publisher (optional)
		journalRaw := paperInfoDiv.Find("a[href^='/search'] span.icon-\\[mdi--company\\]").Parent().Text()
		journal := strings.TrimSpace(journalRaw)

		// Extract metadata
		meta := paperInfoDiv.Find("div.text-gray-800").Text()
		_, _, size := extractMetaInformation(meta)

		// Extract link and hash
		link := e.Attr("href")
		if link == "" {
			l.Warn("Skipping article: no link found", zap.String("title", title))
			continue
		}
		hash := strings.TrimPrefix(link, "/md5/")
		if hash == "" {
			l.Warn("Skipping article: no hash found", zap.String("title", title))
			continue
		}

		paper := &Paper{
			Title:   title,
			Authors: authors,
			Journal: journal,
			Size:    size,
			Hash:    hash,
			PageURL: e.Request.AbsoluteURL(link),
		}

		paperListParsed = append(paperListParsed, paper)
	}

	// Log result count for debugging
	l.Info("Article search completed",
		zap.Int("totalElements", len(paperList)),
		zap.Int("validPapers", len(paperListParsed)),
	)

	return paperListParsed, nil
}

func (b *Book) Download(secretKey, folderPath string, timeout time.Duration) error {
	return (*MemberSession)(nil).downloadBook(b, secretKey, folderPath, timeout)
}

func (s *MemberSession) SaveBook(b *Book, path string, timeout time.Duration) error {
	return s.downloadBook(b, s.key, path, timeout)
}
func (s *MemberSession) downloadBook(b *Book, secretKey, folderPath string, timeout time.Duration) error {
	l := logger.GetLogger()

	annasBaseURL := s.host()

	// Create HTTP client with timeout
	client := &http.Client{
		Timeout: timeout,
	}

	if s != nil {
		client.Transport = downloadTransport{s}
	}

	// The official API requires the key in the query string. Keep it out of logs
	// and reject redirects so it cannot be forwarded to another host.
	apiURL := fmt.Sprintf(AnnasDownloadEndpointFormat, annasBaseURL, url.QueryEscape(b.Hash), url.QueryEscape(secretKey))
	apiRequest, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return fmt.Errorf("failed to create download URL request: %w", err)
	}
	apiClient := clientWithoutCrossHostRedirects(client, apiRequest.URL)

	l.Info("Fetching download URL", zap.String("hash", b.Hash))

	resp, err := apiClient.Do(apiRequest)
	if err != nil {
		if s == nil {
			return fmt.Errorf("failed to fetch download URL: %w", err)
		}
		return errors.New("failed to fetch download URL")
	}
	defer resp.Body.Close()

	// Validate HTTP status code
	if resp.StatusCode != http.StatusOK {
		if s == nil {
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, 512))
			if readErr != nil {
				return fmt.Errorf("API request failed with status %d: %s", resp.StatusCode, resp.Status)
			}
			return fmt.Errorf("API request failed with status %d: %s (body: %s)", resp.StatusCode, resp.Status, string(body))
		}
		return fmt.Errorf("API request failed with status %d", resp.StatusCode)
	}

	var apiResp fastDownloadResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&apiResp); err != nil {
		return fmt.Errorf("failed to decode API response: %w", err)
	}

	if apiResp.DownloadURL == "" {
		if apiResp.Error != "" {
			return fmt.Errorf("API error: %s", apiResp.Error)
		}
		return errors.New("API returned empty download URL")
	}

	// The API-provided download URL is external input. Require HTTPS and keep
	// redirects on the same host to prevent redirect-based SSRF.
	downloadURL, err := url.Parse(apiResp.DownloadURL)
	if err != nil || downloadURL.Scheme != "https" || downloadURL.Hostname() == "" {
		return errors.New("API returned an invalid HTTPS download URL")
	}
	downloadRequest, err := http.NewRequest(http.MethodGet, downloadURL.String(), nil)
	if err != nil {
		return fmt.Errorf("failed to create download request: %w", err)
	}
	downloadClient := clientWithoutCrossHostRedirects(client, downloadRequest.URL)

	l.Info("Downloading file")

	downloadResp, err := downloadClient.Do(downloadRequest)
	if err != nil {
		return fmt.Errorf("failed to download file: %w", err)
	}
	defer downloadResp.Body.Close()

	// Validate download status code
	if downloadResp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed with status %d: %s", downloadResp.StatusCode, downloadResp.Status)
	}

	// Sanitize filename to prevent path traversal and invalid characters
	safeTitle := sanitizeFilename(b.Title)
	if safeTitle == "" {
		safeTitle = "untitled"
	}

	format, err := normalizeBookFormat(b.Format)
	if err != nil {
		return err
	}

	filePath, err := bookOutputPath(folderPath, safeTitle, format)
	if err != nil {
		return err
	}

	l.Info("Creating file", zap.String("path", filePath))

	// Create a new file exclusively so an existing symlink cannot redirect the write.
	out, err := os.OpenFile(filePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0666)
	if err != nil {
		return fmt.Errorf("failed to create file: %w", err)
	}

	// Setup cleanup on error
	success := false
	defer func() {
		out.Close()
		if !success {
			// Delete partial file on failure
			if removeErr := os.Remove(filePath); removeErr != nil {
				l.Warn("Failed to remove partial file",
					zap.String("path", filePath),
					zap.Error(removeErr),
				)
			}
		}
	}()

	// Copy the downloaded content
	written, err := io.Copy(out, downloadResp.Body)
	if err != nil {
		return fmt.Errorf("failed to write file (wrote %d bytes): %w", written, err)
	}

	// Sync to disk to ensure data is written
	if err := out.Sync(); err != nil {
		return fmt.Errorf("failed to sync file to disk: %w", err)
	}

	success = true
	l.Info("Download completed successfully",
		zap.String("path", filePath),
		zap.Int64("bytes", written),
	)

	return nil
}

func LookupDOI(doi string, timeout time.Duration) (*Paper, error) {
	return (*MemberSession)(nil).LookupDOI(doi, timeout)
}

func (s *MemberSession) LookupDOI(doi string, timeout time.Duration) (*Paper, error) {
	l := logger.GetLogger()

	annasBaseURL := s.host()

	paper := &Paper{DOI: doi}

	// Phase 1: Visit /scidb/DOI which redirects to a search results page.
	// Extract the MD5 hash from the first search result.
	searchCollector := colly.NewCollector(
		colly.UserAgent(BrowserUserAgent),
	)
	s.configureCollector(searchCollector, timeout)

	searchCollector.OnHTML("a[href^='/md5/']", func(e *colly.HTMLElement) {
		if paper.Hash != "" {
			return
		}
		href := e.Attr("href")
		hash := strings.TrimPrefix(href, "/md5/")
		if hash != "" {
			paper.Hash = hash
		}
	})

	searchCollector.OnError(func(r *colly.Response, err error) {
		status := 0
		if r != nil {
			status = r.StatusCode
		}
		l.Error("SciDB search failed",
			zap.String("doi", doi),
			zap.Int("statusCode", status),
			zap.Error(err),
		)
	})

	scidbURL := fmt.Sprintf(AnnasSciDBEndpointFormat, annasBaseURL, doi)
	paper.PageURL = scidbURL

	l.Info("Looking up DOI", zap.String("url", scidbURL))

	if err := searchCollector.Visit(scidbURL); err != nil {
		return nil, fmt.Errorf("failed to lookup DOI: %w", err)
	}

	if paper.Hash == "" {
		return nil, fmt.Errorf("no paper found for DOI: %s", doi)
	}

	// Phase 2: Visit /md5/HASH to get paper details.
	detailCollector := colly.NewCollector(
		colly.UserAgent(BrowserUserAgent),
	)
	s.configureCollector(detailCollector, timeout)

	detailCollector.OnHTML("title", func(e *colly.HTMLElement) {
		title := e.Text
		if idx := strings.Index(title, " - Anna"); idx > 0 {
			paper.Title = strings.TrimSpace(title[:idx])
		}
	})

	detailCollector.OnHTML("meta[name=description]", func(e *colly.HTMLElement) {
		// Format: "Authors\n\nPublisher (ISSN)\n\nJournal, #issue, vol, pages, year"
		desc := e.Attr("content")
		parts := strings.Split(desc, "\n\n")
		if len(parts) >= 3 {
			paper.Journal = strings.TrimSpace(parts[2])
		} else if len(parts) >= 2 {
			paper.Journal = strings.TrimSpace(parts[1])
		} else {
			paper.Journal = strings.TrimSpace(desc)
		}
	})

	// Extract authors from the detail page
	detailCollector.OnHTML("a[href^='/search']", func(e *colly.HTMLElement) {
		if paper.Authors != "" {
			return
		}
		// Author links contain a span with icon-[mdi--user-edit]
		if e.DOM.Find("span.icon-\\[mdi--user-edit\\]").Length() > 0 {
			paper.Authors = strings.TrimSpace(e.Text)
		}
	})

	// Extract size from metadata line
	detailCollector.OnHTML("div.text-gray-500", func(e *colly.HTMLElement) {
		text := e.Text
		if strings.Contains(text, "MB") || strings.Contains(text, "KB") {
			paper.Size = strings.TrimSpace(text)
		}
	})

	detailCollector.OnError(func(r *colly.Response, err error) {
		l.Warn("Failed to fetch paper details", zap.String("hash", paper.Hash), zap.Error(err))
	})

	md5URL := fmt.Sprintf("https://%s/md5/%s", annasBaseURL, paper.Hash)
	l.Info("Fetching paper details", zap.String("url", md5URL))

	if err := detailCollector.Visit(md5URL); err != nil {
		if s != nil {
			return nil, err
		}
		l.Warn("Failed to visit paper detail page", zap.Error(err))
		// Non-fatal: we still have the hash for downloading
	}

	// Set download URL for scidb (no browser verification required)
	paper.DownloadURL = fmt.Sprintf("/scidb?doi=%s", doi)

	return paper, nil
}

func clientWithoutCrossHostRedirects(base *http.Client, origin *url.URL) *http.Client {
	client := *base
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || !strings.EqualFold(req.URL.Host, origin.Host) {
			return fmt.Errorf("refusing redirect to %s", req.URL.Redacted())
		}
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		return nil
	}
	return &client
}

func (p *Paper) Download(folderPath string, timeout time.Duration) error {
	return (*MemberSession)(nil).DownloadPaper(p, folderPath, timeout)
}

func (s *MemberSession) DownloadPaper(p *Paper, folderPath string, timeout time.Duration) error {
	l := logger.GetLogger()

	if p.DownloadURL == "" {
		return errors.New("no download URL available for this paper")
	}

	annasBaseURL := s.host()

	// Construct full download URL
	downloadURL := p.DownloadURL
	if !strings.HasPrefix(downloadURL, "http") {
		downloadURL = fmt.Sprintf("https://%s%s", annasBaseURL, downloadURL)
	}

	client := &http.Client{
		Timeout: timeout,
	}

	l.Info("Downloading paper via SciDB")

	req, err := http.NewRequest("GET", downloadURL, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("User-Agent", BrowserUserAgent)

	parsedDownloadURL, err := url.Parse(downloadURL)
	if err != nil || parsedDownloadURL.Scheme != "https" || parsedDownloadURL.Hostname() == "" {
		return errors.New("invalid HTTPS paper download URL")
	}
	if s != nil {
		client.Transport = s
	}
	client = clientWithoutCrossHostRedirects(client, parsedDownloadURL)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to download paper: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 512))
		if readErr != nil {
			return fmt.Errorf("download failed with status %d: %s", resp.StatusCode, resp.Status)
		}
		return fmt.Errorf("download failed with status %d: %s (body: %s)", resp.StatusCode, resp.Status, string(body))
	}

	// Infer file extension from Content-Disposition or Content-Type
	ext := ".pdf"
	if cd := resp.Header.Get("Content-Disposition"); cd != "" {
		if _, params, err := mime.ParseMediaType(cd); err == nil {
			if fn, ok := params["filename"]; ok {
				if e := filepath.Ext(fn); e != "" {
					ext = e
				}
			}
		}
	} else if ct := resp.Header.Get("Content-Type"); ct != "" {
		exts, _ := mime.ExtensionsByType(ct)
		if len(exts) > 0 {
			ext = exts[0]
		}
	}

	// Build filename from title or DOI
	name := p.Title
	if name == "" {
		name = p.DOI
	}
	safeName := sanitizeFilename(name)
	if safeName == "" {
		safeName = "paper"
	}
	filename := safeName + ext
	filePath := filepath.Join(folderPath, filename)

	l.Info("Creating file", zap.String("path", filePath))

	out, err := os.Create(filePath)
	if err != nil {
		return fmt.Errorf("failed to create file: %w", err)
	}

	success := false
	defer func() {
		out.Close()
		if !success {
			if removeErr := os.Remove(filePath); removeErr != nil {
				l.Warn("Failed to remove partial file",
					zap.String("path", filePath),
					zap.Error(removeErr),
				)
			}
		}
	}()

	written, err := io.Copy(out, resp.Body)
	if err != nil {
		return fmt.Errorf("failed to write file (wrote %d bytes): %w", written, err)
	}

	if err := out.Sync(); err != nil {
		return fmt.Errorf("failed to sync file to disk: %w", err)
	}

	success = true
	l.Info("Paper download completed successfully",
		zap.String("path", filePath),
		zap.Int64("bytes", written),
	)

	return nil
}

func (b *Book) String() string {
	return fmt.Sprintf("Title: %s\nAuthors: %s\nPublisher: %s\nLanguage: %s\nFormat: %s\nSize: %s\nURL: %s\nHash: %s",
		b.Title, b.Authors, b.Publisher, b.Language, b.Format, b.Size, b.URL, b.Hash)
}

func (b *Book) ToJSON() (string, error) {
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return "", err
	}

	return string(data), nil
}
