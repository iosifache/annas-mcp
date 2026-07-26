package modes

type BookSearchParams struct {
	Query          string `json:"query" mcp:"Search query for books (e.g., title, author, topic)"`
	Format         string `json:"format,omitempty" mcp:"File format filter (epub, pdf, mobi, etc.)"`
	Language       string `json:"language,omitempty" mcp:"Language filter (ISO code: en, de, fr, etc.)"`
	Content        string `json:"content,omitempty" mcp:"Content type: book_any, book_fiction, book_nonfiction"`
	Sort           string `json:"sort,omitempty" mcp:"Sort order: relevance, year_desc, size_desc"`
	Page           int    `json:"page,omitempty" mcp:"Page number (1-based, default: 1)"`
	MemberOnly     bool   `json:"member_only,omitempty" mcp:"Only show member-accessible results (default: true)"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" mcp:"Optional HTTP timeout in seconds; defaults to the server timeout"`
}

type BookDownloadParams struct {
	BookHash       string `json:"hash" mcp:"MD5 hash of the book to download"`
	Title          string `json:"title" mcp:"Book title, used for filename"`
	Format         string `json:"format" mcp:"Book format, for example pdf or epub"`
	DomainIndex    int    `json:"domain_index,omitempty" mcp:"Max domain_index to try for mirror fallback (0-10, default: 10)"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" mcp:"Optional HTTP timeout in seconds; defaults to the server timeout"`
}

type ArticleSearchParams struct {
	Query          string `json:"query" mcp:"DOI (e.g., '10.1038/nature12345') or search keywords for articles"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" mcp:"Optional HTTP timeout in seconds; defaults to the server timeout"`
}

type ArticleDownloadParams struct {
	DOI            string `json:"doi" mcp:"DOI of the article to download (e.g., '10.1038/nature12345')"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" mcp:"Optional HTTP timeout in seconds; defaults to the server timeout"`
}
