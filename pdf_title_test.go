package main

import (
	"bytes"
	"compress/zlib"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestDecodePDFString(t *testing.T) {
	for in, want := range map[string]string{
		`(Defining Quality: Alternatives and Implications)`: "Defining Quality: Alternatives and Implications",
		`(A \(nested\) title\\x)`:                           `A (nested) title\x`,
		`(Caf\351)`:                                         "Café",
		`<FEFF00410042>`:                                    "AB",
	} {
		if got := decodePDFString([]byte(in)); got != want {
			t.Errorf("decodePDFString(%s) = %q, want %q", in, got, want)
		}
	}
}

func TestTitlesPlausible(t *testing.T) {
	for _, c := range []struct {
		entry, pdf string
		want       bool
	}{
		{"Defining Quality: {Alternatives} and Implications", "Defining Quality: Alternatives and Implications", true},
		{"Advances in Enterprise Engineering {VIII} -- 4th Working Conference", "LNBIP 174 - Advances in Enterprise Engineering VIII", true},
		{"Design and Evaluation of a Web-based Modeling Platform to Support Learning", "Web-based Modeling Platform", true},
		{"Semantic Smoothing of Document Models for Agglomerative Clustering", "Exploiting Image Contents in Web Search", false},
		{"On the Move to Meaningful Internet Systems: {OTM} 2018 Workshops -- {Confederated} International Workshops: {EI2N}, {FBM}, {ICSP}, and {Meta4eS} 2018", "On the Move to Meaningful Internet Systems: OTM 2018 Workshops", true},
	} {
		if got := titlesPlausible(c.entry, c.pdf); got != c.want {
			t.Errorf("titlesPlausible(%q, %q) = %v", c.entry, c.pdf, got)
		}
	}
	for _, junk := range []string{"psdo_manuscript_R1_unlinked", "jmkg.68.1.001", "Microsoft Word - paper.doc", "Lecture Notes in Computer Science:", "PII: S1467-0895(02)00069-6"} {
		if usablePDFTitle(junk) {
			t.Errorf("usablePDFTitle(%q) = true", junk)
		}
	}
}

// An Info dictionary inside a compressed object stream (PDF 1.5), and an XMP title in a
// compressed metadata stream: before, no title (no check).
func TestPDFTitleCompressed(t *testing.T) {
	deflate := func(s string) string {
		var b bytes.Buffer
		w := zlib.NewWriter(&b)
		w.Write([]byte(s)) //nolint:errcheck
		w.Close()
		return b.String()
	}
	objs := "<< /Type /Catalog >><< /Title (Compressed Info Title) /Producer (x) >>"
	header := "1 0 5 20 "
	stm := deflate(header + objs)
	pdf := "%PDF-1.5\n7 0 obj\n<< /Type /ObjStm /N 2 /First " + strconv.Itoa(len(header)) +
		" /Filter /FlateDecode /Length " + strconv.Itoa(len(stm)) + " >>\nstream\n" + stm + "\nendstream\nendobj\n" +
		"9 0 obj\n<< /Type /XRef /Root 1 0 R /Info 5 0 R >>\nstream\nxx\nendstream\nendobj\n%%EOF\n"
	dir := t.TempDir()
	path := filepath.Join(dir, "a.pdf")
	os.WriteFile(path, []byte(pdf), 0o644) //nolint:errcheck
	if got := pdfTitle(path); got != "Compressed Info Title" {
		t.Errorf("Info in an object stream: %q", got)
	}

	xmp := deflate(`<x:xmpmeta><rdf:RDF><rdf:Description><dc:title><rdf:Alt><rdf:li xml:lang="x-default">An XMP Title</rdf:li></rdf:Alt></dc:title></rdf:Description></rdf:RDF></x:xmpmeta>`)
	pdf = "%PDF-1.5\n3 0 obj\n<< /Type /Metadata /Subtype /XML /Filter /FlateDecode /Length " + strconv.Itoa(len(xmp)) +
		" >>\nstream\n" + xmp + "\nendstream\nendobj\n%%EOF\n"
	os.WriteFile(path, []byte(pdf), 0o644) //nolint:errcheck
	if got := pdfTitle(path); got != "An XMP Title" {
		t.Errorf("XMP in a compressed stream: %q", got)
	}
	if usablePDFTitle("PowerPoint Presentation") || usablePDFTitle("Internal Document") {
		t.Error("a placeholder title taken as a title")
	}
}
