# Anna's Archive MCP Server (and CLI Tool)

[An MCP server](https://modelcontextprotocol.io/introduction) and CLI tool for searching and downloading documents (books and articles) from [Anna's Archive](https://annas-archive.gl), with [provider-neutral MCP configuration](#camo-mode) and optional automatic selection of a mirror reported as healthy by [SLUM](https://open-slum.org/).

> [!NOTE]
> Notwithstanding prevailing public sentiment regarding Anna's Archive, the platform serves as a comprehensive repository for automated retrieval of documents released under permissive licensing frameworks (including Creative Commons publications and public domain materials). This software does not endorse unauthorized acquisition of copyrighted content and should be regarded solely as a utility. Users are urged to respect the intellectual property rights of authors and acknowledge the considerable effort invested in document creation.

> [!CAUTION]
> Anna’s Archive may shut down permanently after apparent enforcement action left volunteers unable to access its servers and data.
>
> Please refer to [Mirror Selection](#mirror-selection) if any of the links lead to a non-functional Anna's Archive server.

## Requirements

Standalone CLI search does not require configuration. MCP mode requires `ANNAS_SECRET_KEY` and an active Lucky Librarian or higher membership for all four tools. The server signs in and verifies membership before serving MCP. Search does not require a download directory. The account session is held in memory, refreshed after a refusal, and revalidated at least every five minutes of use. The server does not accept browser cookies. Authenticated MCP requests are restricted to the official .gl, .pk and .gd archive hosts.

MCP tools use neutral descriptions. Results may identify the provider. The MCP process suppresses stderr diagnostics and withholds responses containing account credentials. Standalone CLI commands retain their normal output.

Downloads are limited to 1 GiB per file and never overwrite existing files. Direct paper downloads use PDF, EPUB, DjVu, or TXT extensions, defaulting to PDF when the format is unknown.

Downloads require:

- [A donation to Anna's Archive](https://annas-archive.gl/donate), which grants JSON API access
- [An API key](https://annas-archive.gl/faq#api)
- An MCP client, such as [Claude Desktop](https://claude.ai/download), if using the project as an MCP server

## Setup

Download the appropriate binary from [the GitHub Releases section](https://github.com/iosifache/annas-mcp/releases).

For Claude Desktop, rename the downloaded binary to `digital-library` and replace the example path below with its absolute path. Supply the [required environment variables](#configuration) to the server process separately to keep provider details out of the client configuration.

```json
{
    "mcpServers": {
        "digital-library": {
            "command": "/absolute/path/to/digital-library",
            "args": ["mcp"]
        }
    }
}
```

## Configuration

The server reads environment variables from its process environment or a `.env` file in its working directory. For example:

```dotenv
ANNAS_SECRET_KEY=your-secret-key
ANNAS_DOWNLOAD_PATH=/absolute/path/to/downloads
ANNAS_BASE_URL=annas-archive.gl
```

### Download Environment Variables

Downloads use:

- `ANNAS_SECRET_KEY`: The Anna's Archive API key.
- `ANNAS_DOWNLOAD_PATH`: The path where the documents should be downloaded.

### Mirror Selection

Anna's Archive has multiple mirrors, and their availability can change over time. By default, this project uses `ANNAS_BASE_URL`, or `annas-archive.gl` when `ANNAS_BASE_URL` is not set.

Optionally, you can set:

- `ANNAS_BASE_URL`: The Anna mirror to use (defaults to `annas-archive.gl`). When automatic mirror discovery is enabled, this becomes the fallback mirror.
- `ANNAS_AUTO_BASE_URL`: Set to `true` to discover the best available Anna mirror automatically from [SLUM](https://open-slum.org/).

Automatic discovery is opt-in: when `ANNAS_AUTO_BASE_URL=true`, the tool reads the public status page, ranks discovered Anna mirror candidates by recent health and latency, probes them locally, and uses the best reachable mirror. If discovery or probing fails, the tool falls back to `ANNAS_BASE_URL`, then to the built-in default mirror.

### Timeouts

HTTP requests default to a 1 hour timeout. For CLI usage, override this with `--timeout`, for example:

```bash
annas-mcp --timeout 1h book-download abc123def456 "my-book.pdf"
```

For MCP usage, tools accept an optional `timeout_seconds` parameter, for example `3600` for 1 hour.

## Camo mode

Camo mode is always on and keeps Anna’s Archive out of the MCP server name and tool descriptions by using `digital-library` and generic library terminology.

## Demo

### As an MCP Server

<img src="screenshots/claude.png" width="600px"/>

### As a CLI Tool

<img src="screenshots/cli.png" width="400px"/>

## Available Operations

| Operation                                      | MCP Tool           | CLI Command         | Example                                                      |
| ---------------------------------------------- | ------------------ | ------------------- | ------------------------------------------------------------ |
| Search for books by title, author, or topic   | `book_search`      | `book-search`       | `book-search "machine learning python"`                     |
| Download a book by its MD5 hash                | `book_download`    | `book-download`     | `book-download abc123def456 "my-book.pdf"`                  |
| Search for articles by DOI or keywords        | `article_search`   | `article-search`    | `article-search "10.1038/nature12345"` or `article-search "neural networks"` |
| Download an article by its DOI                 | `article_download` | `article-download`  | `article-download "10.1038/nature12345"`                    |
