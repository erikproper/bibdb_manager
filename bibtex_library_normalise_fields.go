/*
 *
 * Module:    bibdb_manager
 * Component:
 * - bibtex_library
 *   - bibtex_library_normalise_fields
 *
 * This module is concerned with the Normalisation of field values.
 *
 * Creator: Henderik A. Proper (erikproper@gmail.com)
 *
 * Version of: 30.04.2025
 *
 */

package main

import (
	"time"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

/////// Do we really need the library as parameter?

// Definition of the map for field Normalisers
type TFieldNormalisers = map[string]func(*TBibTeXLibrary, string) string

var fieldNormalisers TFieldNormalisers

// TXT
func NormaliseAliassableFieldValue(fieldAliasToAlias TStringMap, value string) string {
	if normalised, isMapped := fieldAliasToAlias[value]; isMapped {
		return normalised
	} else {
		return value
	}
}

// Normalise the name of a person based on the aliases
// Why not a normal library function: func l *TBibTeXLibrary ( ...
func NormalisePersonNameValue(l *TBibTeXLibrary, name string) string {
	return NormaliseAliassableFieldValue(l.NameAliasToName, strings.TrimSpace(name))
}

// Normalize number values
func NormaliseNumberValue(l *TBibTeXLibrary, rawNumber string) string {
	var (
		numberRange = regexp.MustCompile(`^[0-9]+-+[0-9]+$`)
		minuses     = regexp.MustCompile(`-+`)
	)

	number := strings.TrimSpace(rawNumber)
	if numberRange.MatchString(number) {
		number = minuses.ReplaceAllString(number, "--")
	} else {
		number = minuses.ReplaceAllString(number, "-")
	}

	return number
}

// Normalize DOI values
func NormaliseDOIValue(l *TBibTeXLibrary, rawDOI string) string {
	var (
		trimDOIStart = regexp.MustCompile(`^(doi:|http(s|)://[a-z,.]*/)`)
		trimmedDOI   string
	)

	// Remove leading/trailing spaces
	trimmedDOI = strings.TrimSpace(rawDOI)
	// Remove doi: or http://XXX from the start
	trimmedDOI = trimDOIStart.ReplaceAllString(trimmedDOI, "")
	// Some publishers of BibTeX files use a "{$\_$}" in the doi. We prefer not to.
	trimmedDOI = strings.ReplaceAll(trimmedDOI, "\\_", "_")
	trimmedDOI = strings.ReplaceAll(trimmedDOI, "{$", "")
	trimmedDOI = strings.ReplaceAll(trimmedDOI, "$}", "")
	// DBLP and others sometimes brace-wrap a bare underscore ("{_}") to protect it
	// from LaTeX; a DOI has no such meaning for braces, so unwrap it too.
	trimmedDOI = strings.ReplaceAll(trimmedDOI, "{_}", "_")
	// A DOI has no spaces ("10.1016/j. jnca.2014.01.014", from a line break in a PDF),
	// and is not URL-encoded ("10.1023/A%3A1009604118404", copied from a URL).
	trimmedDOI = strings.Join(strings.Fields(trimmedDOI), "")
	if strings.Contains(trimmedDOI, "%") {
		if decoded, err := url.PathUnescape(trimmedDOI); err == nil {
			trimmedDOI = decoded
		}
	}
	// A DOI taken from a publisher's page URL keeps the page's tail ("…00283.x/full",
	// Wiley), and one copied from a sentence its full stop ("…05284363."): neither is
	// part of the DOI (Erik, 2026-11-30: 8 such, all unregistered as stored).
	trimmedDOI = reDOIPageTail.ReplaceAllString(trimmedDOI, "")
	// 10.5555 is the ACM Digital Library's prefix for what has no DOI (its URLs carry
	// it): never registered, so not a DOI (Erik, 2026-11-30: 653 such, none resolved).
	if strings.HasPrefix(trimmedDOI, unregisteredDOIPrefix) {
		return ""
	}

	return trimmedDOI
}

// unregisteredDOIPrefix is the ACM Digital Library's DOI-like prefix for items without a DOI.
const unregisteredDOIPrefix = "10.5555/"

// reDOIPageTail is a publisher page's tail, or a full stop, at the end of a DOI.
var reDOIPageTail = regexp.MustCompile(`(/(full|abstract|abs|pdf|epdf|pdfdirect)|\.)$`)

// reDoubledURLScheme is a scheme typed in front of a URL that has one ("http://https://…").
var reDoubledURLScheme = regexp.MustCompile(`^(?i)https?://(https?://)`)

// reURLBreakSpace is a space a line break left in a URL: beside a "-", "/" or ".".
var reURLBreakSpace = regexp.MustCompile(`([-/.]) +| +([/.])`)

// urlWithoutSpaces takes the spaces out of a URL (none is valid in one; Erik,
// 2026-12-13, 13 of them, mostly from line breaks in copied text): a DOI link loses
// them all, a space beside "-", "/" or "." goes, and any other is written %20 (a
// space in a file name).
func urlWithoutSpaces(u string) string {
	if !strings.Contains(u, " ") {
		return u
	}
	if strings.HasPrefix(u, "https://doi.org/") || strings.HasPrefix(u, "http://doi.org/") {
		return strings.ReplaceAll(u, " ", "")
	}
	u = reURLBreakSpace.ReplaceAllString(u, "$1$2")
	return strings.ReplaceAll(u, " ", "%20")
}

// NormaliseURLOriginalValue normalises a urloriginal (the full URL behind a
// shortened url): trimmed, without a doubled scheme. The url field's rewrites (to
// doi.org and the like) are not applied: it is the URL as it was.
func NormaliseURLOriginalValue(_ *TBibTeXLibrary, rawURL string) string {
	return reDoubledURLScheme.ReplaceAllString(strings.TrimSpace(rawURL), "$1")
}

func NormaliseURLValue(l *TBibTeXLibrary, rawURL string) string {
	var trimmedURL string

	// Remove leading/trailing spaces, and a doubled scheme ("http://https://…")
	trimmedURL = reDoubledURLScheme.ReplaceAllString(strings.TrimSpace(rawURL), "$1")
	trimmedURL = urlWithoutSpaces(trimmedURL)
	// Some publishers of BibTeX files use a "{$\_$}" in the URL. We prefer not to.
	// Same with "%5C" which is an encoded \_
	trimmedURL = strings.ReplaceAll(trimmedURL, "%5C_", "_") // an encoded \_ (not "__")
	trimmedURL = strings.ReplaceAll(trimmedURL, "%5C", "_")
	trimmedURL = strings.ReplaceAll(trimmedURL, "\\_", "_")
	trimmedURL = strings.ReplaceAll(trimmedURL, "{$", "")
	trimmedURL = strings.ReplaceAll(trimmedURL, "$}", "")

	// In config file!!!!!
	trimmedURL = strings.ReplaceAll(trimmedURL, "http://ceur-ws.org/", "https://ceur-ws.org/")

	trimmedURL = strings.ReplaceAll(trimmedURL, "https://arxiv.org/abs/", "https://doi.org/10.48550/arXiv.")
	trimmedURL = strings.ReplaceAll(trimmedURL, "http://arxiv.org/abs/", "https://doi.org/10.48550/arXiv.")

	trimmedURL = strings.ReplaceAll(trimmedURL, "http://aisel.aisnet.org/", "https://aisel.aisnet.org/")

	trimmedURL = strings.ReplaceAll(trimmedURL, "http://doi.org/", "https://doi.org/")

	trimmedURL = strings.ReplaceAll(trimmedURL, "http://dx.doi.org/", "https://doi.org/")
	trimmedURL = strings.ReplaceAll(trimmedURL, "https://dx.doi.org/", "https://doi.org/")

	trimmedURL = strings.ReplaceAll(trimmedURL, "http://hdl.handle.net/", "https://doi.org/")
	trimmedURL = strings.ReplaceAll(trimmedURL, "https://hdl.handle.net/", "https://doi.org/")

	trimmedURL = strings.ReplaceAll(trimmedURL, "http://scholarspace.manoa.hawaii.edu/handle/", "https://doi.org/")
	trimmedURL = strings.ReplaceAll(trimmedURL, "https://scholarspace.manoa.hawaii.edu/handle/", "https://doi.org/")

	trimmedURL = strings.ReplaceAll(trimmedURL, "http://onlinelibrary.wiley.com/doi/", "https://doi.org/")
	trimmedURL = strings.ReplaceAll(trimmedURL, "https://onlinelibrary.wiley.com/doi/", "https://doi.org/")

	trimmedURL = strings.ReplaceAll(trimmedURL, "http://press.endocrine.org/doi/abs/", "https://doi.org/")
	trimmedURL = strings.ReplaceAll(trimmedURL, "https://press.endocrine.org/doi/abs/", "https://doi.org/")

	trimmedURL = strings.ReplaceAll(trimmedURL, "http://www.atsjournals.org/doi/abs/", "https://doi.org/")
	trimmedURL = strings.ReplaceAll(trimmedURL, "https://www.atsjournals.org/doi/abs/", "https://doi.org/")

	trimmedURL = strings.ReplaceAll(trimmedURL, "http://www.computer.org/portal/web/csdl/doi/", "https://doi.org/")
	trimmedURL = strings.ReplaceAll(trimmedURL, "https://www.computer.org/portal/web/csdl/doi/", "https://doi.org/")

	trimmedURL = strings.ReplaceAll(trimmedURL, "http://www.mitpressjournals.org/doi/abs/", "https://doi.org/")
	trimmedURL = strings.ReplaceAll(trimmedURL, "https://www.mitpressjournals.org/doi/abs/", "https://doi.org/")

	trimmedURL = strings.ReplaceAll(trimmedURL, "http://www.mitpressjournals.org/doi/", "https://doi.org/")
	trimmedURL = strings.ReplaceAll(trimmedURL, "https://www.tandfonline.com/doi/abs/", "https://doi.org/")

	trimmedURL = strings.ReplaceAll(trimmedURL, "http://www.tandfonline.com/doi/abs/", "https://doi.org/")
	trimmedURL = strings.ReplaceAll(trimmedURL, "https://www.mitpressjournals.org/doi/", "https://doi.org/")

	trimmedURL = strings.ReplaceAll(trimmedURL, "http://doi.ieeecomputersociety.org/", "https://doi.org/")
	trimmedURL = strings.ReplaceAll(trimmedURL, "https://doi.ieeecomputersociety.org/", "https://doi.org/")

	return trimmedURL
}

// Normalize ISSN values to the format 1234-5678
func NormaliseISSNValue(l *TBibTeXLibrary, rawISSN string) string {
	var (
		trimISSNStart = regexp.MustCompile(`^ *ISSN[:]? *`)
		trimmedISSN   string
	)

	// Remove ISSN: from the start
	trimmedISSN = trimISSNStart.ReplaceAllString(rawISSN, "")
	// Sometimes we have multiple ISSN's provided. We only include first one.
	// Sometimes these ISSN's are separated by a space and sometimes by a ","
	trimmedISSN = strings.ReplaceAll(trimmedISSN, ",", " ")
	// Remove remaining leading/trailing spaces
	trimmedISSN = strings.TrimSpace(trimmedISSN)
	// Select the first ISSN number
	trimmedISSN = strings.Split(trimmedISSN, " ")[0]
	// Remove any "-" from the ISSN number, so we can properly re-insert it later.
	trimmedISSN = strings.ReplaceAll(trimmedISSN, "-", "")

	if len(trimmedISSN) == 8 {
		// Add the "-" in the middle again
		trimmedISSN = trimmedISSN[0:4] + "-" + trimmedISSN[4:8]

		// A final check if we have a proper ISSN
		if IsValidISSN(trimmedISSN) {
			return trimmedISSN
		}
	}

	return strings.TrimSpace(rawISSN)
}

// Normalize ISBN values to an ISBN10 or ISBN13 format.
func NormaliseISBNValue(l *TBibTeXLibrary, rawISBN string) string {
	var (
		trimmedISBN   string
		trimISBNStart = regexp.MustCompile(`^ *(ISBN|isbn)[-]?(10|13|)[:]? *`)
	)

	// Remove ISBN: from the start
	trimmedISBN = trimISBNStart.ReplaceAllString(rawISBN, "")
	// Sometimes we have multiple ISBN's provided. We only include first one.
	// Sometimes these ISBN's are separated by a space and sometimes by a ","
	trimmedISBN = strings.ReplaceAll(trimmedISBN, ",", " ")
	// Remove remaining leading/trailing spaces
	trimmedISBN = strings.TrimSpace(trimmedISBN)
	// Select the first ISBN with a right check digit; else the first in the form of one.
	candidates := strings.Fields(trimmedISBN)
	for _, c := range candidates {
		if IsValidISBN(c) {
			return c
		}
	}
	if len(candidates) > 0 && IsValidISBNFormat(candidates[0]) {
		return candidates[0]
	}

	return strings.TrimSpace(rawISBN)
}

// fixDotSeparatedDate converts a dot-separated date (X.Y.YYYY or YYYY.X.Y) to
// YYYY-MM-DD. When the month/day order is ambiguous (both ≤ 12), MM.DD is assumed.
// Returns "" when the format is not recognised or the values are out of range.
func fixDotSeparatedDate(date string) string {
	parts := strings.Split(date, ".")
	if len(parts) != 3 {
		return ""
	}
	a := strings.TrimSpace(parts[0])
	b := strings.TrimSpace(parts[1])
	c := strings.TrimSpace(parts[2])

	var year, d1, d2 string
	switch {
	case IsValidYear(c):
		year, d1, d2 = c, a, b
	case IsValidYear(a):
		year, d1, d2 = a, b, c
	default:
		return ""
	}

	n1, err1 := strconv.Atoi(d1)
	n2, err2 := strconv.Atoi(d2)
	if err1 != nil || err2 != nil || n1 < 1 || n2 < 1 {
		return ""
	}

	var month, day int
	switch {
	case n1 > 12 && n2 >= 1 && n2 <= 12:
		day, month = n1, n2
	case n2 > 12 && n1 >= 1 && n1 <= 12:
		month, day = n1, n2
	case n1 >= 1 && n1 <= 12 && n2 >= 1 && n2 <= 31:
		month, day = n1, n2 // ambiguous: assume MM.DD
	default:
		return ""
	}

	if month < 1 || month > 12 || day < 1 || day > 31 {
		return ""
	}
	return fmt.Sprintf("%s-%02d-%02d", year, month, day)
}

// fixNaturalLanguageDate converts human-readable date strings to YYYY-MM-DD.
// Handles "23 April 2026" and "April 23, 2026" (full and abbreviated month names).
// Returns "" when the format is not recognised or the values are out of range.
func fixNaturalLanguageDate(date string) string {
	var monthNames = map[string]int{
		"january": 1, "jan": 1,
		"february": 2, "feb": 2,
		"march": 3, "mar": 3,
		"april": 4, "apr": 4,
		"may": 5,
		"june": 6, "jun": 6,
		"july": 7, "jul": 7,
		"august": 8, "aug": 8,
		"september": 9, "sep": 9, "sept": 9,
		"october": 10, "oct": 10,
		"november": 11, "nov": 11,
		"december": 12, "dec": 12,
	}

	// Normalise: collapse runs of spaces, strip trailing comma after day
	clean := strings.Join(strings.Fields(date), " ")

	var day, month, year int

	// "DD MonthName YYYY"
	var dayStr, monthName, yearStr string
	if n, _ := fmt.Sscanf(clean, "%s %s %s", &dayStr, &monthName, &yearStr); n == 3 {
		dayStr = strings.TrimRight(dayStr, ",")
		if d, err := strconv.Atoi(dayStr); err == nil {
			if m, ok := monthNames[strings.ToLower(monthName)]; ok {
				if IsValidYear(yearStr) {
					if y, err := strconv.Atoi(yearStr); err == nil {
						day, month, year = d, m, y
					}
				}
			}
		}
	}

	// "MonthName DD, YYYY" or "MonthName DD YYYY"
	if day == 0 {
		if n, _ := fmt.Sscanf(clean, "%s %s %s", &monthName, &dayStr, &yearStr); n == 3 {
			dayStr = strings.TrimRight(dayStr, ",")
			if m, ok := monthNames[strings.ToLower(monthName)]; ok {
				if d, err := strconv.Atoi(dayStr); err == nil {
					if IsValidYear(yearStr) {
						if y, err := strconv.Atoi(yearStr); err == nil {
							day, month, year = d, m, y
						}
					}
				}
			}
		}
	}

	if day < 1 || day > 31 || month < 1 || month > 12 || year == 0 {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", year, month, day)
}

func NormaliseDateValue(l *TBibTeXLibrary, rawDate string) string {
	trimmedDate := strings.TrimSpace(rawDate)

	if IsValidDate(trimmedDate) {
		return trimmedDate
	}

	if fixed := fixDotSeparatedDate(trimmedDate); fixed != "" {
		return fixed
	}

	if fixed := fixNaturalLanguageDate(trimmedDate); fixed != "" {
		return fixed
	}

	return trimmedDate
}

func NormaliseYearValue(l *TBibTeXLibrary, rawYear string) string {
	// Remove leading/trailing spaces
	trimmedYear := strings.TrimSpace(rawYear)

	if IsValidYear(trimmedYear) {
		return trimmedYear
	}

	return strings.TrimSpace(rawYear)
}

func NormaliseGroupsValue(l *TBibTeXLibrary, groups string) string {
	groupSet := TStringSetNew()

	// Generic Setify(string, delimiter) function??
	groupMap := strings.Split(groups, ",")
	for group := range groupMap {
		groupSet.Add(strings.TrimSpace(groupMap[group]))
	}

	return groupSet.Stringify()
}

// NormaliseToAppear is the date an entry became "to appear" (YYYY-MM-DD; Erik, 2026-12-01:
// after six months the checks ask to check whether it is out). A date stays; any yes
// ("yes", "true", "to appear", "forthcoming", "in press", …) is today; anything else is no
// field.
func NormaliseToAppear(_ *TBibTeXLibrary, value string) string {
	v := strings.ToLower(strings.Trim(strings.TrimSpace(value), "{}.()"))
	if IsValidDate(v) {
		return v
	}
	switch v {
	case "yes", "y", "true", "1", "on", "to appear", "forthcoming", "in press", "accepted":
		return time.Now().Format(time.DateOnly)
	}
	return ""
}

// langIDAliases map the other names of a language to its babel name (Erik, 2026-12-01:
// "en", "eng" and "English" are all english, so the default is dropped for each).
var langIDAliases = map[string]string{
	"en": "english", "eng": "english",
	"de": "german", "ger": "german", "deu": "german",
	"nl": "dutch", "dut": "dutch", "nld": "dutch",
	"fr": "french", "fre": "french", "fra": "french",
	"sv": "swedish", "swe": "swedish",
	"pt": "portuguese", "por": "portuguese",
	"es": "spanish", "spa": "spanish",
	"it": "italian", "ita": "italian",
}

// canonicalLangID is language's babel name, in lower case ("" stays "").
func canonicalLangID(language string) string {
	lang := strings.ToLower(strings.TrimSpace(language))
	if alias, ok := langIDAliases[lang]; ok {
		return alias
	}
	return lang
}

// NormaliseLanguageID is the babel name; the library's default language is no langid.
func NormaliseLanguageID(l *TBibTeXLibrary, language string) string {
	lang := canonicalLangID(language)
	if defaultLangID != "" && lang == canonicalLangID(defaultLangID) {
		return ""
	}
	return lang
}

// syncLangID is the langid a generated bib file gets for an entry whose stored langid is
// value: an entry without one is in the library's default language; a language among
// defaults (the bib.config's default_langids) is not written. No defaults: as stored.
func syncLangID(defaults []string, value string) string {
	if len(defaults) == 0 {
		return value
	}
	lang := canonicalLangID(value)
	if lang == "" {
		lang = canonicalLangID(defaultLangID)
		if lang == "" {
			lang = DefaultLangIDFallback
		}
	}
	for _, d := range defaults {
		if canonicalLangID(d) == lang {
			return ""
		}
	}
	return lang
}

// unicodeTextDashes are Unicode's hyphens and dashes in a text, as LaTeX writes them
// (Zotero's report number "CS–94–02"; Erik, 2026-12-25): a field's own normaliser takes
// them from there (a number's "CS--94--02" is "CS-94-02").
var unicodeTextDashes = strings.NewReplacer("\u2010", "-", "\u2011", "-", "\u2012", "--", "\u2013", "--", "\u2014", "---")

// unicodeDashes are Unicode's hyphens and dashes in a page range, as "-".
var unicodeDashes = strings.NewReplacer("\u2010", "-", "\u2011", "-", "\u2012", "-", "\u2013", "-", "\u2014", "-", "\u2212", "-")

func NormalisePagesValue(l *TBibTeXLibrary, pages string) string {
	var trimDashes = regexp.MustCompile(`-+`)

	trimedPageRanges := ""
	// Remove leading/trailing spaces
	trimedPageRanges = strings.TrimSpace(pages)
	// There should be no spaces in page ranges.
	trimedPageRanges = strings.ReplaceAll(trimedPageRanges, " ", "")
	// Unicode's dashes are dashes (v30.473: Zotero's "79–98" stayed as it was).
	trimedPageRanges = unicodeDashes.Replace(trimedPageRanges)
	// We use "--" between start and end page. However, during the Normalisation, we first reduce this to only one "-" to that way Normalise ---, -- and - to a single -.
	trimedPageRanges = trimDashes.ReplaceAllString(trimedPageRanges, "-")

	rangesList := "" // We use this to collect the page range(s)
	comma := ""      // Potentially a comma separating page ranges.

	// We can actually have page ranges, such as 3--5, 8--9
	// In addition, sometimes numbers are prefixed with section/paper numbers: 2:3--4:5
	// We start by splitting the page field based on the comma separated provided page ranges.
	for _, pageRange := range strings.Split(trimedPageRanges, ",") {
		// Within a singular page range, a "-" distinguishes between a starting page and ending page.
		// So we split again.
		trimedPagesList := strings.Split(pageRange, "-")

		switch {
		case len(trimedPagesList) == 0:
			// If we cannot split the page range, we will leave it as is
			rangesList += comma + pageRange

		case len(trimedPagesList) == 1:
			// If we only have one page, we're done with this range
			rangesList += comma + trimedPagesList[0]

		case len(trimedPagesList) == 2:
			// So, we have a start and end page.
			if trimedPagesList[0] == trimedPagesList[1] {
				// If the range covers only one page, we can clean this up to only include the actual page
				rangesList += comma + trimedPagesList[0]
			} else {
				// Now we also need to cater for the fact that the start and end page may be prefixed by a section/paper number.
				// Therefore, we split both page numbers based on the ":" between the section/paper number and the actual page.
				firstPagePair := strings.Split(trimedPagesList[0], ":")
				secondPagePair := strings.Split(trimedPagesList[1], ":")

				if len(firstPagePair) <= 2 && len(secondPagePair) == 1 {
					// If the second page number only contains one number, we can add these page number pars to the ranges
					rangesList += comma + trimedPagesList[0] + "--" + trimedPagesList[1]

				} else if len(firstPagePair) == 2 && len(secondPagePair) == 2 {
					// If both first and last page are prefixed, we need to check of the actually have the same prefix.
					if firstPagePair[0] == secondPagePair[0] {
						// If we have the same prefix, we can drop te second occurrence.
						// So, we prefer e.g. 3:1--10 over 3:1--3:10
						rangesList += comma + trimedPagesList[0] + "--" + secondPagePair[1]

					} else {
						// In the case we have different prefixes, we just include both.
						// For example, 3:5--4:10
						rangesList += comma + trimedPagesList[0] + "--" + trimedPagesList[1]

					}
				} else {
					// Some other page specifications we don't recognise.
					rangesList += comma + pageRange
				}
			}
		default:
			// Some other page specifications we don't recognise.
			rangesList += comma + pageRange
		}

		// If we loop to another page pair, we need to actually add a , when adding the next page pair
		comma = ", "
	}

	return rangesList
}

// The general function call to Normalise field values.
// If a field specific Normalisation function exists, then it is applied.
// Otherwise, we only remove leading/trailing spaces.

// FLIP ORDER of key and field!!
func (l *TBibTeXLibrary) NormaliseFieldValue(field, value string) string {
	value = replaceUnicodeEscapes(value)
	if !literalSourceFields[field] && field != "urloriginal" && field != ShortURLField {
		value = unicodeTextDashes.Replace(value)
	}

	valueNormaliser, hasNormaliser := fieldNormalisers[field]

	if hasNormaliser {
		value = valueNormaliser(l, value)
	} else {
		value = strings.TrimSpace(value)
	}

	// A value that is only braces and whitespace (e.g. "{}", "{{}}", "{ }") is empty.
	if strings.Trim(value, "{} \t") == "" && strings.ContainsAny(value, "{}") {
		return ""
	}

	return value
}

func init() {
	// Define the Normaliser functions.
	fieldNormalisers = TFieldNormalisers{}
	fieldNormalisers["address"] = NormaliseAddressValue
	fieldNormalisers["author"] = NormaliseNamesString
	fieldNormalisers["booktitle"] = NormaliseBooktitleValue
	fieldNormalisers["doi"] = NormaliseDOIValue
	fieldNormalisers["editor"] = NormaliseNamesString
	fieldNormalisers["howpublished"] = NormaliseLiteralString
	fieldNormalisers["groups"] = NormaliseGroupsValue
	fieldNormalisers["institution"] = NormaliseLiteralString
	fieldNormalisers["isbn"] = NormaliseISBNValue
	fieldNormalisers["issn"] = NormaliseISSNValue
	fieldNormalisers["journal"] = NormaliseTitleString
	fieldNormalisers["langid"] = NormaliseLanguageID
	fieldNormalisers[ToAppearField] = NormaliseToAppear
	fieldNormalisers[PubStateField] = NormalisePubState
	fieldNormalisers[BibLaTeXTypeField] = func(_ *TBibTeXLibrary, v string) string { return strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "@"))) }
	fieldNormalisers["number"] = NormaliseNumberValue
	fieldNormalisers["organization"] = NormaliseLiteralString
	fieldNormalisers["pages"] = NormalisePagesValue
	fieldNormalisers["publisher"] = NormaliseLiteralString
	fieldNormalisers["school"] = NormaliseLiteralString
	fieldNormalisers["series"] = NormaliseLiteralString
	fieldNormalisers[TitleField] = NormaliseBooktitleValue
	fieldNormalisers["url"] = NormaliseURLValue
	fieldNormalisers["urloriginal"] = NormaliseURLOriginalValue
	fieldNormalisers[ShortURLField] = NormaliseURLOriginalValue
	fieldNormalisers["urldate"] = NormaliseDateValue
	fieldNormalisers["year"] = NormaliseYearValue
}
