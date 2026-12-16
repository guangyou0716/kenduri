package web

import (
	"bytes"
	"context"
	"html"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/guangyou0716/kenduri/internal/rsvp"
)

// uploadReq builds the browser's multipart post of the import form.
func uploadReq(t *testing.T, csrf string, file []byte, c *http.Cookie) *http.Request {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	if csrf != "" {
		_ = mw.WriteField("csrf", csrf)
	}
	if file != nil {
		fw, err := mw.CreateFormFile("file", "guests.csv")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write(file)
	}
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/households/import", &b)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if c != nil {
		req.AddCookie(c)
	}
	return req
}

var payloadRe = regexp.MustCompile(`name="rows" value="([^"]*)"`)

func payloadOf(t *testing.T, body string) string {
	t.Helper()
	m := payloadRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no confirm form in the preview")
	}
	return html.UnescapeString(m[1])
}

const importFile = "household,side,invited_pax\n" +
	"Rakan Sekerja Demo,bride,2\n" +
	"Jiran <b>Contoh</b>,lelaki,4\n" +
	"\"=HYPERLINK(\"\"x\"\")\",bride,2\n" +
	"Bad pax,bride,99\n"

func TestImportPreviewAndConfirm(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	before := householdCount(t, st)

	_, body := do(t, h, getReq("/households", c))
	if !strings.Contains(body, `href="/households/import"`) {
		t.Error("guest list has no link to the import page")
	}
	res, body := do(t, h, getReq("/households/import", c))
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `enctype="multipart/form-data"`) || !strings.Contains(body, `name="csrf" value="`+token+`"`) {
		t.Fatalf("import page: %d", res.StatusCode)
	}

	res, body = do(t, h, uploadReq(t, token, []byte(importFile), c))
	if res.StatusCode != http.StatusOK || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("preview: %d %q", res.StatusCode, res.Header.Get("Cache-Control"))
	}
	for _, want := range []string{
		"2 invitations ready to import · 2 rows will be skipped.",
		"Jiran &lt;b&gt;Contoh&lt;/b&gt;", // escaped, never markup
		"(a spreadsheet formula)",
		"Number of people must be a whole number from 1 to 30.",
		"Import 2 invitations",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("preview is missing %q", want)
		}
	}
	if strings.Contains(body, "<b>Contoh</b>") {
		t.Error("household name rendered as HTML")
	}
	if n := householdCount(t, st); n != before {
		t.Fatalf("preview stored households: %d -> %d", before, n)
	}
	rows := payloadOf(t, body)
	if strings.Contains(rows, "HYPERLINK") || strings.Contains(rows, "Bad pax") {
		t.Errorf("skipped rows are in the confirm form: %q", rows)
	}

	res, _ = do(t, h, formReq("/households/import/confirm", url.Values{"csrf": {token}, "rows": {rows}}, c))
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/households?imported=2" {
		t.Fatalf("confirm: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	if n := householdCount(t, st); n != before+2 {
		t.Errorf("households %d, want %d", n, before+2)
	}
	if _, body := do(t, h, getReq("/households?imported=2", c)); !strings.Contains(body, "Imported 2 invitations. Send each household their link below.") ||
		!strings.Contains(body, "Jiran &lt;b&gt;Contoh&lt;/b&gt;") {
		t.Error("guest list after import: notice or new row missing")
	}

	// Sending the same confirm again (double click, back button) adds nothing.
	res, body = do(t, h, formReq("/households/import/confirm", url.Values{"csrf": {token}, "rows": {rows}}, c))
	if res.StatusCode != http.StatusConflict || !strings.Contains(body, "The guest list changed since your preview.") ||
		!strings.Contains(body, "Already on the guest list.") || strings.Contains(body, `name="rows"`) {
		t.Errorf("repeat confirm: %d", res.StatusCode)
	}
	if n := householdCount(t, st); n != before+2 {
		t.Errorf("repeat confirm stored rows: %d", n)
	}
}

func TestImportConflictAfterPreview(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	_, body := do(t, h, uploadReq(t, token, []byte("household,side,invited_pax\nKeluarga Baru,bride,2\nKeluarga Lain,groom,3\n"), c))
	rows := payloadOf(t, body)
	before := householdCount(t, st)

	// Another tab adds one of the names before the host confirms.
	e, _ := st.FirstEvent(context.Background())
	if _, err := st.AddHousehold(context.Background(), rsvp.Household{EventID: e.ID, Name: "KELUARGA BARU", Side: rsvp.SideBride, MaxPax: 2}); err != nil {
		t.Fatal(err)
	}
	res, body := do(t, h, formReq("/households/import/confirm", url.Values{"csrf": {token}, "rows": {rows}}, c))
	if res.StatusCode != http.StatusConflict || !strings.Contains(body, "1 invitation ready to import · 1 row will be skipped.") {
		t.Fatalf("conflict: %d", res.StatusCode)
	}
	if n := householdCount(t, st); n != before+1 {
		t.Errorf("conflicting confirm stored rows: %d -> %d", before, n)
	}
	// The fresh preview's form imports only the remaining row.
	res, _ = do(t, h, formReq("/households/import/confirm", url.Values{"csrf": {token}, "rows": {payloadOf(t, body)}}, c))
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/households?imported=1" {
		t.Errorf("second confirm: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
}

func TestImportRefusals(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	before := householdCount(t, st)
	good := []byte("household,side,invited_pax\nKeluarga Baru,bride,2\n")

	// Not signed in.
	res, _ := do(t, h, getReq("/households/import", nil))
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login" {
		t.Errorf("import page signed out: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	if res, _ := do(t, h, uploadReq(t, token, good, nil)); res.StatusCode != http.StatusForbidden {
		t.Errorf("upload signed out: %d", res.StatusCode)
	}
	if res, _ := do(t, h, formReq("/households/import/confirm", url.Values{"csrf": {token}, "rows": {string(good)}}, nil)); res.StatusCode != http.StatusForbidden {
		t.Errorf("confirm signed out: %d", res.StatusCode)
	}
	// Missing or wrong CSRF token, or another site's form.
	if res, _ := do(t, h, uploadReq(t, "", good, c)); res.StatusCode != http.StatusForbidden {
		t.Errorf("upload without csrf: %d", res.StatusCode)
	}
	if res, _ := do(t, h, formReq("/households/import/confirm", url.Values{"csrf": {"x" + token}, "rows": {string(good)}}, c)); res.StatusCode != http.StatusForbidden {
		t.Errorf("confirm with wrong csrf: %d", res.StatusCode)
	}
	req := formReq("/households/import/confirm", url.Values{"csrf": {token}, "rows": {string(good)}}, c)
	req.Header.Set("Origin", "https://evil.example")
	if res, _ := do(t, h, req); res.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site confirm: %d", res.StatusCode)
	}

	// Problems with the file itself.
	files := map[string]struct {
		file   []byte
		status int
		want   string
	}{
		"no file":     {nil, http.StatusUnprocessableEntity, "Choose a CSV file first."},
		"bad header":  {[]byte("nama penuh,pihak\nA,bride\n"), http.StatusUnprocessableEntity, "The first row must name the columns"},
		"not utf-8":   {[]byte("household,side,invited_pax\nCaf\xe9,bride,2\n"), http.StatusUnprocessableEntity, "CSV UTF-8"},
		"stray quote": {[]byte("household,side,invited_pax\n\"A,bride,2\n"), http.StatusUnprocessableEntity, "stray quote mark"},
		"too big":     {bytes.Repeat([]byte("x"), rsvp.MaxImportBytes+10<<10), http.StatusRequestEntityTooLarge, "The file is too big."},
		"just too big for the parser": {append([]byte("household,side,invited_pax\n"), bytes.Repeat([]byte("x"), rsvp.MaxImportBytes)...),
			http.StatusUnprocessableEntity, "The file is too big."},
	}
	for name, f := range files {
		t.Run(name, func(t *testing.T) {
			res, body := do(t, h, uploadReq(t, token, f.file, c))
			if res.StatusCode != f.status || !strings.Contains(body, html.EscapeString(f.want)) || !strings.Contains(body, `role="alert"`) {
				t.Errorf("%d, want %d with %q", res.StatusCode, f.status, f.want)
			}
		})
	}

	// A hand-made confirm with a bad row is shown again, not stored.
	res, body := do(t, h, formReq("/households/import/confirm", url.Values{"csrf": {token}, "rows": {"household,side,invited_pax\nOk,bride,2\nNope,bride,0\n"}}, c))
	if res.StatusCode != http.StatusConflict || !strings.Contains(body, "Number of people must be") {
		t.Errorf("tampered confirm: %d", res.StatusCode)
	}
	if res, _ := do(t, h, formReq("/households/import/confirm", url.Values{"csrf": {token}, "rows": {""}}, c)); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("empty confirm: %d", res.StatusCode)
	}
	// A preview where nothing is ready offers no confirm button.
	_, body = do(t, h, uploadReq(t, token, []byte("household,side,invited_pax\n=1+1,bride,2\n"), c))
	if !strings.Contains(body, "0 invitations ready to import · 1 row will be skipped.") || strings.Contains(body, `name="rows"`) {
		t.Error("all-skipped preview still offers to import")
	}
	if n := householdCount(t, st); n != before {
		t.Errorf("refused imports stored households: %d -> %d", before, n)
	}
}
