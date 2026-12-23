/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - keywords_lookup
 *
 * Keywords from elsewhere (Erik, 2026-12-23), for the buttons of the pop-up's Keywords line:
 * "From the metadata" reads the PDF's own keywords (pdfinfo), the DOI's metadata (CSL JSON
 * from doi.org: DataCite's subjects, some publishers' keywords), and the keyword meta tags
 * of the DOI's landing page; "From OpenAlex" reads OpenAlex's keywords (found by machine,
 * not the authors'). What each source has is kept as a candidate, with the source: the
 * person decides in the pop-up. The sources are read before the task, so a slow site does
 * not hold the library; the task only keeps what was found (-keep_keywords).
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 23.12.2026
 *
 */

package main

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"strings"
)

// TKeywordSource is what one source says about an entry's keywords.
type TKeywordSource struct {
	Source   string `json:"source"`
	Keywords string `json:"keywords,omitempty"` // "a, b, c"
	Note     string `json:"note,omitempty"`     // why there are none
}

// keywordLookups are the lookups of the buttons, by name.
var keywordLookups = map[string]func(doi, pdf string) []TKeywordSource{
	"metadata": func(doi, pdf string) []TKeywordSource {
		return []TKeywordSource{keywordsOfPDF(pdf), keywordsOfDOI(doi), keywordsOfLandingPage(doi)}
	},
	"openalex": func(doi, _ string) []TKeywordSource { return []TKeywordSource{keywordsOfOpenAlex(doi)} },
}

// lookupKeywords asks the sources of a lookup about the entry key.
func lookupKeywords(ro *sql.DB, key, lookup string) []TKeywordSource {
	var doi string
	ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = 'doi'`, key).Scan(&doi) //nolint:errcheck // none
	pdf := entryPDFPath(key)
	if _, err := os.Stat(pdf); err != nil {
		pdf = ""
	}
	return keywordLookups[lookup](NormaliseDOIValue(nil, doi), pdf)
}

// keywordsFound is keywords as kept: LaTeX, "a, b, c".
func keywordsFound(keywords ...string) string {
	return normaliseKeywords(abstractToLaTeX(strings.Join(keywords, ", ")))
}

func keywordsOfPDF(pdf string) TKeywordSource {
	src := TKeywordSource{Source: "the PDF's metadata"}
	if pdf == "" {
		src.Note = "no PDF"
		return src
	}
	out, err := exec.Command("pdfinfo", pdf).Output()
	if err != nil {
		src.Note = "pdfinfo: " + err.Error()
		return src
	}
	for _, line := range strings.Split(string(out), "\n") {
		if value, ok := strings.CutPrefix(line, "Keywords:"); ok {
			src.Keywords = keywordsFound(value)
		}
	}
	if src.Keywords == "" {
		src.Note = "none in the PDF's metadata"
	}
	return src
}

// keywordsOfDOI reads the DOI's metadata as CSL JSON, whose "keyword" DataCite and some
// publishers fill.
func keywordsOfDOI(doi string) TKeywordSource {
	src := TKeywordSource{Source: "the DOI's metadata"}
	if doi == "" {
		src.Note = "no DOI"
		return src
	}
	body, _, err := lookupGet("https://doi.org/"+doi, "application/vnd.citationstyles.csl+json")
	if err != nil {
		src.Note = err.Error()
		return src
	}
	var csl struct {
		Keyword string `json:"keyword"`
	}
	if json.Unmarshal(body, &csl) != nil {
		src.Note = "not the metadata asked for"
		return src
	}
	if src.Keywords = keywordsFound(csl.Keyword); src.Keywords == "" {
		src.Note = "none in the DOI's metadata"
	}
	return src
}

// landingKeywordTags are the meta tags that carry keywords, the best first.
var landingKeywordTags = []string{"citation_keywords", "dc.subject", "dcterms.subject", "prism.keyword", "keywords"}

func keywordsOfLandingPage(doi string) TKeywordSource {
	src := TKeywordSource{Source: "the DOI's landing page"}
	if doi == "" {
		src.Note = "no DOI"
		return src
	}
	page, err := lookupLandingMeta(doi)
	if err != nil {
		src.Note = err.Error() + " (the publisher may refuse automated reading)"
		return src
	}
	for _, tag := range landingKeywordTags {
		if values := page.Meta[tag]; len(values) > 0 {
			if src.Keywords = keywordsFound(values...); src.Keywords != "" {
				src.Source += " (" + tag + ")"
				return src
			}
		}
	}
	src.Note = "no keywords in the page's meta tags"
	return src
}

func keywordsOfOpenAlex(doi string) TKeywordSource {
	src := TKeywordSource{Source: "OpenAlex"}
	if doi == "" {
		src.Note = "no DOI"
		return src
	}
	body, _, err := lookupGet("https://api.openalex.org/works/doi:"+url.PathEscape(doi), "application/json")
	if err != nil {
		src.Note = err.Error()
		return src
	}
	var work struct {
		Keywords []struct {
			Name string `json:"display_name"`
		} `json:"keywords"`
	}
	if json.Unmarshal(body, &work) != nil {
		src.Note = "not the answer asked for"
		return src
	}
	var names []string
	for _, keyword := range work.Keywords {
		names = append(names, keyword.Name)
	}
	if src.Keywords = keywordsFound(names...); src.Keywords == "" {
		src.Note = "OpenAlex has no keywords for it"
	}
	return src
}

// doKeepKeywords keeps keywords found for key as a candidate (-keep_keywords <key> <source>
// <keywords>); keywords that the entry has already, all of them, are none.
func doKeepKeywords(args []string) {
	if !openLibraryToUpdate() {
		return
	}
	key := resolveUserKey(args[0])
	if !Library.EntryExists(key) {
		messagef("keep_keywords: entry not found: %s\n", args[0])
		endRun(1)
	}
	keywords := normaliseKeywords(args[2])
	if keywordsWithin(keywords, Library.EntryFieldValueity(key, KeywordsField)) {
		messagef("%s has these keywords already (from %s)\n", key, args[1])
		return
	}
	keepKeywordCandidate(key, keywords, args[1])
	messagef("Keywords for %s from %s kept among the others: %s\n", key, args[1], keywords)
}
