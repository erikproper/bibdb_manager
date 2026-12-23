/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - agent_lookup
 *
 * Abstracts by DOI for an agent (Erik, 2026-12-01: ChatGPT could not read the abstract on
 * https://doi.org/10.1201/9781003762614-51, which a browser shows). The agent call
 * "abstract_sources" (MCP tool bib_abstract_sources) collects what machine-readable
 * sources say about a DOI's abstract: Crossref, OpenAlex (its inverted index made text),
 * and the DOI landing page's abstract meta tags (citation_abstract, dc.description,
 * og:description, description), each with its title, and as LaTeX (abstracts.go). The
 * agent compares them with the PDF and decides what to propose: the manager collects, it
 * does not choose (step 19's division of labour).
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 01.12.2026
 *
 */

package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	stdhtml "html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

var lookupClient = &http.Client{Timeout: 20 * time.Second}

const lookupUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15"

// TAbstractSource is what one source says.
type TAbstractSource struct {
	Source   string `json:"source"`
	URL      string `json:"url,omitempty"`
	Title    string `json:"title,omitempty"`
	Abstract string `json:"abstract,omitempty"` // as LaTeX
	Note     string `json:"note,omitempty"`     // why there is none
}

func lookupGet(u string, accept string) ([]byte, string, error) {
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", lookupUserAgent)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := lookupClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != http.StatusOK {
		return body, resp.Request.URL.String(), fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return body, resp.Request.URL.String(), err
}

func agentAbstractSources(_ *TService, ro *sql.DB, a TAgentArgs) (any, error) {
	doi := strings.TrimSpace(a.DOI)
	if doi == "" && a.Key != "" {
		key := agentResolveKey(ro, a.Key)
		if key == "" {
			return nil, fmt.Errorf("no entry %q", a.Key)
		}
		ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = 'doi'`, key).Scan(&doi) //nolint:errcheck
		if doi == "" {
			return nil, fmt.Errorf("%s has no DOI: look for its abstract in its PDF (bib_pdf_text) or on the web", key)
		}
	}
	doi = NormaliseDOIValue(nil, doi)
	if doi == "" {
		return nil, fmt.Errorf("abstract_sources: give a key or a DOI")
	}
	sources := []TAbstractSource{lookupCrossref(doi), lookupOpenAlex(doi), lookupLandingPage(doi)}
	return map[string]any{"doi": doi, "sources": sources,
		"note": "Compare the sources (and the PDF): the publication's own abstract, verbatim, is what to propose."}, nil
}

func lookupCrossref(doi string) TAbstractSource {
	src := TAbstractSource{Source: "Crossref", URL: "https://api.crossref.org/works/" + doi}
	body, _, err := lookupGet(src.URL, "application/json")
	if err != nil {
		src.Note = err.Error()
		return src
	}
	var r struct {
		Message struct {
			Title    []string `json:"title"`
			Abstract string   `json:"abstract"`
		} `json:"message"`
	}
	if json.Unmarshal(body, &r) != nil {
		src.Note = "not readable"
		return src
	}
	if len(r.Message.Title) > 0 {
		src.Title = stdhtml.UnescapeString(r.Message.Title[0])
	}
	if src.Abstract = normaliseAbstract(r.Message.Abstract); src.Abstract == "" {
		src.Note = "no abstract"
	}
	return src
}

func lookupOpenAlex(doi string) TAbstractSource {
	src := TAbstractSource{Source: "OpenAlex", URL: "https://api.openalex.org/works/doi:" + url.PathEscape(doi)}
	body, _, err := lookupGet(src.URL, "application/json")
	if err != nil {
		src.Note = err.Error()
		return src
	}
	var r struct {
		Title    string           `json:"title"`
		Inverted map[string][]int `json:"abstract_inverted_index"`
	}
	if json.Unmarshal(body, &r) != nil {
		src.Note = "not readable"
		return src
	}
	src.Title = r.Title
	type at struct {
		pos  int
		word string
	}
	var words []at
	for w, ps := range r.Inverted {
		for _, p := range ps {
			words = append(words, at{p, w})
		}
	}
	sort.Slice(words, func(i, j int) bool { return words[i].pos < words[j].pos })
	text := make([]string, len(words))
	for i, w := range words {
		text[i] = w.word
	}
	if src.Abstract = normaliseAbstract(strings.Join(text, " ")); src.Abstract == "" {
		src.Note = "no abstract"
	}
	return src
}

var (
	reMetaTag   = regexp.MustCompile(`(?is)<meta\s[^>]*>`)
	reMetaName  = regexp.MustCompile(`(?is)\b(?:name|property)\s*=\s*["']([^"']+)["']`)
	reMetaValue = regexp.MustCompile(`(?is)\bcontent\s*=\s*"([^"]*)"|\bcontent\s*=\s*'([^']*)'`)
	reHTMLTitle = regexp.MustCompile(`(?is)<title>(.*?)</title>`)
)

// TLandingPage is what a DOI's landing page says in its head: its meta tags, each with its
// values in their order (citation_keywords comes once per keyword).
type TLandingPage struct {
	URL, Title string
	Meta       map[string][]string // by the tag's name, in lower case
}

// lookupLandingMeta reads the meta tags of a DOI's landing page.
func lookupLandingMeta(doi string) (TLandingPage, error) {
	page := TLandingPage{Meta: map[string][]string{}}
	body, final, err := lookupGet("https://doi.org/"+doi, "text/html")
	page.URL = final
	if err != nil {
		return page, err
	}
	text := string(body)
	if m := reHTMLTitle.FindStringSubmatch(text); m != nil {
		page.Title = strings.TrimSpace(stdhtml.UnescapeString(m[1]))
	}
	for _, tag := range reMetaTag.FindAllString(text, -1) {
		n, v := reMetaName.FindStringSubmatch(tag), reMetaValue.FindStringSubmatch(tag)
		if n == nil || v == nil {
			continue
		}
		value := v[1]
		if value == "" {
			value = v[2]
		}
		name := strings.ToLower(n[1])
		page.Meta[name] = append(page.Meta[name], stdhtml.UnescapeString(value))
	}
	return page, nil
}

// lookupMetaOrder are the meta tags that carry an abstract, the best first.
var lookupMetaOrder = []string{"citation_abstract", "dc.description", "dcterms.abstract", "og:description", "description", "twitter:description"}

func lookupLandingPage(doi string) TAbstractSource {
	src := TAbstractSource{Source: "DOI landing page"}
	page, err := lookupLandingMeta(doi)
	src.URL, src.Title = page.URL, page.Title
	if err != nil {
		src.Note = err.Error() + " (the publisher may refuse automated reading)"
		return src
	}
	found := map[string]string{}
	for name, values := range page.Meta {
		found[name] = values[0]
	}
	for _, name := range lookupMetaOrder {
		if v := strings.TrimSpace(found[name]); len(v) > 80 { // shorter: a site's slogan, not an abstract
			src.Abstract = normaliseAbstract(v)
			src.Note = "from the page's " + name + " meta tag"
			return src
		}
	}
	src.Note = "no abstract in the page's meta tags (it may be filled in by a script)"
	return src
}
