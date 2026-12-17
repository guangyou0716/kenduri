package web

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/guangyou0716/kenduri/internal/rsvp"
	"github.com/guangyou0716/kenduri/internal/store"
)

func storedTable(t *testing.T, st *store.Store, code string) string {
	t.Helper()
	h, err := st.HouseholdByCode(context.Background(), code)
	if err != nil {
		t.Fatal(err)
	}
	return h.Table
}

// doorRow returns the door page's row for household id.
func doorRow(t *testing.T, h http.Handler, c *http.Cookie, id int64) string {
	t.Helper()
	_, body := do(t, h, getReq("/checkin", c))
	_, row, ok := strings.Cut(body, fmt.Sprintf(`<li id="c%d"`, id))
	if !ok {
		t.Fatalf("door page has no row for household %d", id)
	}
	row, _, _ = strings.Cut(row, "</li>")
	return row
}

func TestHostSetsTable(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	hh, _ := attendingHousehold(t, st)
	edit := fmt.Sprintf("/households/%d/edit", hh.ID)
	post := fmt.Sprintf("/households/%d/table", hh.ID)

	res, body := do(t, h, getReq(edit, c))
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `action="`+post+`"`) ||
		!strings.Contains(body, `name="table" type="text" maxlength="20" value=""`) {
		t.Fatalf("edit page table form: %d", res.StatusCode)
	}
	// Before a table is set, neither the guest nor the door shows one.
	if _, g := do(t, h, getReq("/i/"+hh.Code, nil)); strings.Contains(g, `data-testid="table"`) {
		t.Error("guest page shows a table before one is set")
	}
	if strings.Contains(doorRow(t, h, c, hh.ID), "door-table") {
		t.Error("door row shows a table before one is set")
	}

	res, _ = do(t, h, formReq(post, url.Values{"csrf": {token}, "table": {"  T5 "}}, c))
	loc := res.Header.Get("Location")
	if res.StatusCode != http.StatusSeeOther || loc != edit+"?table=saved#table" {
		t.Fatalf("save: %d %q", res.StatusCode, loc)
	}
	if got := storedTable(t, st, hh.Code); got != "T5" {
		t.Fatalf("stored table %q", got)
	}
	loc, _, _ = strings.Cut(loc, "#")
	_, body = do(t, h, getReq(loc, c))
	if !strings.Contains(body, "Table saved.") || !strings.Contains(body, `value="T5"`) {
		t.Error("saved notice or stored label missing on the edit page")
	}
	// The coming guest sees it; the door shows it next to the household.
	_, g := do(t, h, getReq("/i/"+hh.Code, nil))
	if !strings.Contains(g, `<p class="current" data-testid="table">Your table: <strong>T5</strong></p>`) {
		t.Error("guest page lacks the table")
	}
	if !strings.Contains(doorRow(t, h, c, hh.ID), `<p class="door-table" data-testid="door-table">Table T5</p>`) {
		t.Error("door row lacks the table")
	}
	// The htmx answer to a check-in keeps the table in the swapped row.
	res, frag := do(t, h, hx(formReq(fmt.Sprintf("/checkin/%d", hh.ID), url.Values{"csrf": {token}, "arrived": {"1"}}, c)))
	if res.StatusCode != http.StatusOK || !strings.Contains(frag, `data-testid="door-table">Table T5</p>`) {
		t.Errorf("htmx check-in row lacks the table: %d", res.StatusCode)
	}

	// Too long, control or broken text: 422, typed text kept, nothing stored.
	for name, v := range map[string]string{
		"21 chars": strings.Repeat("桌", rsvp.MaxTableLen+1),
		"control":  "T\x005",
		"bad utf8": "T\xff5",
	} {
		res, body := do(t, h, formReq(post, url.Values{"csrf": {token}, "table": {v}}, c))
		if res.StatusCode != http.StatusUnprocessableEntity ||
			!strings.Contains(body, "The table is too long (20 characters at most) or has characters that are not allowed.") ||
			!strings.Contains(body, `aria-describedby="table-hint table-error" aria-invalid="true"`) {
			t.Errorf("%s: %d", name, res.StatusCode)
		}
		if name == "21 chars" && !strings.Contains(body, `value="`+v+`"`) {
			t.Errorf("%s: typed text not kept", name)
		}
		if got := storedTable(t, st, hh.Code); got != "T5" {
			t.Errorf("%s: refused label stored: %q", name, got)
		}
	}
	// Exactly 20 characters is fine, and the label is escaped everywhere.
	label := "<b>&" + strings.Repeat("桌", rsvp.MaxTableLen-4)
	if res, _ := do(t, h, formReq(post, url.Values{"csrf": {token}, "table": {label}}, c)); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("20 characters: %d", res.StatusCode)
	}
	esc := html.EscapeString(label)
	if _, g := do(t, h, getReq("/i/"+hh.Code, nil)); !strings.Contains(g, "<strong>"+esc+"</strong>") || strings.Contains(g, "<b>&") {
		t.Error("guest page does not escape the label")
	}
	if row := doorRow(t, h, c, hh.ID); !strings.Contains(row, "Table "+esc) {
		t.Error("door row does not escape the label")
	}
	// Empty clears it.
	if res, _ := do(t, h, formReq(post, url.Values{"csrf": {token}, "table": {"  "}}, c)); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("clear: %d", res.StatusCode)
	}
	if got := storedTable(t, st, hh.Code); got != "" {
		t.Errorf("after clearing: %q", got)
	}
	if _, g := do(t, h, getReq("/i/"+hh.Code, nil)); strings.Contains(g, `data-testid="table"`) {
		t.Error("guest page shows a cleared table")
	}
	for _, p := range []string{"/households/99999/table", "/households/abc/table"} {
		if res, _ := do(t, h, formReq(p, url.Values{"csrf": {token}, "table": {"T1"}}, c)); res.StatusCode != http.StatusNotFound {
			t.Errorf("POST %s: %d", p, res.StatusCode)
		}
	}
}

func TestGuestSeesTableOnlyWhenComing(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	ctx := context.Background()
	for _, name := range []string{"Puan Devi & Mr Kumar", "Keluarga Cikgu Salmah"} { // declined, not replied
		hh := householdNamed(t, st, name)
		if res, _ := do(t, h, formReq(fmt.Sprintf("/households/%d/table", hh.ID), url.Values{"csrf": {token}, "table": {"T9"}}, c)); res.StatusCode != http.StatusSeeOther {
			t.Fatalf("%s: set table %d", name, res.StatusCode)
		}
		if _, g := do(t, h, getReq("/i/"+hh.Code, nil)); strings.Contains(g, "Your table") || strings.Contains(g, "T9") {
			t.Errorf("%s: guest who is not coming sees the table", name)
		}
		// Door staff still see it (a household may turn up anyway).
		if !strings.Contains(doorRow(t, h, c, hh.ID), "Table T9") {
			t.Errorf("%s: door row lacks the table", name)
		}
	}
	// Once the guest says they are coming, the table shows.
	hh := householdNamed(t, st, "Keluarga Cikgu Salmah")
	e, _ := st.FirstEvent(ctx)
	ss, _ := st.Sessions(ctx, e.ID)
	if _, err := st.SubmitReply(ctx, hh.Code, rsvp.Reply{Attending: true, Pax: 1, SessionID: ss[0].ID}, seedTime); err != nil {
		t.Fatal(err)
	}
	if _, g := do(t, h, getReq("/i/"+hh.Code, nil)); !strings.Contains(g, "Your table: <strong>T9</strong>") {
		t.Error("coming guest does not see the table")
	}
	// A refused guest form shows the stored table, not one based on what was typed.
	res, g := do(t, h, formReq("/i/"+hh.Code, url.Values{"attending": {"yes"}, "pax": {"99"}}, nil))
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(g, "Your table: <strong>T9</strong>") {
		t.Errorf("refused guest form: %d", res.StatusCode)
	}
}

func TestHostTableEditIsProtected(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	hh, _ := attendingHousehold(t, st)
	p := fmt.Sprintf("/households/%d/table", hh.ID)
	withToken := url.Values{"csrf": {token}, "table": {"HACK"}}
	cross := formReq(p, withToken, c)
	cross.Header.Set("Sec-Fetch-Site", "cross-site")
	for name, req := range map[string]*http.Request{
		"signed out": formReq(p, withToken, nil),
		"no token":   formReq(p, url.Values{"table": {"HACK"}}, c),
		"bad token":  formReq(p, url.Values{"csrf": {token + "x"}, "table": {"HACK"}}, c),
		"cross-site": cross,
	} {
		if res, _ := do(t, h, req); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s: %d", name, res.StatusCode)
		}
	}
	if got := storedTable(t, st, hh.Code); got != "" {
		t.Errorf("a refused post set the table to %q", got)
	}
	// The guest link cannot set it either: the guest form has no table field.
	if res, _ := do(t, h, formReq("/i/"+hh.Code, url.Values{"attending": {"no"}, "table": {"HACK"}}, nil)); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("guest reply: %d", res.StatusCode)
	}
	if got := storedTable(t, st, hh.Code); got != "" {
		t.Errorf("guest form set the table to %q", got)
	}
}

func TestTableLanguages(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	hh, _ := attendingHousehold(t, st)
	_, body := do(t, h, getReq(fmt.Sprintf("/households/%d/edit?lang=ms", hh.ID), c))
	for _, s := range []string{"Nama atau nombor meja (pilihan)", "Simpan meja", "Paling banyak 20 aksara"} {
		if !strings.Contains(body, s) {
			t.Errorf("BM edit page lacks %q", s)
		}
	}
	req := formReq(fmt.Sprintf("/households/%d/table", hh.ID), url.Values{"csrf": {token}, "table": {strings.Repeat("x", 21)}}, c)
	req.Header.Set("Accept-Language", "zh-CN")
	res, body := do(t, h, req)
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "桌号太长（最多 20 个字符）或含有不允许的字符。") {
		t.Errorf("ZH error: %d", res.StatusCode)
	}
	if res, _ := do(t, h, formReq(fmt.Sprintf("/households/%d/table", hh.ID), url.Values{"csrf": {token}, "table": {"T5"}}, c)); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("save: %d", res.StatusCode)
	}
	_, body = do(t, h, getReq(fmt.Sprintf("/households/%d/edit?table=saved&lang=zh", hh.ID), c))
	if !strings.Contains(body, "桌号已保存。") {
		t.Error("ZH saved notice missing")
	}
	if _, g := do(t, h, getReq("/i/"+hh.Code+"?lang=ms", nil)); !strings.Contains(g, "Meja anda: <strong>T5</strong>") {
		t.Error("BM guest table missing")
	}
	if _, g := do(t, h, getReq("/i/"+hh.Code+"?lang=zh", nil)); !strings.Contains(g, "您的桌号： <strong>T5</strong>") {
		t.Error("ZH guest table missing")
	}
	if _, d := do(t, h, getReq("/checkin?lang=zh", c)); !strings.Contains(d, "桌号 T5") {
		t.Error("ZH door table missing")
	}
}
