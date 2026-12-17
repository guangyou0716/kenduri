package web

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// withLang adds a kenduri_lang cookie to req.
func withLang(req *http.Request, lang string) *http.Request {
	req.AddCookie(&http.Cookie{Name: langCookie, Value: lang})
	return req
}

// English words that must not be left on a Malay or Chinese host page.
var englishLeftovers = []string{
	"Sign out", "Dashboard", "Headcount", "Guests", "Not replied", " people", "up to ", "Places left",
	"Check in", "Household name", "Replies close", "Bride's side", "Demo data", "Import invitations", "Door check-in",
}

func TestHostPagesPerLanguage(t *testing.T) {
	h, st := newServerWithStore(t, true, seedTime)
	c := signIn(t, h)
	hh, _ := attendingHousehold(t, st)
	edit := fmt.Sprintf("/households/%d/edit", hh.ID)
	cases := []struct {
		lang, tag string
		pages     map[string][]string
	}{
		{"ms", "ms", map[string][]string{
			"/": {"Jumlah kehadiran", "Sabtu, 13 Mac 2027", "Jawapan ditutup pada 3 Mac 2027, 00:00 MYT",
				`data-testid="attending">37 orang`, "9 daripada 12 jemputan", "Belum menjawab (3)", "Pihak perempuan",
				"Log keluar", `aria-label="Tuan rumah"`, "Tempat tinggal", "Data demo ialah rekaan."},
			"/households": {"<h1>Senarai tetamu</h1>", "Tambah jemputan", "Nama tetamu atau keluarga", "maksimum 4 orang",
				"Kongsi di WhatsApp", "Muat turun senarai tetamu (CSV) untuk katerer", "Hadir · ",
				"text=Assalamualaikum%20%26%20salam%20sejahtera%20"},
			"/checkin": {"<h1>Daftar masuk di pintu</h1>", "0 daripada 37 orang yang dijangka telah tiba</strong> · 0 daripada 8 keluarga",
				"Nama atau kod jemputan", "Belum tiba", "Daftar masuk<span"},
			"/households/import": {"<h1>Import jemputan</h1>", "Muat naik hamparan", "Maksimum 500 keluarga dan 64 KB", "Pratonton import"},
			edit:                 {"<h1>Sunting jemputan</h1>", "← Kembali ke senarai tetamu", "Simpan perubahan", "lalu tempat untuk", "Ya, buang "},
		}},
		{"zh", "zh-Hans", map[string][]string{
			"/": {"人数统计", "2027年3月13日 星期六", "回复截止：2027年3月3日 00:00（马来西亚时间）",
				`data-testid="attending">37 人`, "12 份邀请中已回复 9 份", "尚未回复（3）", "女方", "退出登录", "剩余名额"},
			"/households":        {"<h1>宾客名单</h1>", "新增邀请", "宾客或家庭名称", "最多 4 人", "通过 WhatsApp 分享", "出席 · "},
			"/checkin":           {"<h1>入口签到</h1>", "预计 37 人中已到 0 人</strong> · 8 户出席家庭中已到 0 户", "名称或邀请码", "尚未到达"},
			"/households/import": {"<h1>导入邀请</h1>", "上传电子表格", "每个文件最多 500 户、64 KB", "预览导入"},
			edit:                 {"<h1>编辑邀请</h1>", "← 返回宾客名单", "保存修改", "并释放 ", "是的，删除 "},
		}},
	}
	for _, tc := range cases {
		for path, wants := range tc.pages {
			res, body := do(t, h, getReq(path+sep(path)+"lang="+tc.lang, c))
			if res.StatusCode != http.StatusOK {
				t.Fatalf("%s %s: status %d", tc.lang, path, res.StatusCode)
			}
			if !strings.Contains(body, `<html lang="`+tc.tag+`">`) || res.Header.Get("Content-Language") != tc.tag {
				t.Errorf("%s %s: html lang / Content-Language wrong (%q)", tc.lang, path, res.Header.Get("Content-Language"))
			}
			if !strings.Contains(body, `class="langs"`) || !strings.Contains(body, `hreflang="`+tc.tag+`" aria-current="true"`) {
				t.Errorf("%s %s: language switcher missing or wrong current language", tc.lang, path)
			}
			for _, w := range wants {
				if !strings.Contains(body, w) {
					t.Errorf("%s %s: missing %q", tc.lang, path, w)
				}
			}
			for _, en := range englishLeftovers {
				if strings.Contains(body, en) {
					t.Errorf("%s %s: English left on the page: %q", tc.lang, path, en)
				}
			}
		}
	}
}

func sep(path string) string {
	if strings.Contains(path, "?") {
		return "&"
	}
	return "?"
}

func TestHostSignInPerLanguage(t *testing.T) {
	h := newServer(t, true, seedTime)
	req := getReq("/login", nil)
	req.Header.Set("Accept-Language", "ms-MY,ms;q=0.9,en;q=0.5")
	res, body := do(t, h, req)
	if res.StatusCode != 200 || !strings.Contains(body, `<html lang="ms">`) || !strings.Contains(body, "<h1>Log masuk tuan rumah</h1>") ||
		!strings.Contains(body, "Kata laluan tuan rumah") || strings.Contains(body, "Sign in") {
		t.Errorf("ms sign-in page wrong: %d", res.StatusCode)
	}
	res, body = do(t, h, withLang(formReq("/login", url.Values{"password": {"not the password"}}, nil), "zh"))
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "密码不正确。") || !strings.Contains(body, `<html lang="zh-Hans">`) {
		t.Errorf("zh wrong password: %d", res.StatusCode)
	}
	// The language switcher after a failed post goes back to the sign-in page.
	if !strings.Contains(body, `href="/login?lang=ms"`) {
		t.Error("switcher after a post should link to /login")
	}
	for range maxFailures {
		do(t, h, formReq("/login", url.Values{"password": {"still wrong!!"}}, nil))
	}
	req = formReq("/login", url.Values{"password": {testPassword}}, nil)
	req.Header.Set("Accept-Language", "ms")
	res, body = do(t, h, req)
	if res.StatusCode != http.StatusTooManyRequests || !strings.Contains(body, "Terlalu banyak cubaan kata laluan yang salah.") {
		t.Errorf("ms lockout: %d", res.StatusCode)
	}
}

func TestHostErrorsPerLanguage(t *testing.T) {
	h, st := newServerWithStore(t, true, seedTime)
	c := signIn(t, h)
	_, page := do(t, h, getReq("/households", c))
	token := csrfOf(t, page)
	hh, reply := attendingHousehold(t, st)
	id := fmt.Sprint(hh.ID)

	post := func(lang, path string, form url.Values) (*http.Response, string) {
		t.Helper()
		form.Set("csrf", token)
		return do(t, h, withLang(formReq(path, form, c), lang))
	}
	checks := []struct {
		lang, path string
		form       url.Values
		status     int
		want       string
	}{
		{"zh", "/households", url.Values{"name": {"  "}, "side": {"bride"}, "max_pax": {"2"}}, 422, "请输入邀请名称（最多 80 个字）。"},
		{"ms", "/households", url.Values{"name": {"X"}, "side": {"cousins"}, "max_pax": {"2"}}, 422, "Sila pilih pihak."},
		{"ms", "/households", url.Values{"name": {"X"}, "side": {"bride"}, "max_pax": {"99"}}, 422, "Bilangan orang mestilah nombor bulat dari 1 hingga 30."},
		{"zh", "/households/" + id, url.Values{"name": {hh.Name}, "side": {string(hh.Side)}, "max_pax": {"1"}}, 422,
			fmt.Sprintf("对方已回复 %d 人出席。请将上限保持在 %d 或以上", reply.Pax, reply.Pax)},
		{"ms", "/households/" + id + "/remove", url.Values{}, 422, "Tandakan kotak untuk mengesahkan, kemudian tekan Buang jemputan."},
		{"zh", "/checkin/" + id, url.Values{"arrived": {"99"}}, 422,
			fmt.Sprintf("请为 %s 输入 0 到 %d 之间的数字（其邀请最多 %d 人）。", html.EscapeString(hh.Name), hh.MaxPax, hh.MaxPax)},
		{"ms", "/households/99999", url.Values{"name": {"X"}, "side": {"bride"}, "max_pax": {"2"}}, 404, "Jemputan ini mungkin telah dibuang."},
	}
	for _, ck := range checks {
		res, body := post(ck.lang, ck.path, ck.form)
		if res.StatusCode != ck.status || !strings.Contains(body, ck.want) {
			t.Errorf("%s POST %s: status %d, want %d with %q", ck.lang, ck.path, res.StatusCode, ck.status, ck.want)
		}
	}
	// After a refused edit the switcher links to the edit page, not the post URL.
	_, body := post("zh", "/households/"+id, url.Values{"name": {""}, "side": {"bride"}, "max_pax": {"2"}})
	if !strings.Contains(body, `href="/households/`+id+`/edit?lang=ms"`) {
		t.Error("switcher after a refused edit should link to the edit page")
	}
	// The door search survives a language switch.
	_, body = do(t, h, getReq("/checkin?q=keluarga&lang=ms", c))
	if !strings.Contains(body, `href="/checkin?lang=zh&amp;q=keluarga"`) {
		t.Error("switcher should keep the door search")
	}
	_, body = post("zh", "/checkin/"+id, url.Values{"arrived": {"99"}, "q": {"keluarga"}})
	if !strings.Contains(body, `href="/checkin?lang=en&amp;q=keluarga"`) {
		t.Error("switcher after a refused check-in should keep the search")
	}
	// Notices after the redirect.
	_, body = do(t, h, withLang(getReq("/checkin?done="+id, c), "ms"))
	if !strings.Contains(body, "Daftar masuk untuk "+html.EscapeString(hh.Name)+" telah dibatalkan.") {
		t.Error("ms undo notice missing")
	}
	_, body = do(t, h, withLang(getReq("/households?imported=3", c), "zh"))
	if !strings.Contains(body, "已导入 3 份邀请。") {
		t.Error("zh import notice missing")
	}
	// A walk-in without a booking gets the "No booking" row.
	walkIn := notRepliedHousehold(t, st)
	if res, _ := post("ms", fmt.Sprintf("/checkin/%d", walkIn.ID), url.Values{"arrived": {"1"}}); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("walk-in check-in: %d", res.StatusCode)
	}
	_, body = do(t, h, withLang(getReq("/checkin", c), "ms"))
	if !strings.Contains(body, "Tiada tempahan <span class=\"muted\">(tidak hadir atau belum menjawab)</span>") {
		t.Error("ms no-booking row missing")
	}
	_, body = do(t, h, withLang(getReq("/checkin", c), "zh"))
	if !strings.Contains(body, "未预订 <span class=\"muted\">（不出席或未回复）</span>") {
		t.Error("zh no-booking row missing")
	}
}

func TestHostImportPerLanguage(t *testing.T) {
	h := newServer(t, true, seedTime)
	c := signIn(t, h)
	_, page := do(t, h, getReq("/households/import", c))
	token := csrfOf(t, page)
	file := "household,side,invited_pax\nKeluarga Baru,lelaki,3\nKeluarga Baru,bride,2\n=SUM(A1),bride,2\nTiada Pihak,cousins,2\n"
	res, body := do(t, h, withLang(uploadReq(t, token, []byte(file), c), "ms"))
	for _, want := range []string{"1 jemputan sedia untuk diimport · 3 baris akan dilangkau.", "Nama sama seperti baris 2.",
		"Nama bermula dengan = ", "Pihak mestilah bride, groom atau family", "Baris 3", "Import 1 jemputan", "Pihak lelaki · maksimum 3 orang"} {
		if res.StatusCode != 200 || !strings.Contains(body, want) {
			t.Errorf("ms preview: status %d, missing %q", res.StatusCode, want)
		}
	}
	res, body = do(t, h, withLang(uploadReq(t, token, []byte("name;side\nX;bride\n"), c), "zh"))
	if res.StatusCode != 422 || !strings.Contains(body, "第一行必须是列名 household、side 和 invited_pax。") {
		t.Errorf("zh header error: %d", res.StatusCode)
	}
	res, body = do(t, h, withLang(formReq("/households/import", url.Values{"csrf": {token}}, c), "zh"))
	if res.StatusCode != 422 || !strings.Contains(body, "请先选择一个 CSV 文件。") {
		t.Errorf("zh no file: %d", res.StatusCode)
	}
}

// A ?lang= on a host page is remembered, and the next post uses it.
func TestHostLanguageCookie(t *testing.T) {
	h := newServer(t, true, seedTime)
	c := signIn(t, h)
	res, _ := do(t, h, getReq("/households?lang=zh", c))
	lc := langCookieOf(res)
	if lc == nil || lc.Value != "zh" || !lc.HttpOnly {
		t.Fatalf("lang cookie %+v", lc)
	}
	_, page := do(t, h, getReq("/households", c))
	req := formReq("/households", url.Values{"csrf": {csrfOf(t, page)}, "name": {""}, "side": {"bride"}, "max_pax": {"2"}}, c)
	req.AddCookie(lc)
	_, body := do(t, h, req)
	if !strings.Contains(body, "请输入邀请名称") {
		t.Error("post after ?lang=zh should answer in Chinese")
	}
	// Default stays English with the switcher.
	_, body = do(t, h, getReq("/", c))
	if !strings.Contains(body, `<html lang="en">`) || !strings.Contains(body, `class="langs"`) || !strings.Contains(body, "Headcount") {
		t.Error("default host page should be English with a switcher")
	}
}
