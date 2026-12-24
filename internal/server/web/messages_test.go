package web_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/layer87-labs/nosquare/internal/server/config"
)

func withNews(c *config.Config) { c.News = true }

var contentPattern = regexp.MustCompile(`name="content" value="([0-9a-f]{64})"`)

const (
	ticked    = `name="wanted" value="yes" checked`
	notTicked = `name="wanted" value="yes">`
)

func agreed(i *instance) int {
	return i.count(`select count(*) from news_consents where withdrawn_at is null`)
}

func TestNewsAreAQuestionAskedOnce(t *testing.T) {
	i := start(t, withNews)
	i.account("ada@example.org")
	i.account("bob@example.org")
	ada, bob := i.signIn("ada@example.org"), i.signIn("bob@example.org")
	for _, b := range []*browser{ada, bob} {
		if page := b.get("/buildings").Body; !strings.Contains(page, notTicked) || strings.Contains(page, ticked) {
			t.Fatalf("the offer: %s", page)
		}
	}
	if page := ada.get("/account").Body; !strings.Contains(page, notTicked) || agreed(i) != 0 {
		t.Fatal("agreed to without a word")
	}
	bob.post("/account/news", "no", "yes", "wanted", "yes", "next", "buildings")
	if a := ada.post("/account/news", "wanted", "yes", "next", "buildings"); a.Location != "/buildings" || agreed(i) != 1 {
		t.Fatalf("%d %s, %d agreed", a.Status, a.Location, agreed(i))
	}
	for _, b := range []*browser{ada, bob} {
		if strings.Contains(b.get("/buildings").Body, "/account/news") {
			t.Error("asked again")
		}
	}
	if page := ada.get("/account").Body; !strings.Contains(page, ticked) {
		t.Error("the account does not show it")
	}
	ada.post("/account/news") // without the tick
	if agreed(i) != 0 {
		t.Error("still agreed")
	}
	var account struct {
		News []struct {
			Wording     string
			AgreedAt    string  `json:"agreed_at"`
			WithdrawnAt *string `json:"withdrawn_at"`
		} `json:"news_consents"`
	}
	if err := json.Unmarshal([]byte(unzip(t, ada.get("/account/export").Body)["account.json"]), &account); err != nil ||
		len(account.News) != 1 || !strings.HasPrefix(account.News[0].Wording, "News by email: Now and then a mail about Test") || account.News[0].WithdrawnAt == nil {
		t.Errorf("export: %+v (%v)", account.News, err)
	}
}

func TestNoNewsWithoutTheSetting(t *testing.T) {
	i := start(t)
	i.account("ada@example.org")
	ada, boss := i.signIn("ada@example.org"), i.signIn("admin@example.org")
	if strings.Contains(ada.get("/buildings").Body+ada.get("/account").Body, "/account/news") {
		t.Error("people are asked")
	}
	if a := ada.post("/account/news", "wanted", "yes"); a.Status != http.StatusNotFound || agreed(i) != 0 {
		t.Errorf("agreed: %d", a.Status)
	}
	if a := boss.post("/admin/messages", message("news")...); a.Status != http.StatusNotFound {
		t.Errorf("written: %d", a.Status)
	}
}

func message(kind string) []string {
	return []string{"kind", kind, "subject_en", "Hello <b>", "text_en", "One\n\nhttps://example.org/en", "subject_de", "Hallo", "text_de", "Eins"}
}

func TestAMessageFromTheDraftToTheMail(t *testing.T) {
	i := start(t, withNews)
	i.account("ada@example.org")
	ada, boss := i.signIn("ada@example.org"), i.signIn("admin@example.org")
	ada.post("/account/news", "wanted", "yes")

	if a := boss.post("/admin/messages", append(message("news"), "text_de", " ")...); a.Status != http.StatusBadRequest || !strings.Contains(a.Body, "Subject and text are needed") || !strings.Contains(a.Body, "https://example.org/en") {
		t.Errorf("without a German text: %d", a.Status)
	}
	if a := boss.post("/admin/messages", append(message("news"), "text_en", strings.Repeat("ä", 5001))...); a.Status != http.StatusBadRequest {
		t.Errorf("too long: %d", a.Status)
	}
	here := boss.post("/admin/messages", message("news")...).Location
	page := boss.get(here)
	if page.Status != 200 || !strings.Contains(page.Body, "Hello &lt;b&gt;") || !strings.Contains(page.Body, "Would go to 1 people") {
		t.Fatalf("draft: %d %s", page.Status, page.Body)
	}
	preview := boss.get(here + "/mail?language=en")
	if policy := preview.Header.Get("Content-Security-Policy"); !strings.Contains(policy, "sandbox") || !strings.Contains(policy, "default-src 'none'") || strings.Contains(policy, "script") {
		t.Errorf("policy of the preview: %s", policy)
	}
	if !strings.Contains(preview.Body, `href="https://example.org/en"`) || strings.Contains(preview.Body, "cid:") {
		t.Errorf("preview: %s", preview.Body)
	}

	if a := boss.post(here + "/test"); a.Location != here+"?tested" {
		t.Fatalf("test: %d %s", a.Status, a.Body)
	}
	tests := []string{i.nextMail().Subject, i.nextMail().Subject}
	if slices.Sort(tests); tests[0] != "[Test] Hallo" || tests[1] != "[Test] Hello <b>" {
		t.Errorf("tests: %q", tests)
	}
	shown := contentPattern.FindStringSubmatch(page.Body)[1]
	for _, wrong := range []string{"", "2", "yes"} {
		if a := boss.post(here+"/confirm", "count", wrong, "content", shown); a.Status != http.StatusConflict || !strings.Contains(a.Body, "That is not the number of people") {
			t.Errorf("a code for %q people: %d", wrong, a.Status)
		}
	}
	for _, path := range []string{"", "/edit", "/mail"} {
		if a := ada.get(here + path); a.Status != http.StatusNotFound {
			t.Errorf("an ordinary account gets %s: %d", path, a.Status)
		}
	}
	if a := ada.post(here+"/confirm", "count", "1", "content", shown); a.Status != http.StatusNotFound {
		t.Errorf("an ordinary account gets a code: %d", a.Status)
	}
	// somebody changes the text while the page is open
	boss.post(here, append(message("news"), "text_en", "Other")...)
	if a := boss.post(here+"/confirm", "count", "1", "content", shown); a.Status != http.StatusConflict || !strings.Contains(a.Body, "was changed in the meantime") {
		t.Errorf("a code for a text that nobody has seen: %d", a.Status)
	}
	boss.post(here, message("news")...)

	if a := boss.post(here+"/confirm", "count", "1", "content", shown); a.Location != here+"?code" || !strings.Contains(boss.get(a.Location).Body, `name="code"`) {
		t.Fatalf("no code: %d %s", a.Status, a.Body)
	}
	letter := i.nextMail()
	code := codePattern.FindString(letter.Body)
	if letter.To != "admin@example.org" || code == "" || strings.Contains(letter.Subject, code) || !strings.Contains(letter.Body, "Hello <b>") {
		t.Fatalf("the mail with the code: %+v", letter)
	}
	thief := i.signIn("admin@example.org") // the same account in another browser
	for name, b := range map[string]*browser{"another browser": thief, "an ordinary account": ada} {
		if a := b.post(here+"/send", "code", code); a.Status == http.StatusSeeOther {
			t.Errorf("%s sends with the code", name)
		}
	}
	if a := i.browser().post("/sign-in/code", "code", code); a.Status == http.StatusSeeOther {
		t.Error("the code signs in")
	}
	if a := boss.post(here+"/send", "code", "AAAA-AAAA"); a.Status != http.StatusConflict || !strings.Contains(a.Body, "The code is wrong") || !strings.Contains(a.Body, `name="code"`) {
		t.Errorf("a wrong code: %d", a.Status)
	}
	if a := boss.post(here+"/send", "code", strings.ToLower(code)); a.Location != here {
		t.Fatalf("send: %d %s", a.Status, a.Body)
	}
	if notice := i.nextMail(); notice.To != "admin@example.org" || !strings.Contains(notice.Subject, "goes to 1 people") || !strings.Contains(notice.Body, i.URL+here) {
		t.Errorf("the notice: %+v", notice)
	}
	if moved, err := i.messages.Step(t.Context()); err != nil || !moved {
		t.Fatal(moved, err)
	}
	mail := i.nextMail()
	if mail.To != "ada@example.org" || mail.Subject != "Hello <b>" || mail.Unsubscribe == "" {
		t.Fatalf("mail: %+v", mail)
	}
	i.settled()
	if _, err := i.messages.Step(t.Context()); err != nil {
		t.Fatal(err)
	}
	if page := boss.get("/admin/messages").Body; !strings.Contains(page, "1 sent") {
		t.Errorf("list: %s", page)
	}
	if log := boss.get("/admin/log").Body; !strings.Contains(log, "Message sent") || !strings.Contains(log, "Hello &lt;b&gt;") {
		t.Errorf("log: %s", log)
	}

	link, _ := url.Parse(mail.Unsubscribe)
	scanner := i.browser()
	if a := scanner.get(link.Path); a.Status != 200 || agreed(i) != 1 {
		t.Fatalf("opening the link: %d, %d agreed", a.Status, agreed(i))
	}
	// what a mail program sends (RFC 8058): no cookie, no origin
	oneClick := func(path string) answer {
		r, _ := http.NewRequest("POST", i.URL+path, strings.NewReader("List-Unsubscribe=One-Click"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return i.browser().do(r)
	}
	unknown := oneClick("/unsubscribe/unknown")
	if agreed(i) != 1 {
		t.Fatal("an unknown link ends something")
	}
	known := oneClick(link.Path)
	trace := regexp.MustCompile(`[0-9a-f]{32}`)
	if known.Status != 200 || agreed(i) != 0 || trace.ReplaceAllString(known.Body, "") != trace.ReplaceAllString(unknown.Body, "") || known.Header.Get("Set-Cookie") != "" {
		t.Errorf("one click: %d, %d agreed, or the answers differ", known.Status, agreed(i))
	}
	i.settled()
	told := i.Log.String() + strings.Join(i.seen.Spans(), "\n") + i.metrics()
	for _, secret := range []string{strings.TrimPrefix(link.Path, "/unsubscribe/"), code, strings.ReplaceAll(code, "-", "")} {
		if strings.Contains(told, secret) {
			t.Errorf("%s is in the log or in the telemetry", secret)
		}
	}
}

func TestStopAMessage(t *testing.T) {
	i := start(t)
	i.account("ada@example.org")
	boss := i.signIn("admin@example.org")
	here := boss.post("/admin/messages", message("service")...).Location
	boss.post(here+"/confirm", "count", "2", "content", contentPattern.FindStringSubmatch(boss.get(here).Body)[1])
	boss.post(here+"/send", "code", codePattern.FindString(i.nextMail().Body))
	if a := boss.post(here + "/stop"); a.Location != here {
		t.Fatalf("stop: %d %s", a.Status, a.Body)
	}
	if moved, err := i.messages.Step(t.Context()); err != nil || moved {
		t.Error("goes on", err)
	}
	if page := boss.get(here).Body; !strings.Contains(page, "Stopped") || !strings.Contains(page, "<dd>2</dd>") {
		t.Errorf("page: %s", page)
	}
}

// People may also write to the operator that they want no more news.
func TestAdministratorsCanOnlyEndNews(t *testing.T) {
	i := start(t, withNews)
	here, bob := "/admin/accounts/"+i.account("ada@example.org"), "/admin/accounts/"+i.account("bob@example.org")
	ada, boss := i.signIn("ada@example.org"), i.signIn("admin@example.org")
	ada.post("/account/news", "wanted", "yes")
	if a := ada.post(here, "step", "news"); a.Status != http.StatusNotFound || agreed(i) != 1 {
		t.Fatalf("by an ordinary account: %d", a.Status)
	}
	if !strings.Contains(boss.get(here).Body, `value="news"`) || strings.Contains(boss.get(bob).Body, `value="news"`) {
		t.Error("the button is on the wrong page")
	}
	if a := boss.post(here, "step", "news"); a.Location != here+"?done=news" || i.count(`select count(*) from news_consents where withdrawn_by = 'request'`) != 1 {
		t.Fatalf("%d %s", a.Status, a.Location)
	}
	for _, page := range []string{here, bob} { // nothing to end, and nothing begins
		if a := boss.post(page, "step", "news", "wanted", "yes"); a.Status != http.StatusNotFound || agreed(i) != 0 {
			t.Errorf("%s: %d, %d agreed", page, a.Status, agreed(i))
		}
	}
	if !strings.Contains(boss.get("/admin/log").Body, "News ended on request") {
		t.Error("not in the log")
	}
}

func TestCodesOfAnHour(t *testing.T) {
	i := start(t)
	boss := i.signIn("admin@example.org")
	here := boss.post("/admin/messages", message("service")...).Location
	shown := contentPattern.FindStringSubmatch(boss.get(here).Body)[1]
	for n := range 6 {
		if a := boss.post(here+"/confirm", "count", "1", "content", shown); (a.Status == http.StatusSeeOther) != (n < 5) {
			t.Errorf("code %d: %d", n+1, a.Status)
		}
	}
}
