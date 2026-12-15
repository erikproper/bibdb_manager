/*
 *
 * Module:    bibdb_manager
 * Component:
 * - service
 *   - pdf_split
 *
 * Splitting a volume's PDF into its papers' PDFs (Erik, 2026-12-07: "one task button,
 * triggering a sequence of two steps; for each registered AI, offer a button"). Based on
 * the manual run of 2026-12-06 ($HOME/BiBTeX.LocalDB/pdf_split/cut_child_pdfs.py).
 *
 * The task, from the PDF line of a volume (proceedings, book) whose papers lack a PDF:
 *
 * 1. Place the papers: per child, the first and last page in the volume's PDF.
 *    - The page finder (no AI): pdftotext per page; a child's first page is the one near
 *      its printed first page with its title in the top lines and an author's surname
 *      under it; running heads and tables of contents do not count. An unclear child
 *      takes the candidate whose offset (PDF page − printed page) is a placed neighbour's
 *      and that lies between the neighbours. A child that runs one or two pages into the
 *      next ends before it; a larger overlap means both are left open.
 *    - The children it cannot place go to the AI of the button, which reads the pages
 *      (bib_pdf_text) and proposes their pages with bib_propose (field pdf_pages, the
 *      value "first-last", PDF pages of the volume's PDF). An AI never cuts.
 * 2. Cut: per placed child, Ghostscript writes the pages as <child key>.pdf in the files
 *    folder (only the fonts and images those pages use), never over an existing PDF.
 *    The finder's placements are cut at once; the AI's when the person applies its
 *    proposal in the Dialogue tab (-cut_pdf per row).
 *
 * Creator: Henderik A. Proper (e.proper@acm.org), Luxembourg, in collaboration with Claude.ai
 *
 * Version of: 07.12.2026
 *
 */

package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// PDFPagesField is the pseudo field of a proposal that places a child in its parent's
// PDF: "first-last", PDF pages. Applying it cuts the child's PDF; it is never stored.
const PDFPagesField = "pdf_pages"

const (
	splitWindow   = 40 // pages around the printed first page that are searched
	splitTopLines = 10
	splitClient   = "page finder"
)

// TSplitChild is a child of a volume, and where the finder placed it (First 0: open).
type TSplitChild struct {
	Key        string `json:"key"`
	Title      string `json:"title"`
	Author     string `json:"author,omitempty"`
	Pages      string `json:"pages,omitempty"` // printed
	First      int    `json:"first,omitempty"` // PDF pages
	Last       int    `json:"last,omitempty"`
	Why        string `json:"why,omitempty"`        // why it is open
	Candidates []int  `json:"candidates,omitempty"` // possible first pages, when unclear
}

// TSplitPlan is the finder's outcome for a volume.
type TSplitPlan struct {
	Parent   string        `json:"parent"`
	PDFPages int           `json:"pdf_pages"`
	Placed   []TSplitChild `json:"placed"`
	Open     []TSplitChild `json:"open"`
	HavePDF  int           `json:"have_pdf"` // children with a PDF of their own already
	Problem  string        `json:"problem,omitempty"`
}

// splitChildren are the children of parent without a PDF of their own, and how many
// have one.
func splitChildren(ro *sql.DB, parent string) ([]TSplitChild, int) {
	rows, err := ro.Query(`SELECT entry_key FROM bib_entries WHERE field = 'crossref' AND value = ? ORDER BY entry_key`, parent)
	if err != nil {
		return nil, 0
	}
	var keys []string
	for rows.Next() {
		var k string
		if rows.Scan(&k) == nil {
			keys = append(keys, k)
		}
	}
	rows.Close()
	var out []TSplitChild
	have := 0
	for _, k := range keys {
		if FileExists(entryPDFPath(k)) {
			have++
			continue
		}
		c := TSplitChild{Key: k}
		fields, err := ro.Query(`SELECT field, value FROM bib_entries WHERE entry_key = ? AND field IN ('title', 'author', 'editor', 'pages')`, k)
		if err != nil {
			continue
		}
		editor := ""
		for fields.Next() {
			var f, v string
			if fields.Scan(&f, &v) != nil {
				continue
			}
			switch f {
			case "title":
				c.Title = v
			case "author":
				c.Author = v
			case "editor":
				editor = v
			case "pages":
				c.Pages = v
			}
		}
		fields.Close()
		if c.Author == "" {
			c.Author = editor
		}
		out = append(out, c)
	}
	return out, have
}

// --- the page finder ---

var (
	reSplitTeX     = regexp.MustCompile(`\\[a-zA-Z]+\s*|[{}\\'"` + "`" + `^~]`)
	reSplitWord    = regexp.MustCompile(`[a-z0-9]+`)
	reSplitTOC     = regexp.MustCompile(`(\. ){4,}|\.{6,}`)
	reSplitHead    = regexp.MustCompile(`^\s*\d+\s|\s\d+\s*$`)
	reSplitRange   = regexp.MustCompile(`^(\d+)\s*-+\s*(\d+)$`)
	reSplitNumber  = regexp.MustCompile(`^\d+$`)
	reSplitAuthors = regexp.MustCompile(`\s+and\s+`)
)

// splitWords are a text's words, without LaTeX commands, braces and accents, in lower case.
func splitWords(text string) []string {
	text = reSplitTeX.ReplaceAllString(text, "")
	var b strings.Builder
	for _, r := range norm.NFKD.String(text) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return reSplitWord.FindAllString(strings.ToLower(b.String()), -1)
}

// splitSurnames are the authors' surnames' words (of three letters or more).
func splitSurnames(author string) map[string]bool {
	out := map[string]bool{}
	for _, name := range reSplitAuthors.Split(author, -1) {
		name = strings.TrimSpace(name)
		if name == "" || name == "others" {
			continue
		}
		last := name
		if i := strings.Index(name, ","); i >= 0 {
			last = name[:i]
		} else if f := strings.Fields(name); len(f) > 0 {
			last = f[len(f)-1]
		}
		for _, w := range splitWords(last) {
			if len(w) >= 3 {
				out[w] = true
			}
		}
	}
	return out
}

// splitScore is how much a page looks like the child's first page: the share of its
// title words in the top lines, when an author's surname is under them (0 otherwise).
func splitScore(titleWords []string, names map[string]bool, page string) float64 {
	if len(titleWords) == 0 {
		return 0
	}
	var lines []string
	toc := 0
	for _, l := range strings.Split(page, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
			if reSplitTOC.MatchString(l) {
				toc++
			}
		}
	}
	if toc >= 3 {
		return 0 // a table of contents
	}
	if len(lines) > 0 && reSplitHead.MatchString(lines[0]) {
		lines = lines[1:] // a running head (title or authors with the page number)
	}
	top := map[string]bool{}
	for _, w := range splitWords(strings.Join(lines[:min(splitTopLines, len(lines))], " ")) {
		top[w] = true
	}
	if len(names) > 0 {
		found := false
		for _, w := range splitWords(strings.Join(lines[:min(2*splitTopLines, len(lines))], " ")) {
			found = found || names[w]
		}
		if !found {
			return 0 // the authors are on a first page, under the title
		}
	}
	n := 0
	for _, w := range titleWords {
		if top[w] {
			n++
		}
	}
	return float64(n) / float64(len(titleWords))
}

// splitPrinted is a printed page range (from, to), ok false when there is none.
func splitPrinted(pages string) (int, int, bool) {
	pages = strings.TrimSpace(pages)
	if m := reSplitRange.FindStringSubmatch(pages); m != nil {
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		return a, b, true
	}
	if reSplitNumber.MatchString(pages) {
		a, _ := strconv.Atoi(pages)
		return a, a, true
	}
	return 0, 0, false
}

// splitSpan places c from its first PDF page, by its printed length.
func splitSpan(c *TSplitChild, first, printedFrom, printedTo, pdfPages int) {
	last := first + printedTo - printedFrom
	if last > pdfPages {
		c.Why = fmt.Sprintf("pages %d-%d run past the PDF's end (%d)", first, last, pdfPages)
		return
	}
	c.First, c.Last, c.Why, c.Candidates = first, last, "", nil
}

// splitFind places one child, or says why not (with the candidates when unclear).
func splitFind(c *TSplitChild, pages []string) {
	from, to, ok := splitPrinted(c.Pages)
	if !ok {
		c.Why = "no printed pages"
		return
	}
	var titleWords []string
	for _, w := range splitWords(c.Title) {
		if len(w) >= 4 {
			titleWords = append(titleWords, w)
		}
	}
	if len(titleWords) == 0 {
		titleWords = splitWords(c.Title)
	}
	names := splitSurnames(c.Author)
	type scored struct {
		score float64
		page  int
	}
	var all []scored
	for p := max(1, from-splitWindow); p <= min(len(pages), from+splitWindow); p++ {
		all = append(all, scored{splitScore(titleWords, names, pages[p-1]), p})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].score != all[j].score {
			return all[i].score > all[j].score
		}
		return all[i].page > all[j].page
	})
	if len(all) == 0 || all[0].score < 0.8 {
		c.Why = "title not found at the top of a page"
		return
	}
	var close []int
	for _, s := range all {
		if s.score >= max(0.8, all[0].score-0.1) {
			close = append(close, s.page)
		}
	}
	sort.Ints(close)
	if len(close) > 1 && !(len(close) == 2 && close[1]-close[0] == 1) {
		parts := make([]string, len(close))
		for i, p := range close {
			parts[i] = strconv.Itoa(p)
		}
		c.Why, c.Candidates = "no clear first page (pages "+strings.Join(parts, ", ")+")", close
		return
	}
	splitSpan(c, close[0], from, to, len(pages)) // of two adjacent pages, the first (the next has a running head)
}

// splitPlace places the children in the pages (index 0 is page 1).
func splitPlace(children []TSplitChild, pages []string) {
	for i := range children {
		splitFind(&children[i], pages)
	}
	// An unclear child takes the candidate whose offset is a placed neighbour's, and
	// that lies between the neighbours.
	var order []int
	for i, c := range children {
		if _, _, ok := splitPrinted(c.Pages); ok {
			order = append(order, i)
		}
	}
	printedFrom := func(i int) int { a, _, _ := splitPrinted(children[i].Pages); return a }
	sort.SliceStable(order, func(a, b int) bool { return printedFrom(order[a]) < printedFrom(order[b]) })
	for n, i := range order {
		c := &children[i]
		if c.First > 0 || len(c.Candidates) == 0 {
			continue
		}
		prev, next := -1, -1
		for m := n - 1; m >= 0 && prev < 0; m-- {
			if children[order[m]].First > 0 {
				prev = order[m]
			}
		}
		for m := n + 1; m < len(order) && next < 0; m++ {
			if children[order[m]].First > 0 {
				next = order[m]
			}
		}
		offsets := map[int]bool{}
		lo, hi := 0, len(pages)+1
		if prev >= 0 {
			offsets[children[prev].First-printedFrom(prev)] = true
			lo = children[prev].Last
		}
		if next >= 0 {
			offsets[children[next].First-printedFrom(next)] = true
			hi = children[next].First
		}
		var fit []int
		for _, p := range c.Candidates {
			if offsets[p-printedFrom(i)] && lo < p && p < hi {
				fit = append(fit, p)
			}
		}
		if len(fit) == 1 {
			from, to, _ := splitPrinted(c.Pages)
			splitSpan(c, fit[0], from, to, len(pages))
		}
	}
	// A child that runs one or two pages into the next ends before it (printed ranges off
	// by one); a larger overlap means a wrong place: both are left open.
	var placed []int
	for i, c := range children {
		if c.First > 0 {
			placed = append(placed, i)
		}
	}
	sort.SliceStable(placed, func(a, b int) bool {
		x, y := children[placed[a]], children[placed[b]]
		return x.First < y.First || x.First == y.First && x.Last < y.Last
	})
	for n := 0; n+1 < len(placed); n++ {
		a, b := &children[placed[n]], &children[placed[n+1]]
		if a.First == 0 || b.First == 0 || b.First > a.Last {
			continue
		}
		if a.Last-b.First < 2 && b.First > a.First {
			a.Last = b.First - 1
			continue
		}
		why := fmt.Sprintf("overlaps another child (PDF pages %d-%d and %d-%d)", a.First, a.Last, b.First, b.Last)
		for _, c := range []*TSplitChild{a, b} {
			c.First, c.Last, c.Why = 0, 0, why
		}
	}
}

// --- reading and cutting PDFs ---

var (
	splitTextMu    sync.Mutex
	splitTextCache = map[string]tSplitText{} // by path
)

type tSplitText struct {
	modified time.Time
	pages    []string
}

// pdfPageTexts is the text of each page of a PDF (index 0 is page 1), kept while the
// file is unchanged.
func pdfPageTexts(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	splitTextMu.Lock()
	if t, ok := splitTextCache[path]; ok && t.modified.Equal(info.ModTime()) {
		splitTextMu.Unlock()
		return t.pages, nil
	}
	splitTextMu.Unlock()
	cmd := exec.Command("pdftotext", "-layout", path, "-")
	cmd.Stdin = nil
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("pdftotext: %w", err)
	}
	pages := strings.Split(string(out), "\f")
	if len(pages) > 0 && strings.TrimSpace(pages[len(pages)-1]) == "" {
		pages = pages[:len(pages)-1]
	}
	splitTextMu.Lock()
	if len(splitTextCache) > 8 {
		splitTextCache = map[string]tSplitText{}
	}
	splitTextCache[path] = tSplitText{info.ModTime(), pages}
	splitTextMu.Unlock()
	return pages, nil
}

// pdfSplitPlan runs the page finder on parent's PDF.
func pdfSplitPlan(ro *sql.DB, parent string) (TSplitPlan, error) {
	plan := TSplitPlan{Parent: parent, Placed: []TSplitChild{}, Open: []TSplitChild{}}
	path := entryPDFPath(parent)
	if !FileExists(path) {
		return plan, fmt.Errorf("%s has no PDF", parent)
	}
	children, have := splitChildren(ro, parent)
	plan.HavePDF = have
	if len(children) == 0 {
		return plan, nil
	}
	pages, err := pdfPageTexts(path)
	if err != nil {
		return plan, err
	}
	plan.PDFPages = len(pages)
	withText := 0
	for _, p := range pages {
		if strings.TrimSpace(p) != "" {
			withText++
		}
	}
	if withText < len(pages)/2 {
		plan.Problem = fmt.Sprintf("its PDF has (almost) no text (%d pages): it needs OCR first", len(pages))
		plan.Open = children
		return plan, nil
	}
	splitPlace(children, pages)
	printed := 0
	for _, c := range children {
		if from, to, ok := splitPrinted(c.Pages); ok {
			printed += to - from + 1
		}
	}
	placed := 0
	for _, c := range children {
		if c.First > 0 {
			placed++
		}
	}
	if placed == 0 && printed > 2*len(pages) {
		plan.Problem = fmt.Sprintf("its PDF has %d pages, its papers without a PDF %d: front matter only, or another volume?", len(pages), printed)
	}
	for _, c := range children {
		if c.First > 0 {
			plan.Placed = append(plan.Placed, c)
		} else {
			plan.Open = append(plan.Open, c)
		}
	}
	return plan, nil
}

// splitParentOf is the parent (crossref) of child, "" when it has none.
func splitParentOf(ro *sql.DB, child string) string {
	var parent string
	ro.QueryRow(`SELECT value FROM bib_entries WHERE entry_key = ? AND field = 'crossref'`, child).Scan(&parent) //nolint:errcheck
	return parent
}

// splitParseRange reads "first-last" (PDF pages).
func splitParseRange(value string) (int, int, bool) {
	first, last, ok := splitPrinted(value)
	return first, last, ok && first >= 1 && last >= first
}

// pdfSplitRowProblems are the problems of placing child at value (PDF pages of its
// parent's PDF).
func pdfSplitRowProblems(ro *sql.DB, child, value string) []string {
	first, last, ok := splitParseRange(value)
	if !ok {
		return []string{fmt.Sprintf("%s is not a page range (first-last, PDF pages of the volume's PDF)", value)}
	}
	parent := splitParentOf(ro, child)
	switch {
	case parent == "":
		return []string{child + " has no crossref (no volume to cut it from)"}
	case !FileExists(entryPDFPath(parent)):
		return []string{"its volume " + parent + " has no PDF"}
	case FileExists(entryPDFPath(child)):
		return []string{child + " has a PDF already"}
	}
	if pages, err := pdfPageTexts(entryPDFPath(parent)); err == nil && last > len(pages) {
		return []string{fmt.Sprintf("the volume's PDF has %d pages", len(pages))}
	}
	if last-first > 200 {
		return []string{fmt.Sprintf("%d pages: too long for one paper", last-first+1)}
	}
	return nil
}

// cutChildPDF writes PDF pages first..last of parent's PDF as child's PDF (Ghostscript:
// only the fonts and images those pages use; pdfseparate carried the whole volume's
// along, 8-38 MB a paper). An existing PDF is never overwritten.
func cutChildPDF(parent, child string, first, last int) error {
	src, dst := entryPDFPath(parent), entryPDFPath(child)
	if !FileExists(src) {
		return fmt.Errorf("%s has no PDF", parent)
	}
	if FileExists(dst) {
		return fmt.Errorf("%s has a PDF already", child)
	}
	tmp := dst + ".part"
	cmd := exec.Command("gs", "-q", "-dNOPAUSE", "-dBATCH", "-dSAFER", "-sDEVICE=pdfwrite",
		fmt.Sprintf("-dFirstPage=%d", first), fmt.Sprintf("-dLastPage=%d", last), "-sOutputFile="+tmp, src)
	cmd.Stdin = nil
	if out, err := cmd.CombinedOutput(); err != nil {
		os.Remove(tmp) //nolint:errcheck
		return fmt.Errorf("gs: %v %s", err, strings.TrimSpace(string(out)))
	}
	if info, err := os.Stat(tmp); err != nil || info.Size() == 0 {
		os.Remove(tmp) //nolint:errcheck
		return fmt.Errorf("gs wrote no PDF")
	}
	return os.Rename(tmp, dst)
}

// doCutPDF is -cut_pdf <child> <first-last>: the child's PDF cut from its parent's.
func doCutPDF(args []string) {
	if !openLibraryToReport() {
		return
	}
	ro, err := openReadOnly()
	if err != nil {
		messagef("cut_pdf: %v\n", err)
		endRun(1)
	}
	child := agentResolveKey(ro, args[0])
	if child == "" {
		ro.Close()
		messagef("cut_pdf: no entry %s\n", args[0])
		endRun(1)
	}
	problems := pdfSplitRowProblems(ro, child, args[1])
	parent := splitParentOf(ro, child)
	ro.Close()
	if len(problems) > 0 {
		messagef("cut_pdf: %s: %s\n", child, strings.Join(problems, "; "))
		endRun(1)
	}
	first, last, _ := splitParseRange(args[1])
	if err := cutChildPDF(parent, child, first, last); err != nil {
		messagef("cut_pdf: %s: %v\n", child, err)
		endRun(1)
	}
	if Library.PDFFiles != nil {
		Library.PDFFiles[child] = true
	}
	resultf("Cut %s.pdf: PDF pages %d-%d of %s.pdf\n", child, first, last, parent)
}

// --- the task ---

// pdfSplitPrompt is the AI's task: place the open children of plan.
func pdfSplitPrompt(plan TSplitPlan) string {
	var b strings.Builder
	for _, c := range plan.Open {
		fmt.Fprintf(&b, "- %s: %q by %s, printed pages %s; the finder: %s\n", c.Key, texToText(c.Title), texToText(c.Author), c.Pages, c.Why)
	}
	var placed strings.Builder
	for _, c := range plan.Placed {
		fmt.Fprintf(&placed, "- %s: printed %s at PDF pages %d-%d\n", c.Key, c.Pages, c.First, c.Last)
	}
	if placed.Len() == 0 {
		placed.WriteString("(none)\n")
	}
	return fmt.Sprintf(`You help maintain a BibTeX library through its tools (bib_entry, bib_pdf_text, bib_propose, bib_proposal). You change nothing yourself: you propose, and the owner decides.

Task: the volume %s has one PDF (%d pages) for all its papers. A page finder placed most of its papers; place the ones it could not, so their PDFs can be cut from the volume's.

Papers the finder could not place:
%s
Papers it placed (PDF pages of the volume's PDF; the offset PDF page − printed page helps):
%s
1. For each paper, read the volume's PDF around where it should be, with bib_pdf_text on %s (from/to: PDF pages; at most 30 a call). Its first page has its title at the top, its authors under it. Do not rely on the PDF's metadata.
2. Its last page is the page before the next paper's first page (or, at the end of the volume, before what follows: an index, back matter). Check it against the printed page count.
3. Propose all of them in one bib_propose: per paper one change {key: <the paper's key>, field: "pdf_pages", value: "<first>-<last>"} (PDF pages of the volume's PDF, not printed pages). Give a reason, and as evidence what you saw (the first page's title and authors).
4. A paper that is not in this PDF (another volume, front matter only) or that you cannot place with confidence: leave it out, and say why.

End with one line: the proposal's id and how many papers it places, and the papers left out with why.`,
		plan.Parent, plan.PDFPages, b.String(), placed.String(), plan.Parent)
}

// startPDFSplit starts the task for parent: the finder, its placements cut at once (as a
// proposal applied at once, so the Dialogue tab shows them), then the AI for the open
// children.
func startPDFSplit(s *TService, parent, agentID string) (string, error) {
	ro, err := openReadOnly()
	if err != nil {
		return "", err
	}
	parent = agentResolveKey(ro, parent)
	ro.Close()
	if parent == "" {
		return "", fmt.Errorf("no such entry")
	}
	if !FileExists(entryPDFPath(parent)) {
		return "", fmt.Errorf("%s has no PDF", parent)
	}
	agent := ""
	if agentID != "" {
		ai, ok := aiAgentByID(agentID)
		if !ok {
			return "", fmt.Errorf("no such AI is set up (%q)", agentID)
		}
		agent = ai.Name
	}
	from := "web UI"
	if agent != "" {
		from = "web UI, with " + agent
	}
	job := newRecordJob("Split the PDF of "+parent, from, time.Now())
	go runPDFSplit(s, parent, agentID, job)
	return job.id, nil
}

func runPDFSplit(_ *TService, parent, agentID string, job *TJob) {
	logf := func(format string, a ...any) { job.log.write(fmt.Sprintf(format, a...)) }
	ro, err := openReadOnly()
	if err != nil {
		logf("%v\n", err)
		job.finish(1)
		return
	}
	plan, err := pdfSplitPlan(ro, parent)
	ro.Close()
	if err != nil {
		logf("%v\n", err)
		job.finish(1)
		return
	}
	logf("Step 1, the page finder: %d papers without a PDF (%d have one already); %d placed, %d open.\n",
		len(plan.Placed)+len(plan.Open), plan.HavePDF, len(plan.Placed), len(plan.Open))
	if plan.Problem != "" {
		logf("%s: %s\n", parent, plan.Problem)
	}
	for _, c := range plan.Open {
		logf("  open: %s (pp. %s): %s\n", c.Key, c.Pages, c.Why)
	}
	cut := 0
	for _, c := range plan.Placed {
		if err := cutChildPDF(parent, c.Key, c.First, c.Last); err != nil {
			logf("  not cut: %s: %v\n", c.Key, err)
			continue
		}
		setLibraryPDF(c.Key, true)
		cut++
	}
	logf("Step 2, cutting: %d of the %d placed papers cut.\n", cut, len(plan.Placed))
	if len(plan.Open) == 0 || plan.Problem != "" {
		job.finish(0)
		return
	}
	if agentID == "" {
		logf("%d papers left open: no AI asked.\n", len(plan.Open))
		job.finish(0)
		return
	}
	keys := make([]string, len(plan.Open))
	for i, c := range plan.Open {
		keys[i] = c.Key
	}
	req, err := startAIFor(agentID, parent, "pdf split", "Split of "+parent+": the papers the finder left open", pdfSplitPrompt(plan), PDFPagesField, keys)
	if err != nil {
		logf("The AI could not be asked: %v\n", err)
		job.finish(1)
		return
	}
	logf("Step 1 for the %d open papers: asked %s (request %s). Its proposal comes to the Dialogue tab; applying it cuts them (step 2).\n", len(plan.Open), req.Agent, req.ID)
	job.finish(0)
}

// handlePDFSplit starts the task (POST /api/pdfsplit/<parent>?agent=<id>) or gives the
// finder's plan (GET).
func (w *TWebUI) handlePDFSplit(rw http.ResponseWriter, r *http.Request) {
	parent := strings.TrimPrefix(r.URL.Path, "/"+w.token+"/api/pdfsplit/")
	if parent == "" || strings.ContainsAny(parent, "/\\") {
		http.NotFound(rw, r)
		return
	}
	if r.Method == http.MethodGet {
		ro, err := openReadOnly()
		if err != nil {
			http.Error(rw, err.Error(), http.StatusInternalServerError)
			return
		}
		plan, err := pdfSplitPlan(ro, agentResolveKey(ro, parent))
		ro.Close()
		if err != nil {
			http.Error(rw, err.Error(), http.StatusConflict)
			return
		}
		writeJSON(rw, plan)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(rw, "not allowed", http.StatusMethodNotAllowed)
		return
	}
	id, err := startPDFSplit(w.service, parent, r.URL.Query().Get("agent"))
	if err != nil {
		http.Error(rw, err.Error(), http.StatusConflict)
		return
	}
	writeJSON(rw, map[string]any{"ok": true, "job": id,
		"message": "Splitting the PDF of " + parent + ": the papers the page finder places are cut at once; the rest go to the AI, whose proposal comes to the Dialogue tab. Progress: the Activity tab."})
}

// splitOpenCount is the number of children of key without a PDF (0 when key has no PDF).
func splitOpenCount(ro *sql.DB, key string) int {
	if !FileExists(entryPDFPath(key)) {
		return 0
	}
	children, _ := splitChildren(ro, key)
	return len(children)
}

// --- all volumes (the Tasks tab) ---

// splitVolumes are the volumes with a PDF and at least one child without one.
func splitVolumes(ro *sql.DB) []string {
	rows, err := ro.Query(`SELECT DISTINCT value FROM bib_entries WHERE field = 'crossref' ORDER BY value`)
	if err != nil {
		return nil
	}
	var parents []string
	for rows.Next() {
		var p string
		if rows.Scan(&p) == nil && FileExists(entryPDFPath(p)) {
			parents = append(parents, p)
		}
	}
	rows.Close()
	var out []string
	for _, p := range parents {
		if children, _ := splitChildren(ro, p); len(children) > 0 {
			out = append(out, p)
		}
	}
	return out
}

// doSplitVolumes is -split_volumes [<AI>]: every volume's PDF split into its papers' (Erik,
// 2026-12-07: a "Split books/proceedings" task, one button per registered AI). The page
// finder places what it can, and those are cut at once; with an AI, the volumes with
// papers left open go to it one by one, in the background: each its proposal in the
// Dialogue tab.
func doSplitVolumes(args []string) {
	agentID := ""
	if len(args) > 0 {
		agentID = args[0]
		if _, ok := aiAgentByID(agentID); !ok {
			messagef("split_volumes: no such AI is set up (%q)\n", agentID)
			endRun(1)
		}
		if !inServiceJob {
			messageln("split_volumes: an AI is asked only from the service (the web UI's Tasks tab)")
			endRun(1)
		}
	}
	if !openLibraryToReport() {
		return
	}
	ro, err := openReadOnly()
	if err != nil {
		messagef("split_volumes: %v\n", err)
		endRun(1)
	}
	volumes := splitVolumes(ro)
	resultf("%d volumes with a PDF and papers without one\n", len(volumes))
	type tOutcome struct {
		plan TSplitPlan
		cut  int
	}
	var outcomes []tOutcome
	totalCut, totalOpen := 0, 0
	for i, parent := range volumes {
		if interrupted.Load() {
			resultf("Stopped after %d volumes.\n", i)
			break
		}
		plan, err := pdfSplitPlan(ro, parent)
		if err != nil {
			messagef("  %s: %v\n", parent, err)
			continue
		}
		cut := 0
		for _, c := range plan.Placed {
			if err := cutChildPDF(parent, c.Key, c.First, c.Last); err != nil {
				messagef("  not cut: %s: %v\n", c.Key, err)
				continue
			}
			if Library.PDFFiles != nil {
				Library.PDFFiles[c.Key] = true
			}
			cut++
		}
		totalCut += cut
		totalOpen += len(plan.Open)
		outcomes = append(outcomes, tOutcome{plan, cut})
	}
	ro.Close()
	// Per volume, the ones with the most papers left open first: many open papers mean a
	// wrong PDF, or front matter only.
	sort.SliceStable(outcomes, func(i, j int) bool { return len(outcomes[i].plan.Open) > len(outcomes[j].plan.Open) })
	var forAI []TSplitPlan
	for _, o := range outcomes {
		p := o.plan
		line := fmt.Sprintf("%s: %d cut, %d open", p.Parent, o.cut, len(p.Open))
		if p.Problem != "" {
			line += ": " + p.Problem
		} else if len(p.Open) > 0 && agentID != "" {
			forAI = append(forAI, p)
		}
		resultln(line)
	}
	resultf("\n%d papers cut, %d left open.\n", totalCut, totalOpen)
	if agentID != "" && len(forAI) > 0 {
		ai, _ := aiAgentByID(agentID)
		resultf("%d volumes with papers left open go to %s, one at a time: each its proposal in the Dialogue tab (the Activity tab follows them).\n", len(forAI), ai.Name)
		go splitWithAI(agentID, forAI)
	}
}

// splitWithAI asks the AI to place the open papers of each plan, one volume at a time.
func splitWithAI(agentID string, plans []TSplitPlan) {
	for i, plan := range plans {
		keys := make([]string, len(plan.Open))
		for i, c := range plan.Open {
			keys[i] = c.Key
		}
		var req *TAIRequest
		for {
			var err error
			req, err = startAIFor(agentID, plan.Parent, "pdf split", "Split of "+plan.Parent+": the papers the finder left open", pdfSplitPrompt(plan), PDFPagesField, keys)
			if err == nil || !strings.Contains(err.Error(), "run already") {
				break
			}
			time.Sleep(30 * time.Second) // other requests to the AI run: wait for a free place
		}
		if req == nil {
			continue
		}
		for {
			time.Sleep(15 * time.Second)
			aiMu.Lock()
			running, postponed := req.State == "running", req.postponed
			aiMu.Unlock()
			if postponed { // too little left of the AI's limits: the next ones would be declined too
				req.job.log.write(fmt.Sprintf("Stopped here: the remaining %d volumes are not asked.\n", len(plans)-i-1))
				return
			}
			if !running {
				break
			}
		}
	}
}
