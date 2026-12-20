package modes

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/iosifache/annas-mcp/internal/anna"
	"github.com/iosifache/annas-mcp/internal/env"
	"github.com/iosifache/annas-mcp/internal/logger"
	"github.com/iosifache/annas-mcp/internal/version"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/zap"
)

type memberServer struct {
	session *anna.MemberSession
	timeout time.Duration
}

func (m *memberServer) authorize(ctx context.Context) error { return m.session.Authorize(ctx) }

func (m *memberServer) timeoutFromSeconds(seconds int) (time.Duration, error) {
	if seconds == 0 {
		return m.timeout, nil
	}
	if seconds < 0 {
		return 0, fmt.Errorf("timeout_seconds must be greater than zero")
	}
	return time.Duration(seconds) * time.Second, nil
}

func (m *memberServer) BookSearchTool(ctx context.Context, cc *mcp.ServerSession, params *mcp.CallToolParamsFor[BookSearchParams]) (*mcp.CallToolResultFor[any], error) {
	if err := m.authorize(ctx); err != nil {
		return nil, err
	}
	l := logger.GetLogger()

	timeout, err := m.timeoutFromSeconds(params.Arguments.TimeoutSeconds)
	if err != nil {
		return nil, err
	}

	l.Info("Book search command called",
		zap.String("query", params.Arguments.Query),
	)

	books, err := m.session.FindBook(params.Arguments.Query, timeout)
	if err != nil {
		l.Error("Book search command failed",
			zap.String("query", params.Arguments.Query),
			zap.Error(err),
		)
		return nil, err
	}

	if len(books) == 0 {
		l.Info("Book search returned no results",
			zap.String("query", params.Arguments.Query),
		)
		return &mcp.CallToolResultFor[any]{
			Content: []mcp.Content{&mcp.TextContent{Text: "No books found."}},
		}, nil
	}

	bookList := ""
	for _, book := range books {
		bookList += book.String() + "\n\n"
	}

	l.Info("Book search command completed successfully",
		zap.String("query", params.Arguments.Query),
		zap.Int("resultsCount", len(books)),
	)

	return &mcp.CallToolResultFor[any]{
		Content: []mcp.Content{&mcp.TextContent{Text: bookList}},
	}, nil
}

func (m *memberServer) BookDownloadTool(ctx context.Context, cc *mcp.ServerSession, params *mcp.CallToolParamsFor[BookDownloadParams]) (*mcp.CallToolResultFor[any], error) {
	if err := m.authorize(ctx); err != nil {
		return nil, err
	}
	l := logger.GetLogger()

	timeout, err := m.timeoutFromSeconds(params.Arguments.TimeoutSeconds)
	if err != nil {
		return nil, err
	}

	l.Info("Download command called",
		zap.String("bookHash", params.Arguments.BookHash),
		zap.String("title", params.Arguments.Title),
		zap.String("format", params.Arguments.Format),
	)

	downloadPath, err := env.DownloadDirectory()
	if err != nil {
		l.Error("Failed to get environment variables", zap.Error(err))
		return nil, err
	}

	title := params.Arguments.Title
	format := params.Arguments.Format
	book := &anna.Book{
		Hash:   params.Arguments.BookHash,
		Title:  title,
		Format: format,
	}

	err = m.session.SaveBook(book, downloadPath, timeout)
	if err != nil {
		l.Error("Download command failed",
			zap.String("bookHash", params.Arguments.BookHash),
			zap.String("downloadPath", downloadPath),
			zap.Error(err),
		)
		return nil, err
	}

	l.Info("Download command completed successfully",
		zap.String("bookHash", params.Arguments.BookHash),
		zap.String("downloadPath", downloadPath),
	)

	return &mcp.CallToolResultFor[any]{
		Content: []mcp.Content{&mcp.TextContent{
			Text: "Book downloaded successfully to path: " + downloadPath,
		}},
	}, nil
}

func (m *memberServer) ArticleSearchTool(ctx context.Context, cc *mcp.ServerSession, params *mcp.CallToolParamsFor[ArticleSearchParams]) (*mcp.CallToolResultFor[any], error) {
	if err := m.authorize(ctx); err != nil {
		return nil, err
	}
	l := logger.GetLogger()
	query := params.Arguments.Query

	timeout, err := m.timeoutFromSeconds(params.Arguments.TimeoutSeconds)
	if err != nil {
		return nil, err
	}

	l.Info("Article search command called", zap.String("query", query))

	// Auto-detect if input is a DOI (starts with "10.")
	if strings.HasPrefix(strings.TrimSpace(query), "10.") {
		// DOI lookup
		l.Info("Detected DOI format, performing DOI lookup", zap.String("doi", query))

		paper, err := m.session.LookupDOI(query, timeout)
		if err != nil {
			l.Error("DOI lookup failed",
				zap.String("doi", query),
				zap.Error(err),
			)
			return nil, err
		}

		l.Info("DOI lookup completed", zap.String("doi", query))

		return &mcp.CallToolResultFor[any]{
			Content: []mcp.Content{&mcp.TextContent{Text: paper.String()}},
		}, nil
	}

	// Article keyword search
	l.Info("Performing article keyword search", zap.String("query", query))

	papers, err := m.session.FindArticle(query, timeout)
	if err != nil {
		l.Error("Article search failed",
			zap.String("query", query),
			zap.Error(err),
		)
		return nil, err
	}

	if len(papers) == 0 {
		l.Info("Article search returned no results",
			zap.String("query", query),
		)
		return &mcp.CallToolResultFor[any]{
			Content: []mcp.Content{&mcp.TextContent{Text: "No articles found."}},
		}, nil
	}

	paperList := ""
	for _, paper := range papers {
		paperList += paper.String() + "\n\n"
	}

	l.Info("Article search command completed successfully",
		zap.String("query", query),
		zap.Int("resultsCount", len(papers)),
	)

	return &mcp.CallToolResultFor[any]{
		Content: []mcp.Content{&mcp.TextContent{Text: paperList}},
	}, nil
}

func (m *memberServer) ArticleDownloadTool(ctx context.Context, cc *mcp.ServerSession, params *mcp.CallToolParamsFor[ArticleDownloadParams]) (*mcp.CallToolResultFor[any], error) {
	if err := m.authorize(ctx); err != nil {
		return nil, err
	}
	l := logger.GetLogger()

	timeout, err := m.timeoutFromSeconds(params.Arguments.TimeoutSeconds)
	if err != nil {
		return nil, err
	}

	l.Info("Download paper command called", zap.String("doi", params.Arguments.DOI))

	downloadPath, err := env.DownloadDirectory()
	if err != nil {
		l.Error("Failed to get environment variables", zap.Error(err))
		return nil, err
	}

	paper, err := m.session.LookupDOI(params.Arguments.DOI, timeout)
	if err != nil {
		l.Error("DOI lookup failed for download",
			zap.String("doi", params.Arguments.DOI),
			zap.Error(err),
		)
		return nil, err
	}

	// Try fast_download API first if we have a hash and secret key
	if paper.Hash != "" {
		book := &anna.Book{
			Hash:   paper.Hash,
			Title:  paper.Title,
			Format: "pdf",
		}
		if err := m.session.SaveBook(book, downloadPath, timeout); err != nil {
			l.Warn("Fast download failed, trying SciDB download",
				zap.String("doi", params.Arguments.DOI),
				zap.Error(err),
			)
		} else {
			l.Info("Paper downloaded via fast download",
				zap.String("doi", params.Arguments.DOI),
				zap.String("path", downloadPath),
			)
			return &mcp.CallToolResultFor[any]{
				Content: []mcp.Content{&mcp.TextContent{
					Text: "Paper downloaded successfully to path: " + downloadPath,
				}},
			}, nil
		}
	}

	// Fall back to SciDB download
	if err := m.session.DownloadPaper(paper, downloadPath, timeout); err != nil {
		l.Error("SciDB download failed",
			zap.String("doi", params.Arguments.DOI),
			zap.Error(err),
		)
		return nil, err
	}

	l.Info("Paper downloaded via SciDB",
		zap.String("doi", params.Arguments.DOI),
		zap.String("path", downloadPath),
	)

	return &mcp.CallToolResultFor[any]{
		Content: []mcp.Content{&mcp.TextContent{
			Text: "Paper downloaded successfully to path: " + downloadPath,
		}},
	}, nil
}

func StartMCPServer(defaultTimeout time.Duration) error {

	l := logger.GetLogger()
	defer l.Sync()

	session, err := anna.NewMemberSession(env.GetAnnasBaseURL(), os.Getenv("ANNAS_SECRET_KEY"), defaultTimeout)
	if err != nil {
		return err
	}
	if err = session.Authorize(context.Background()); err != nil {
		return err
	}
	m := memberServer{session: session, timeout: defaultTimeout}
	return m.server().Run(context.Background(), credentialTransport{mcp.NewStdioTransport(), session})
}
func (m *memberServer) server() *mcp.Server {
	name := "digital-library"

	serverVersion := version.GetVersion()
	server := mcp.NewServer(name, serverVersion, nil)

	server.AddTools(
		mcp.NewServerTool("book_search", "Search the library catalog for books by title, author, or topic.", m.BookSearchTool, mcp.Input(
			mcp.Property("query", mcp.Description("Search query for books (e.g., title, author, topic)")),
			mcp.Property("timeout_seconds", mcp.Description("Optional HTTP timeout in seconds; defaults to the server timeout")),
		)),
		mcp.NewServerTool("book_download", "Save a book by the MD5 hash from a search result.", m.BookDownloadTool, mcp.Input(
			mcp.Property("hash", mcp.Description("MD5 hash of the book to download")),
			mcp.Property("title", mcp.Description("Book title, used for filename")),
			mcp.Property("format", mcp.Description("Book format, for example pdf or epub")),
			mcp.Property("timeout_seconds", mcp.Description("Optional HTTP timeout in seconds; defaults to the server timeout")),
		)),
		mcp.NewServerTool("article_search", "Search articles by DOI or keyword.", m.ArticleSearchTool, mcp.Input(
			mcp.Property("query", mcp.Description("DOI (e.g., '10.1038/nature12345') or search keywords for articles")),
			mcp.Property("timeout_seconds", mcp.Description("Optional HTTP timeout in seconds; defaults to the server timeout")),
		)),
		mcp.NewServerTool("article_download", "Save an article by DOI.", m.ArticleDownloadTool, mcp.Input(
			mcp.Property("doi", mcp.Description("DOI of the article to download (e.g., '10.1038/nature12345')")),
			mcp.Property("timeout_seconds", mcp.Description("Optional HTTP timeout in seconds; defaults to the server timeout")),
		)),
	)

	return server
}
