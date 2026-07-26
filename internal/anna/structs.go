package anna

import "fmt"

type Book struct {
	Language  string `json:"language"`
	Format    string `json:"format"`
	Size      string `json:"size"`
	Title     string `json:"title"`
	Publisher string `json:"publisher"`
	Authors   string `json:"authors"`
	URL       string `json:"url"`
	Hash      string `json:"hash"`
}

type Paper struct {
	DOI         string `json:"doi"`
	Title       string `json:"title,omitempty"`
	Authors     string `json:"authors"`
	Journal     string `json:"journal"`
	Size        string `json:"size"`
	Hash        string `json:"hash,omitempty"`
	DownloadURL string `json:"download_url"`
	SciHubURL   string `json:"scihub_url,omitempty"`
	PageURL     string `json:"page_url"`
}

func (p *Paper) String() string {
	return fmt.Sprintf("DOI: %s\nTitle: %s\nAuthors: %s\nJournal: %s\nSize: %s\nHash: %s\nDownload URL: %s\nSci-Hub: %s\nPage: %s",
		p.DOI, p.Title, p.Authors, p.Journal, p.Size, p.Hash, p.DownloadURL, p.SciHubURL, p.PageURL)
}

type fastDownloadResponse struct {
	DownloadURL string `json:"download_url"`
	Error       string `json:"error"`
	AccountFastDownloadInfo struct {
		DownloadsLeft int `json:"downloads_left"`
		DownloadsPerDay int `json:"downloads_per_day"`
	} `json:"account_fast_download_info"`
}
