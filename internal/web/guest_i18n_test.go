package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/guangyou0716/kenduri/internal/i18n"
)

// guestReq sends a request with optional Accept-Language and lang cookie.
func guestReq(t *testing.T, h http.Handler, method, path string, form url.Values, acceptLang, cookie string) (*http.Response, string) {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, path, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if acceptLang != "" {
		req.Header.Set("Accept-Language", acceptLang)
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: langCookie, Value: cookie})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	res := rec.Result()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func langCookieOf(res *http.Response) *http.Cookie {
	for _, c := range res.Cookies() {
		if c.Name == langCookie {
			return c
		}
	}
	return nil
}

func TestGuestPagePerLanguage(t *testing.T) {
	h, _, hs, _ := guestFixture(t, seedTime)
	code := hs["Keluarga Cikgu Salmah"].Code
	cases := []struct {
		lang, tag string
		want      []string
		notWant   []string
	}{
		{"en", "en", []string{"Invitation for", "up to 4 people", "2 places left", "21 places left", "Will you attend?", "Send my reply", "Saturday, 13 March 2027", `aria-label="Language"`}, nil},
		{"ms", "ms", []string{"Jemputan untuk", "maksimum 4 orang", "Tinggal 2 tempat", "Tinggal 21 tempat", "Adakah anda akan hadir?", "Hantar jawapan", "Sabtu, 13 Mac 2027", `aria-label="Bahasa"`, "Data demo ialah rekaan."},
			[]string{"Send my reply", "places left", "Will you attend", "Demo data is made up"}},
		{"zh", "zh-Hans", []string{"诚邀 <strong data-testid=\"household\">", "最多 4 人", "还剩 2 个名额", "还剩 21 个名额", "您会出席吗？", "提交回复", "2027年3月13日 星期六", `aria-label="语言"`, "演示数据均为虚构。"},
			[]string{"Send my reply", "places left", "Will you attend", "Demo data is made up"}},
	}
	for _, c := range cases {
		t.Run(c.lang, func(t *testing.T) {
			res, body := guestReq(t, h, "GET", "/i/"+code+"?lang="+c.lang, nil, "", "")
			if res.StatusCode != 200 {
				t.Fatalf("status %d", res.StatusCode)
			}
			if !strings.Contains(body, `<html lang="`+c.tag+`">`) || res.Header.Get("Content-Language") != c.tag {
				t.Errorf("html lang / Content-Language not %q (header %q)", c.tag, res.Header.Get("Content-Language"))
			}
			if !strings.Contains(res.Header.Get("Vary"), "Accept-Language") {
				t.Error("Vary must include Accept-Language")
			}
			if ck := langCookieOf(res); ck == nil || ck.Value != c.lang || ck.MaxAge <= 0 || !ck.HttpOnly || ck.Path != "/" || ck.SameSite != http.SameSiteLaxMode {
				t.Errorf("language cookie: %+v", ck)
			}
			if !strings.Contains(body, `<input type="hidden" name="lang" value="`+c.lang+`">`) {
				t.Error("form does not carry the language")
			}
			if !regexp.MustCompile(`href="\?lang=` + c.lang + `"[^>]*aria-current="true"`).MatchString(body) {
				t.Error("current language not marked in the switcher")
			}
			if n := strings.Count(body, `aria-current="true"`); n != 1 {
				t.Errorf("%d current languages", n)
			}
			for _, w := range c.want {
				if !strings.Contains(body, w) {
					t.Errorf("missing %q", w)
				}
			}
			for _, w := range c.notWant {
				if strings.Contains(body, w) {
					t.Errorf("untranslated %q", w)
				}
			}
		})
	}
}

func TestGuestLanguageNegotiation(t *testing.T) {
	h, _, hs, _ := guestFixture(t, seedTime)
	path := "/i/" + hs["Surau committee"].Code
	cases := []struct {
		name, query, accept, cookie, tag string
		setsCookie                       bool
	}{
		{"default English", "", "", "", "en", false},
		{"browser Chinese", "", "zh-CN,zh;q=0.9,en;q=0.8", "", "zh-Hans", false},
		{"browser Malay", "", "ms-MY,en;q=0.5", "", "ms", false},
		{"unsupported browser language", "", "fr-FR,de;q=0.9", "", "en", false},
		{"cookie beats browser", "", "zh-CN", "ms", "ms", false},
		{"query beats cookie", "?lang=zh", "en", "ms", "zh-Hans", true},
		{"bad query ignored", "?lang=xx", "", "ms", "ms", false},
		{"bad cookie ignored", "", "zh", "<b>", "zh-Hans", false},
		{"same choice not re-set", "?lang=ms", "", "ms", "ms", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, body := guestReq(t, h, "GET", path+c.query, nil, c.accept, c.cookie)
			if !strings.Contains(body, `<html lang="`+c.tag+`">`) {
				t.Errorf("want html lang %q", c.tag)
			}
			if got := langCookieOf(res) != nil; got != c.setsCookie {
				t.Errorf("cookie set = %v, want %v", got, c.setsCookie)
			}
		})
	}
}

func TestGuestErrorsAndSavePerLanguage(t *testing.T) {
	h, _, hs, ss := guestFixture(t, seedTime)
	path := "/i/" + hs["Surau committee"].Code
	full := url.Values{"attending": {"yes"}, "pax": {"3"}, "session": {strconvFormat(ss[0].ID)}}
	cases := []struct {
		lang, full, noSession, long string
	}{
		{"en", "does not have enough places left", "Please choose a session.", "(300 characters at most)"},
		{"ms", "tempat dalam sesi itu tidak mencukupi", "Sila pilih satu sesi.", "(maksimum 300 aksara)"},
		{"zh", "该时段名额不足", "请选择一个时段。", "（最多 300 个字）"},
	}
	for _, c := range cases {
		t.Run(c.lang, func(t *testing.T) {
			f := url.Values{"lang": {c.lang}}
			for k, v := range full {
				f[k] = v
			}
			res, body := guestReq(t, h, "POST", path, f, "", "")
			if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, c.full) {
				t.Errorf("full: %d, want %q", res.StatusCode, c.full)
			}
			if langCookieOf(res) != nil {
				t.Error("POST must not set the cookie")
			}
			_, body = guestReq(t, h, "POST", path, url.Values{"lang": {c.lang}, "attending": {"yes"}, "pax": {"2"}}, "", "")
			if !strings.Contains(body, c.noSession) {
				t.Errorf("no session: want %q", c.noSession)
			}
			_, body = guestReq(t, h, "POST", path, url.Values{"lang": {c.lang}, "attending": {"no"}, "note": {strings.Repeat("a", 301)}}, "", "")
			if !strings.Contains(body, c.long) {
				t.Errorf("note too long: want %q", c.long)
			}
		})
	}
	// The cookie alone also translates errors (form without lang field).
	_, body := guestReq(t, h, "POST", path, url.Values{"attending": {"yes"}, "pax": {"2"}}, "", "zh")
	if !strings.Contains(body, "请选择一个时段。") {
		t.Error("cookie language not used for errors")
	}

	// Saving keeps the language through the redirect.
	res, _ := guestReq(t, h, "POST", path, url.Values{"lang": {"zh"}, "attending": {"yes"}, "pax": {"2"}, "session": {strconvFormat(ss[1].ID)}}, "", "")
	if loc := res.Header.Get("Location"); res.StatusCode != http.StatusSeeOther || loc != path+"?saved=1&lang=zh" {
		t.Fatalf("redirect %d %q", res.StatusCode, loc)
	}
	_, body = guestReq(t, h, "GET", path+"?saved=1&lang=zh", nil, "", "")
	for _, want := range []string{"谢谢！您的回复已保存。在 2027年3月3日 00:00（马来西亚时间） 之前", "<strong>出席</strong>，2 人，Sesi 2（13:00–15:00）。", "更新回复"} {
		if !strings.Contains(body, want) {
			t.Errorf("zh saved page missing %q", want)
		}
	}
	guestReq(t, h, "POST", path, url.Values{"lang": {"ms"}, "attending": {"no"}}, "", "")
	_, body = guestReq(t, h, "GET", path+"?lang=ms", nil, "", "")
	if !strings.Contains(body, "<strong>tidak hadir</strong>.") || !strings.Contains(body, "Kemas kini jawapan") {
		t.Error("ms declined reply not shown")
	}
	// A bad lang field does not end up in the redirect.
	res, _ = guestReq(t, h, "POST", path, url.Values{"lang": {"x&y"}, "attending": {"no"}}, "", "")
	if loc := res.Header.Get("Location"); loc != path+"?saved=1" {
		t.Errorf("redirect with bad lang: %q", loc)
	}
}

func TestGuestClosedNotFoundAndBadFormPerLanguage(t *testing.T) {
	h, _, hs, _ := guestFixture(t, seedTime.AddDate(0, 2, 0))
	_, body := guestReq(t, h, "GET", "/i/"+hs["Surau committee"].Code, nil, "ms", "")
	if !strings.Contains(body, "Jawapan telah ditutup pada 3 Mac 2027, 00:00 MYT.") {
		t.Error("ms closed notice")
	}
	_, body = guestReq(t, h, "POST", "/i/"+hs["Surau committee"].Code, url.Values{"lang": {"zh"}, "attending": {"no"}}, "", "")
	if !strings.Contains(body, "抱歉，本活动的回复已截止。") {
		t.Error("zh late submit")
	}
	res, body := guestReq(t, h, "GET", "/i/NOSUCHCODE", nil, "", "zh")
	if res.StatusCode != 404 || !strings.Contains(body, `<html lang="zh-Hans">`) || !strings.Contains(body, "<h1>找不到邀请</h1>") || !strings.Contains(body, "<title>找不到邀请 · kenduri</title>") {
		t.Errorf("zh not found: %d", res.StatusCode)
	}
	res, body = guestReq(t, h, "POST", "/i/NOSUCHCODE", url.Values{"lang": {"ms"}, "attending": {"no"}}, "", "")
	if res.StatusCode != 404 || !strings.Contains(body, "Jemputan tidak dijumpai") {
		t.Errorf("ms not found on POST: %d", res.StatusCode)
	}
	res, body = guestReq(t, h, "POST", "/i/"+hs["Surau committee"].Code, url.Values{"note": {strings.Repeat("x", maxFormBytes+10)}}, "zh-CN", "")
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(body, "无法读取表单。") {
		t.Errorf("zh bad form: %d %q", res.StatusCode, body)
	}
}

// Every catalog key the templates and handlers use exists (a missing key
// would print the key itself). Keys built at run time are listed by hand.
func TestTemplateKeysExist(t *testing.T) {
	p := i18n.For(i18n.EN)
	used := map[string]bool{"lang.nav": true, "side.bride": true, "side.groom": true, "side.family": true}
	for _, m := range []map[error]string{guestMessages, householdMessages, importMessages} {
		for _, k := range m {
			used[k] = true
		}
	}
	for _, k := range importProblems {
		used[k] = true
	}
	tmplRe := regexp.MustCompile(`\.(T|N) "([a-z.]+)"`)
	goRe := regexp.MustCompile(`\.(T|N)\("([a-z.]+)"`)
	files, err := filepath.Glob("templates/*.html")
	if err != nil {
		t.Fatal(err)
	}
	goFiles, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range append(files, goFiles...) {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		re := tmplRe
		if strings.HasSuffix(f, ".go") {
			re = goRe
		}
		m := re.FindAllStringSubmatch(string(b), -1)
		if strings.HasSuffix(f, ".html") && f != "templates/layout.html" && len(m) < 3 {
			t.Fatalf("%s: found only %d keys, regexp out of date?", f, len(m))
		}
		for _, x := range m {
			if strings.HasSuffix(x[2], ".") {
				continue // a prefix such as "side." + value, listed above
			}
			if x[1] == "N" {
				used[x[2]+".one"], used[x[2]+".other"] = true, true
			} else {
				used[x[2]] = true
			}
		}
	}
	if len(used) < 150 {
		t.Fatalf("only %d keys found, scan out of date?", len(used))
	}
	for k := range used {
		if p.T(k) == k {
			t.Errorf("catalog has no key %q", k)
		}
	}
}
