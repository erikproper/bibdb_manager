/*
 *
 * Module:    bibdb_manager
 * Component:
 * - pdf
 *   - pdf_title
 *
 * A PDF's own title (its metadata), as a plausibility check that a PDF is the
 * entry's (PROJECT.md step 25.3, Erik 2026-11-26): read from the file itself (the
 * Info dictionary's /Title, else the XMP dc:title; also inside compressed object and
 * metadata streams, v30.218), and compared with the entry's
 * title by their words. No title, or a useless one ("Microsoft Word - x.doc"):
 * no check. A wrong one can be waived per entry (MetaPropPdfTitleWaived).
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 29.11.2026
 *
 */

package main

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"fmt"
	"html"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
)

var (
	rePDFInfoRef  = regexp.MustCompile(`/Info\s+(\d+)\s+(\d+)\s+R`)
	rePDFTitle    = regexp.MustCompile(`/Title\s*(\((?:\\.|[^\\)])*\)|<[0-9A-Fa-f\s]*>)`)
	reXMPTitle    = regexp.MustCompile(`(?s)<dc:title>\s*<rdf:Alt>\s*<rdf:li[^>/]*>([^<]*)</rdf:li>`)
	reUselessName = regexp.MustCompile(`(?i)^(microsoft (word|powerpoint)|powerpoint presentation$|internal document$|untitled|title\b|document\d*$|pii:|lecture notes in|main title|paper\s*-|doi:|slide \d)|\.(docx?|pdf|dvi|tex|ps|rtf|indd|qxd)$|_`)
	// reSeriesPrefix is a series and volume before a PDF's title ("LNBIP 174 - ").
	reSeriesPrefix = regexp.MustCompile(`^(LNCS|LNBIP|LNAI|IFIP AICT|CCIS|AISC|LNISO|LNI)\s*\d+\s*[-–:]\s*`)
)

// pdfTitle is the title in a PDF's metadata, or "" when it has none: the Info
// dictionary's /Title (a plain object, or one inside a compressed object stream), else
// the XMP dc:title (plain, or in a compressed metadata stream).
func pdfTitle(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if refs := rePDFInfoRef.FindAllSubmatch(data, -1); len(refs) > 0 {
		ref := refs[len(refs)-1]
		header := []byte(string(ref[1]) + " " + string(ref[2]) + " obj")
		found := false
		for from := 0; ; {
			i := bytes.Index(data[from:], header)
			if i < 0 {
				break
			}
			at := from + i
			if at == 0 || !isPDFDigit(data[at-1]) {
				found = true
				obj := data[at:]
				if end := bytes.Index(obj, []byte("endobj")); end >= 0 {
					obj = obj[:end]
				}
				if t := infoTitle(obj); t != "" {
					return t
				}
			}
			from = at + len(header)
		}
		if !found {
			if n, err := strconv.Atoi(string(ref[1])); err == nil {
				if t := infoTitle(pdfObjectInStreams(data, n)); t != "" {
					return t
				}
			}
		}
	}
	if m := reXMPTitle.FindSubmatch(data); m != nil {
		return strings.TrimSpace(html.UnescapeString(string(m[1])))
	}
	for _, st := range pdfStreams(data, reXMPStreamDict) {
		if m := reXMPTitle.FindSubmatch(st); m != nil {
			return strings.TrimSpace(html.UnescapeString(string(m[1])))
		}
	}
	return ""
}

// infoTitle is the /Title of an Info dictionary, or "".
func infoTitle(obj []byte) string {
	if m := rePDFTitle.FindSubmatch(obj); m != nil {
		return strings.TrimSpace(decodePDFString(m[1]))
	}
	return ""
}

var (
	reObjStmDict    = regexp.MustCompile(`/Type\s*/ObjStm`)
	reXMPStreamDict = regexp.MustCompile(`/Subtype\s*/XML`)
	reStreamN       = regexp.MustCompile(`/N\s+(\d+)`)
	reStreamFirst   = regexp.MustCompile(`/First\s+(\d+)`)
	reStreamLength  = regexp.MustCompile(`/Length\s+(\d+)(\s+\d+\s+R)?`)
)

// pdfObjectInStreams is object n as it is stored in one of the PDF's compressed object
// streams (PDF 1.5), or nil: a stream's start lists its objects' numbers and offsets.
func pdfObjectInStreams(data []byte, n int) []byte {
	for _, st := range pdfStreamsWithDict(data, reObjStmDict) {
		count, first := pdfDictInt(st.dict, reStreamN), pdfDictInt(st.dict, reStreamFirst)
		if count <= 0 || first <= 0 || first > len(st.data) {
			continue
		}
		nums := strings.Fields(string(st.data[:first]))
		for i := 0; i+1 < len(nums) && i/2 < count; i += 2 {
			if num, _ := strconv.Atoi(nums[i]); num != n {
				continue
			}
			from, _ := strconv.Atoi(nums[i+1])
			to := len(st.data) - first
			if i+3 < len(nums) {
				to, _ = strconv.Atoi(nums[i+3])
			}
			if from < 0 || to < from || first+to > len(st.data) {
				return nil
			}
			return st.data[first+from : first+to]
		}
	}
	return nil
}

func pdfDictInt(dict []byte, re *regexp.Regexp) int {
	if m := re.FindSubmatch(dict); m != nil {
		v, _ := strconv.Atoi(string(m[1]))
		return v
	}
	return -1
}

type tPDFStream struct{ dict, data []byte }

// pdfStreams are the (decompressed) contents of the PDF's streams whose dictionary
// matches re.
func pdfStreams(data []byte, re *regexp.Regexp) [][]byte {
	var out [][]byte
	for _, st := range pdfStreamsWithDict(data, re) {
		out = append(out, st.data)
	}
	return out
}

// pdfStreamsWithDict are the PDF's streams whose dictionary matches re, with their
// contents decompressed (FlateDecode; another filter: left out).
func pdfStreamsWithDict(data []byte, re *regexp.Regexp) []tPDFStream {
	var out []tPDFStream
	kw := []byte("stream")
	for from := 0; ; {
		i := bytes.Index(data[from:], kw)
		if i < 0 {
			break
		}
		at := from + i
		from = at + len(kw)
		if at >= 3 && string(data[at-3:at]) == "end" {
			continue // endstream
		}
		start := bytes.LastIndex(data[max(0, at-4096):at], []byte(" obj"))
		if start < 0 {
			continue
		}
		dict := data[max(0, at-4096)+start : at]
		if !re.Match(dict) {
			continue
		}
		body := at + len(kw)
		if body < len(data) && data[body] == '\r' {
			body++
		}
		if body < len(data) && data[body] == '\n' {
			body++
		}
		end := -1
		if m := reStreamLength.FindSubmatch(dict); m != nil && len(m[2]) == 0 {
			if l, _ := strconv.Atoi(string(m[1])); l > 0 && body+l <= len(data) {
				end = body + l
			}
		}
		if end < 0 {
			e := bytes.Index(data[body:], []byte("endstream"))
			if e < 0 {
				continue
			}
			end = body + e
		}
		raw := data[body:end]
		switch {
		case bytes.Contains(dict, []byte("/FlateDecode")):
			r, err := zlib.NewReader(bytes.NewReader(raw))
			if err != nil {
				continue
			}
			dec, _ := io.ReadAll(io.LimitReader(r, 64<<20)) // what inflates before an error
			r.Close()
			out = append(out, tPDFStream{dict, dec})
		case !bytes.Contains(dict, []byte("/Filter")):
			out = append(out, tPDFStream{dict, raw})
		}
		from = end
	}
	return out
}

func isPDFDigit(b byte) bool { return b >= '0' && b <= '9' }

// decodePDFString decodes a PDF string, literal "(…)" or hex "<…>": UTF-16 when it
// starts with a byte order mark, else PDFDocEncoding (taken as Latin-1).
func decodePDFString(s []byte) string {
	var raw []byte
	if s[0] == '<' {
		h := strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, string(s[1:len(s)-1]))
		if len(h)%2 == 1 {
			h += "0"
		}
		raw, _ = hex.DecodeString(h)
	} else {
		body := s[1 : len(s)-1]
		for i := 0; i < len(body); i++ {
			c := body[i]
			if c != '\\' || i+1 >= len(body) {
				raw = append(raw, c)
				continue
			}
			i++
			switch e := body[i]; e {
			case 'n':
				raw = append(raw, '\n')
			case 'r':
				raw = append(raw, '\r')
			case 't':
				raw = append(raw, '\t')
			case 'b', 'f':
			case '\n', '\r':
			default:
				if e >= '0' && e <= '7' {
					j := i
					for j < len(body) && j < i+3 && body[j] >= '0' && body[j] <= '7' {
						j++
					}
					v, _ := strconv.ParseUint(string(body[i:j]), 8, 8)
					raw = append(raw, byte(v))
					i = j - 1
				} else {
					raw = append(raw, e)
				}
			}
		}
	}
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		u := make([]uint16, 0, len(raw)/2)
		for i := 2; i+1 < len(raw); i += 2 {
			u = append(u, uint16(raw[i])<<8|uint16(raw[i+1]))
		}
		return string(utf16.Decode(u))
	}
	r := make([]rune, len(raw))
	for i, b := range raw {
		r[i] = rune(b)
	}
	return string(r)
}

// usablePDFTitle tells whether a PDF's title says something: not a file name, not
// a word processor's placeholder, at least two words.
func usablePDFTitle(t string) bool {
	t = strings.TrimSpace(t)
	if !strings.Contains(t, " ") || reUselessName.MatchString(t) || len(titleWords(t)) < 2 {
		return false
	}
	// Garbled bytes (an encrypted PDF's strings): mostly letters and spaces, else no title.
	letters, all := 0, 0
	for _, r := range t {
		all++
		if unicode.IsLetter(r) && r < 0x250 || r == ' ' {
			letters++
		}
		if unicode.IsControl(r) {
			return false
		}
	}
	return letters*10 >= all*8
}

// titleWords are a title's words, lower case, accents and TeX gone, of three
// letters or more.
func titleWords(t string) []string {
	t = foldAccents(strings.ToLower(texToText(t)))
	var out []string
	for _, w := range strings.FieldsFunc(t, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len([]rune(w)) >= 3 {
			out = append(out, w)
		}
	}
	return out
}

// foldAccents drops the accents of the common Latin letters.
func foldAccents(s string) string {
	return strings.NewReplacer("á", "a", "à", "a", "â", "a", "ä", "a", "ã", "a", "å", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
		"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "ö", "o", "õ", "o", "ø", "o", "ú", "u", "ù", "u",
		"û", "u", "ü", "u", "ñ", "n", "ç", "c", "ß", "ss", "ý", "y", "ÿ", "y").Replace(s)
}

// titlesPlausible tells whether a PDF titled pdfT can be the entry titled entryT:
// the one starts with the other (a subtitle left out), or most of the entry's
// title words are in the PDF's.
func titlesPlausible(entryT, pdfT string) bool {
	e, p := titleWords(entryT), titleWords(reSeriesPrefix.ReplaceAllString(strings.TrimSpace(pdfT), ""))
	if len(e) == 0 || len(p) == 0 {
		return true
	}
	je, jp := strings.Join(e, " "), strings.Join(p, " ")
	if strings.HasPrefix(je, jp) || strings.HasPrefix(jp, je) {
		return true
	}
	inPDF := map[string]bool{}
	for _, w := range p {
		inPDF[w] = true
	}
	found := 0
	for _, w := range e {
		if inPDF[w] {
			found++
		}
	}
	if found*10 >= len(e)*6 {
		return true
	}
	// A shortened title: nearly all of the PDF's words are in the entry's title.
	inEntry := map[string]bool{}
	for _, w := range e {
		inEntry[w] = true
	}
	shared := 0
	for _, w := range p {
		if inEntry[w] {
			shared++
		}
	}
	return len(p) >= 3 && shared*10 >= len(p)*8
}

// pdfTitleMismatch is the title of the PDF at path when it is usable, the entry's
// title is known, and the two do not plausibly match, unless that very title was
// waived for the entry (MetaPropPdfTitleWaived: its metadata is wrong); "" else.
func (l *TBibTeXLibrary) pdfTitleMismatch(key, path string) string {
	entryT := l.EntryFieldValueity(key, "title")
	if entryT == "" {
		return ""
	}
	t := pdfTitle(path)
	if !usablePDFTitle(t) || titlesPlausible(entryT, t) {
		return ""
	}
	if l.GetMetadata(key, MetaPropPdfTitleWaived) == t {
		return ""
	}
	// A child's PDF cut from its crossref parent's carries the parent's metadata: its
	// title fits the parent's, or a title waived for the parent (Erik, 2026-11-26).
	if parent := l.crossrefParent(key); parent != "" {
		if pt := l.EntryFieldValueity(parent, "title"); pt != "" && titlesPlausible(pt, t) {
			return ""
		}
		if l.GetMetadata(parent, MetaPropPdfTitleWaived) == t {
			return ""
		}
	}
	// The PDF's text shows the entry's title: its metadata is wrong, which is waived at
	// once, without a question (Erik, 2026-11-26: "the crap that is in there").
	if titleInText(entryT, firstPagesText(path)) {
		l.SetMetadata(key, MetaPropPdfTitleWaived, t)
		messagef("Entry %s: its PDF's metadata title %q is wrong (its first page shows the entry's title): waived.\n", key, t)
		return ""
	}
	return t
}

// firstPagesText is the text of a PDF's first two pages (pdftotext), or of its first
// page read by OCR when it has no text (a scan: pdftoppm, tesseract); "" when neither
// is there.
func firstPagesText(path string) string {
	if out, err := exec.Command("pdftotext", "-f", "1", "-l", "2", path, "-").Output(); err == nil && len(strings.TrimSpace(string(out))) > 20 {
		return string(out)
	}
	dir, err := os.MkdirTemp("", "pdfpage")
	if err != nil {
		return ""
	}
	defer os.RemoveAll(dir)
	if exec.Command("pdftoppm", "-f", "1", "-l", "1", "-r", "150", "-png", path, filepath.Join(dir, "p")).Run() != nil {
		return ""
	}
	pages, _ := filepath.Glob(filepath.Join(dir, "p*.png"))
	if len(pages) == 0 {
		return ""
	}
	out, err := exec.Command("tesseract", pages[0], "stdout").Output()
	if err != nil {
		return ""
	}
	return string(out)
}

// titleInText tells whether a title is printed in text (a PDF's first pages): its
// words in a row, or, for a title of four words or more, nearly all of them (a line
// break, a hyphen, an OCR slip).
func titleInText(title, text string) bool {
	tw := titleWords(title)
	if len(tw) == 0 || text == "" {
		return false
	}
	xw := titleWords(text)
	if strings.Contains(" "+strings.Join(xw, " ")+" ", " "+strings.Join(tw, " ")+" ") {
		return true
	}
	if len(tw) < 4 {
		return false
	}
	in := map[string]bool{}
	for _, w := range xw {
		in[w] = true
	}
	found := 0
	for _, w := range tw {
		if in[w] {
			found++
		}
	}
	return found*100 >= len(tw)*85
}

// crossrefParent is key's crossref parent in the library, or "".
func (l *TBibTeXLibrary) crossrefParent(key string) string {
	c := l.EntryFieldValueity(key, "crossref")
	if c == "" {
		return ""
	}
	if p := l.MapEntryKey(c); p != "" {
		return p
	}
	return c
}

// askPDFTitleOrParent asks about a PDF of key whose title t does not match: when its
// crossref parent's PDF has that same title (the child's was cut from it), about the
// parent's PDF first, whose waiver then holds for all its children; else about key's.
func (l *TBibTeXLibrary) askPDFTitleOrParent(key, path, t string) {
	if parent := l.crossrefParent(key); parent != "" {
		pp := l.FilesRoot + l.FilesFolder + parent + ".pdf"
		if FileExists(pp) && pdfTitle(pp) == t && l.pdfTitleMismatch(parent, pp) == t {
			l.askPDFTitle(parent, pp, t, "The PDF of "+parent+" (the crossref parent of "+key+", whose PDF has the same title)",
				"yes: its metadata is wrong (waive, also for its children)", "skip")
			if l.pdfTitleMismatch(key, path) == "" || l.QuitWasRequested() {
				return
			}
		}
	}
	l.askPDFTitle(key, path, t, "The PDF of "+key, "yes: its metadata is wrong (waive)", "skip")
}

// askPDFTitle asks what to do with a PDF of key whose title (pdfT) does not match
// the entry's. thePDF names it in the question ("The PDF of …", "The new PDF in
// Downloads"). It answers true when the PDF is to be kept as the entry's: then its
// title is waived for the entry (the metadata is wrong). Nobody to ask: a warning,
// and false.
func (l *TBibTeXLibrary) askPDFTitle(key, path, pdfT, thePDF, keep, other string) bool {
	warning := fmt.Sprintf("%s is titled %q; entry %s is titled %q.", thePDF, pdfT, key, texToText(l.EntryFieldValueity(key, "title")))
	if !isTTY {
		l.Warning("Entry %s: %s", key, warning)
		return false
	}
	if answerOf(&TQuestion{Kind: "choice", Key: key, Text: "Is it the entry's PDF?", Warning: warning, PDF: path,
		Options: []TQuestionOption{{Key: "w", Label: keep}, {Key: "s", Label: other}, {Key: "q", Label: "stop"}}}) == "w" {
		l.SetMetadata(key, MetaPropPdfTitleWaived, pdfT)
		return true
	}
	return false
}

// CheckNewPDFTitle checks the title of a PDF just added to key (downloaded with its
// faded PDF icon or Download PDF, or dropped on it; Erik, 2026-11-27): a natural
// moment to cross-check. A mismatch the first page does not settle is asked about:
// keep it (and waive its metadata title), or move it to the Trash.
func (l *TBibTeXLibrary) CheckNewPDFTitle(key string) bool {
	path := l.FilesRoot + l.FilesFolder + key + ".pdf"
	if !FileExists(path) {
		messagef("%s has no PDF.\n", key)
		return false
	}
	t := l.pdfTitleMismatch(key, path)
	if t == "" {
		return true
	}
	warning := fmt.Sprintf("The PDF just added to %s is titled %q; the entry is titled %q.", key, t, texToText(l.EntryFieldValueity(key, "title")))
	if !isTTY {
		l.Warning("Entry %s: %s", key, warning)
		return true
	}
	switch answerOf(&TQuestion{Kind: "choice", Key: key, Text: "Is it the entry's PDF?", Warning: warning, PDF: path,
		Options: []TQuestionOption{{Key: "w", Label: "yes: its metadata is wrong (waive)"}, {Key: "r", Label: "no: move it to the Trash"}, {Key: "q", Label: "stop"}}}) {
	case "w":
		l.SetMetadata(key, MetaPropPdfTitleWaived, t)
	case "r":
		if l.moveToLibraryTrash(path) {
			delete(l.PDFFiles, key)
			messagef("The PDF of %s is in the Trash.\n", key)
			return false
		}
	}
	return true
}
