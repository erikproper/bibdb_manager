package main

import (
	"os"
	"testing"
)

func TestPageTextReadable(t *testing.T) {
	good := "Process Model Forecasting Using Deep Temporal Learning. We present a method for forecasting process models."
	garbage := "\x02\x03\x04\x05\x06\x07\x06\x05\x08 \x06 \x07 \x08 \x08 \x0e\x04\x0f\x10\x06\x0e\x04\x11\x04 \x12 \x07\x0e \x11 \x08\x12\x13 \x04\x12\x05"
	consonants := "Xkrt bvtz Qmnp lkjh Wrtz Plkm Ztrw Hgfd Xqwr Bnmz Tdfg Pkrl"
	if !pageTextReadable(good) {
		t.Error("readable text taken as unreadable")
	}
	if pageTextReadable(garbage) || pageTextReadable(consonants) || pageTextReadable("   \n ") {
		t.Error("unreadable text taken as readable")
	}
}

// TestPDFTextPagesLive runs on the live PDFs of app problems a1 and a2 when they are there.
func TestPDFTextPagesLive(t *testing.T) {
	dir := os.Getenv("HOME") + "/BiBTeX/ErikProper.files/"
	if p := dir + "EP-2024-03-21-17-56-45.pdf"; FileExists(p) {
		r, err := pdfTextPages("a1", p, 331, 360, false)
		t.Logf("a1: %v", err)
		if m, ok := r.(map[string]any); ok {
			t.Logf("a1: total %v, note %v, %d pages", m["total_pdf_pages"], m["note"], len(m["pages"].([]string)))
		}
	}
	if p := dir + "EP-2025-07-21-15-25-01.pdf"; FileExists(p) && os.Getenv("OCR") != "" {
		r, _ := pdfTextPages("a2", p, 80, 81, true)
		m := r.(map[string]any)
		t.Logf("a2: unreadable %v, ocr %v, %.300q", m["unreadable"], m["ocr"], m["pages"].([]string)[0])
	}
}
