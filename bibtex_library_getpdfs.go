/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_library
 *   - bibtex_library_getpdfs
 *
 * Implements -get_pdfs: downloads missing PDF files for library entries that
 * have a direct-download URL (url field ending in ".pdf").
 *
 * URLs listed in urls_ignore.csv (or the legacy urls.ignore) are skipped.
 * Failed downloads are written to urls_failed.csv at FilesRoot level.
 *
 * Creator: Henderik A. Proper (erikproper@gmail.com)
 *
 * Version of: 11.05.2026
 *
 */

package main

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// bibCheckHTTPUserAgent is sent with every outbound HTTP request.
const bibCheckHTTPUserAgent = "Mozilla/5.0 (compatible; bibdb_manager)"

// newBibCheckHTTPClient returns an http.Client configured for bibdb_manager
// network requests: 30-second timeout, up to 5 redirects.
func newBibCheckHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

// newBibCheckHTTPRequest returns a GET request with the shared user-agent set.
func newBibCheckHTTPRequest(url string) (*http.Request, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", bibCheckHTTPUserAgent)
	return req, nil
}

// downloadPDF fetches url and saves the result to destPath.
// It verifies the downloaded content is a real PDF; HTML paywall redirects
// and other non-PDF responses are rejected with a descriptive error.
func downloadPDF(url, destPath string) error {
	client := newBibCheckHTTPClient()
	req, err := newBibCheckHTTPRequest(url)
	if err != nil {
		return err
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		return err
	}

	tmp := destPath + ".download.tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(f, resp.Body)
	f.Close()
	if copyErr != nil {
		os.Remove(tmp)
		return copyErr
	}

	if isHTMLFile(tmp) {
		os.Remove(tmp)
		return fmt.Errorf("received HTML (likely a paywall redirect)")
	}
	if !isValidPDF(tmp) {
		os.Remove(tmp)
		return fmt.Errorf("received non-PDF content")
	}

	return os.Rename(tmp, destPath)
}

// AddFailedURLsToIgnore puts the URLs of the last failed downloads
// (urls_failed.csv, written by GetPDFs) on the list not to download from
// (urls_ignore, the "Bad URLs" table), so that Get PDFs skips them (Erik,
// 2026-11-25), and removes that file.
func (l *TBibTeXLibrary) AddFailedURLsToIgnore() {
	path := l.FilesRoot + URLsFailedFilePath
	f, err := os.Open(path)
	if err != nil {
		messagef("No failed downloads recorded (%s).\n", path)
		return
	}
	r := csv.NewReader(f)
	r.Comma = rune(csvDelimiter[0])
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	records, err := r.ReadAll()
	f.Close()
	if err != nil {
		messagef("Cannot read %s: %s\n", path, err)
		return
	}
	added := 0
	for _, rec := range records {
		if len(rec) == 0 {
			continue
		}
		url := strings.TrimSpace(rec[0])
		if url == "" || l.URLsIgnore.Contains(url) {
			continue
		}
		if err := bibExec(`INSERT INTO urls_ignore (url) VALUES (?) ON CONFLICT(url) DO NOTHING`, url); err != nil {
			messagef("Could not add %s: %s\n", url, err)
			continue
		}
		l.URLsIgnore.Add(url)
		added++
	}
	os.Remove(path) //nolint:errcheck // its URLs are in urls_ignore now
	writesKeptInMemory([]string{"urls_ignore"}, nil)
	messagef("Added %d URL(s) to Bad URLs (%d failed download(s) listed).\n", added, len(records))
}

// writeURLsFailedFile writes a sorted list of CSV lines to path.
func writeURLsFailedFile(path string, lines []string) {
	sort.Strings(lines)
	f, err := os.Create(path)
	if err != nil {
		return
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	for _, line := range lines {
		w.WriteString(line + "\n")
	}
	w.Flush()
}

// GetPDFs downloads missing PDFs for all library entries with a direct-download
// URL (url or urloriginal field ending in ".pdf"), subject to urls_ignore.
// Each failed download is recorded in urls_failed.csv (url; reason; date).
// The file is rewritten on every run so it reflects the current state.
func (l *TBibTeXLibrary) GetPDFs() {
	if !Online {
		return
	}
	filesDir := l.FilesRoot + l.FilesFolder
	failedPath := l.FilesRoot + URLsFailedFilePath

	var failedLines []string

	forEachBibEntryKey(func(key string) bool {
		filePath := filesDir + key + ".pdf"
		if FileExists(filePath) {
			return true
		}

		// The url, then the urloriginal (the full URL behind a shortened url):
		// the first that names a PDF and downloads (Erik, 2026-12-13).
		failedNoDate := false // a download failed, and the entry needs a urldate it lacks
		for _, field := range []string{"url", "urloriginal"} {
			url := l.EntryFieldValueity(key, field)
			if url == "" || !strings.HasSuffix(strings.ToLower(url), ".pdf") || l.URLsIgnore.Contains(url) {
				continue
			}
			needsURLDate := l.EntryFieldValueity(key, "doi") == "" &&
				l.EntryFieldValueity(key, DBLPField) == "" &&
				l.EntryFieldValueity(key, "isbn") == "" &&
				l.EntryFieldValueity(key, "issn") == ""
			missingURLDate := needsURLDate && l.EntryFieldValueity(key, "urldate") == ""

			l.Progress(ProgressDownloadingPDF, key, url)
			if err := downloadPDF(url, filePath); err != nil {
				l.Warning(WarningPDFDownloadFailed, key, url, err)
				failedLines = append(failedLines,
					csvLine(url, err.Error(), time.Now().Format("2006-01-02")))
				failedNoDate = failedNoDate || missingURLDate
				continue
			}
			l.Progress(ProgressPDFDownloaded, key, filePath)
			if missingURLDate {
				l.SetEntryFieldValue(key, "urldate", time.Now().Format("2006-01-02"))
			}
			flushWorkingDbToHome()
			failedNoDate = false
			break
		}
		if failedNoDate {
			if d, err := Reporting.AskForInput(
				"No urldate for " + key + " (download failed). Enter a date (YYYY-MM-DD) or leave blank to skip"); err == nil && IsValidDate(d) {
				l.SetEntryFieldValue(key, "urldate", d)
			}
		}

		return true
	})

	if len(failedLines) > 0 {
		writeURLsFailedFile(failedPath, failedLines)
	}
}
