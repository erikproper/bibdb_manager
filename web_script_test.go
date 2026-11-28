package main

import (
	"html/template"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

// TestWebPageScriptParses renders the web UI's page and has JavaScriptCore (macOS) parse
// its script, so a syntax error is found before the page is opened. Skipped without jsc.
func TestWebPageScriptParses(t *testing.T) {
	jsc := "/System/Library/Frameworks/JavaScriptCore.framework/Versions/Current/Helpers/jsc"
	if _, err := os.Stat(jsc); err != nil {
		t.Skip("no jsc")
	}
	w := &TWebUI{token: "t", pages: template.Must(template.New("").Funcs(webTemplateFuncs()).Parse(webPages))}
	rec := httptest.NewRecorder()
	w.handleShell(rec, httptest.NewRequest("GET", "/t/", nil))
	scripts := regexp.MustCompile(`(?s)<script>(.*?)</script>`).FindAllStringSubmatch(rec.Body.String(), -1)
	if len(scripts) == 0 {
		t.Fatalf("no script in the page (status %d)", rec.Code)
	}
	for i, m := range scripts {
		path := filepath.Join(t.TempDir(), "page.js")
		// Only parsed: the body of a function that is never called.
		if err := os.WriteFile(path, []byte("(function(){\n"+m[1]+"\n});\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(jsc, path).CombinedOutput(); err != nil {
			t.Errorf("script %d does not parse: %v\n%s", i, err, out)
		}
	}
}
