package web

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/guangyou0716/kenduri/internal/store"
)

// seatSeed gives seed households tables straight in the store and checks one
// in. It returns the attending pax of each named household.
func seatSeed(t *testing.T, st *store.Store) map[string]int {
	t.Helper()
	ctx := context.Background()
	e, _ := st.FirstEvent(ctx)
	hs, _ := st.Households(ctx, e.ID)
	rs, _ := st.Replies(ctx, e.ID)
	pax := map[string]int{}
	for _, h := range hs {
		for _, r := range rs {
			if r.HouseholdID == h.ID && r.Attending {
				pax[h.Name] = r.Pax
			}
		}
	}
	for name, table := range map[string]string{
		"Mak Cik Rosnah & family": "T2",
		"Tan family (office)":     "t2", // same table, other case
		"Puan Devi & Mr Kumar":    "T2", // declined: listed, expects nobody
		"Keluarga Tok Wan":        "T10",
	} {
		if err := st.SetTable(ctx, householdNamed(t, st, name).ID, table); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.SetArrived(ctx, e.ID, householdNamed(t, st, "Mak Cik Rosnah & family").ID, 2, seedTime); err != nil {
		t.Fatal(err)
	}
	return pax
}

// section returns the part of body from the heading with text title to the
// end of its section.
func section(t *testing.T, body, title string) string {
	t.Helper()
	_, s, ok := strings.Cut(body, ">"+title+"</h2>")
	if !ok {
		t.Fatalf("page has no section %q", title)
	}
	s, _, _ = strings.Cut(s, "</section>")
	return s
}

func TestTablesPage(t *testing.T) {
	h, st, c, _ := hostServer(t, Config{})
	// Before any table: an empty state and every coming household unassigned.
	res, body := do(t, h, getReq("/tables", c))
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `data-testid="tables-none"`) ||
		!strings.Contains(body, ">Coming without a table (8)</h2>") || !strings.Contains(body, `<a href="/tables">Tables</a>`) {
		t.Fatalf("no tables yet: %d", res.StatusCode)
	}

	pax := seatSeed(t, st)
	rosnah, tan, tokWan := pax["Mak Cik Rosnah & family"], pax["Tan family (office)"], pax["Keluarga Tok Wan"]
	if rosnah == 0 || tan == 0 || tokWan == 0 {
		t.Fatalf("seed replies changed: %v", pax)
	}
	_, body = do(t, h, getReq("/tables", c))
	if strings.Contains(body, "tables-none") {
		t.Error("empty state shown with tables")
	}
	want := fmt.Sprintf("Tables: 2 · expected at tables: %d · arrived: 2", rosnah+tan+tokWan)
	if !strings.Contains(body, want) {
		t.Errorf("summary missing %q", want)
	}
	// Natural order: T2 before T10; the first spelling is the heading.
	if i, j := strings.Index(body, ">Table T2</h2>"), strings.Index(body, ">Table T10</h2>"); i < 0 || j < i {
		t.Fatalf("table order: T2 at %d, T10 at %d", i, j)
	}
	t2 := section(t, body, "Table T2")
	if want := fmt.Sprintf("Households: 3 (coming: 2) · expected: %d · arrived: 2", rosnah+tan); !strings.Contains(t2, want) {
		t.Errorf("T2 counts missing %q", want)
	}
	for _, s := range []string{"Mak Cik Rosnah &amp; family", "Tan family (office)", "Puan Devi &amp; Mr Kumar", "Said not coming", "Arrived: 2 people"} {
		if !strings.Contains(t2, s) {
			t.Errorf("T2 lacks %q", s)
		}
	}
	if n := strings.Count(t2, `data-testid="table-household"`); n != 3 {
		t.Errorf("T2 has %d households", n)
	}
	t10 := section(t, body, "Table T10")
	if want := fmt.Sprintf("Households: 1 (coming: 1) · expected: %d · arrived: 0", tokWan); !strings.Contains(t10, want) {
		t.Errorf("T10 counts missing %q", want)
	}
	un := section(t, body, "Coming without a table (5)")
	if n := strings.Count(un, `data-testid="table-household"`); n != 5 || !strings.Contains(un, "Set table<span") {
		t.Errorf("unassigned has %d households", n)
	}
	// Not replied and without a table: needs no seat, not on the page.
	salmah := householdNamed(t, st, "Keluarga Cikgu Salmah")
	if strings.Contains(body, "Keluarga Cikgu Salmah") {
		t.Error("a household that has not replied and has no table is listed")
	}
	if !strings.Contains(t2, fmt.Sprintf(`href="/households/%d/edit#table"`, householdNamed(t, st, "Tan family (office)").ID)) {
		t.Error("edit link missing")
	}
	// Host-only page: no invite codes on it.
	if strings.Contains(body, salmah.Code) || strings.Contains(body, householdNamed(t, st, "Keluarga Tok Wan").Code) {
		t.Error("tables page shows an invite code")
	}
	// Labels are escaped.
	if err := st.SetTable(context.Background(), salmah.ID, "<b>&"); err != nil {
		t.Fatal(err)
	}
	_, body = do(t, h, getReq("/tables", c))
	if !strings.Contains(body, ">Table &lt;b&gt;&amp;</h2>") || strings.Contains(body, "<b>&") {
		t.Error("table label not escaped")
	}
}

func TestTablesPageIsHostOnly(t *testing.T) {
	h, _, c, token := hostServer(t, Config{})
	res, _ := do(t, h, getReq("/tables", nil))
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login" {
		t.Errorf("signed out: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	if res, _ := do(t, h, formReq("/tables", map[string][]string{"csrf": {token}}, c)); res.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", res.StatusCode)
	}
	bad := &http.Cookie{Name: c.Name, Value: c.Value + "x"}
	if res, _ := do(t, h, getReq("/tables", bad)); res.StatusCode != http.StatusSeeOther {
		t.Errorf("forged cookie: %d", res.StatusCode)
	}
}

func TestDoorSearchByTable(t *testing.T) {
	h, st, c, _ := hostServer(t, Config{})
	seatSeed(t, st)
	for _, q := range []string{"t2", "T2", "+T2+"} {
		res, body := do(t, h, getReq("/checkin?q="+q, c))
		if res.StatusCode != http.StatusOK {
			t.Fatalf("q=%s: %d", q, res.StatusCode)
		}
		if n := strings.Count(body, `data-testid="door-row"`); n != 3 {
			t.Errorf("q=%s: %d rows, want the 3 households at T2", q, n)
		}
		if strings.Contains(body, "Keluarga Tok Wan") {
			t.Errorf("q=%s: T10 matched", q)
		}
	}
	// htmx search as you type gets the same list.
	res, frag := do(t, h, hx(getReq("/checkin?q=T10", c)))
	if res.StatusCode != http.StatusOK || strings.Count(frag, `data-testid="door-row"`) != 1 || !strings.Contains(frag, "Keluarga Tok Wan") {
		t.Errorf("htmx table search: %d", res.StatusCode)
	}
	// The search box says tables can be typed.
	if _, body := do(t, h, getReq("/checkin", c)); !strings.Contains(body, `aria-describedby="q-hint"`) || !strings.Contains(body, "You can also type a table, e.g. T5.") {
		t.Error("door search hint missing")
	}
}

func TestTablesLanguages(t *testing.T) {
	h, st, c, _ := hostServer(t, Config{})
	seatSeed(t, st)
	for lang, want := range map[string][]string{
		"ms": {`<html lang="ms"`, "<h1>Meja</h1>", ">Meja T2</h2>", "Keluarga: 3 (hadir: 2)", "Hadir tanpa meja (5)", "Tetapkan meja<span", "Sudah tiba: 2 orang"},
		"zh": {`<html lang="zh-Hans"`, "<h1>桌位</h1>", ">桌号 T2</h2>", "家庭：3（出席：2）", "出席但未安排桌号（5）", "设置桌号<span"},
	} {
		_, body := do(t, h, getReq("/tables?lang="+lang, c))
		for _, s := range want {
			if !strings.Contains(body, s) {
				t.Errorf("%s: lacks %q", lang, s)
			}
		}
	}
	if _, body := do(t, h, getReq("/checkin?lang=zh", c)); !strings.Contains(body, "也可以输入桌号，例如 T5。") {
		t.Error("ZH door hint missing")
	}
}
