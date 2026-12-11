package main

// pdf_text.go — the text of a PDF's pages for agents (bib_pdf_text): the page
// count, which pages have no readable text, and OCR of those on request.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var pdfInfoPagesPattern = regexp.MustCompile(`(?m)^Pages:\s+(\d+)`)

// pdfPageCount is the number of pages of the PDF at path (pdfinfo), or 0 when unknown.
func pdfPageCount(path string) int {
	out, err := exec.Command("pdfinfo", path).Output()
	if err != nil {
		return 0
	}
	if m := pdfInfoPagesPattern.FindSubmatch(out); m != nil {
		n, _ := strconv.Atoi(string(m[1]))
		return n
	}
	return 0
}

// pdfTextPages answers pages from..to of the PDF at path: their text, the PDF's
// page count, and the pages without readable text (a2), which are OCR'd when ocr is
// set. A range past the last page is no error (a1): it gives fewer or no pages.
func pdfTextPages(key, path string, from, to int, ocr bool) (any, error) {
	answer := map[string]any{"key": key, "from": from}
	total := pdfPageCount(path)
	if total > 0 {
		answer["total_pdf_pages"] = total
		if from > total {
			answer["pages"] = []string{}
			answer["note"] = fmt.Sprintf("page %d is past the last page (%d)", from, total)
			return answer, nil
		}
		if to > total {
			to = total
			answer["note"] = fmt.Sprintf("the PDF ends at page %d", total)
		}
	}
	answer["to"] = to
	out, err := exec.Command("pdftotext", "-f", fmt.Sprint(from), "-l", fmt.Sprint(to), "-layout", path, "-").Output()
	if err != nil {
		return nil, fmt.Errorf("the text of pages %d-%d of %s could not be extracted: %s", from, to, key, err)
	}
	pages := strings.Split(string(out), "\f")
	if len(pages) > 0 && strings.TrimSpace(pages[len(pages)-1]) == "" {
		pages = pages[:len(pages)-1]
	}
	var unreadable, ocrd []int
	for i, text := range pages {
		if pageTextReadable(text) {
			continue
		}
		page := from + i
		if !ocr {
			unreadable = append(unreadable, page)
			continue
		}
		if text, err := pdfPageOCR(path, page); err == nil && pageTextReadable(text) {
			pages[i] = text
			ocrd = append(ocrd, page)
		} else {
			unreadable = append(unreadable, page)
		}
	}
	answer["pages"] = pages
	if len(unreadable) > 0 {
		answer["unreadable"] = unreadable
		if !ocr {
			answer["hint"] = "the unreadable pages have no extractable text: ask again with ocr: true"
		}
	}
	if len(ocrd) > 0 {
		answer["ocr"] = ocrd
	}
	return answer, nil
}

// pageTextReadable tells whether a page's extracted text reads as text: enough of
// it, few control or private-use characters, and most words with a vowel (glyph
// garbage from a font without a usable encoding has none of these).
func pageTextReadable(text string) bool {
	var all, bad int
	for _, r := range text {
		if unicode.IsSpace(r) {
			continue
		}
		all++
		if unicode.IsControl(r) || unicode.Is(unicode.Co, r) || r == unicode.ReplacementChar {
			bad++
		}
	}
	if all < 20 || bad*10 > all {
		return false
	}
	var words, voweled int
	for _, w := range strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) }) {
		if len([]rune(w)) < 2 {
			continue
		}
		words++
		if strings.ContainsAny(strings.ToLower(w), "aeiouyàáâäèéêëìíîïòóôöùúûü") {
			voweled++
		}
	}
	return words == 0 || voweled*2 >= words
}

// pdfPageOCR reads one page of the PDF at path by OCR: pdftoppm renders it, tesseract reads it.
func pdfPageOCR(path string, page int) (string, error) {
	dir, err := os.MkdirTemp("", "bibdb-ocr-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	base := filepath.Join(dir, "page")
	p := fmt.Sprint(page)
	if err := exec.Command("pdftoppm", "-f", p, "-l", p, "-r", "300", "-gray", "-png", "-singlefile", path, base).Run(); err != nil {
		return "", err
	}
	out, err := exec.Command("tesseract", base+".png", "-", "-l", "eng").Output()
	return string(out), err
}
