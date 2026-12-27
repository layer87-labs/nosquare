package web_test

import (
	"archive/zip"
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/layer87-labs/nosquare/internal/server/config"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

// slow opens a connection that sends or reads as little as it likes.
func (b *browser) slow(method, path string, headers string, body []byte) net.Conn {
	b.i.t.Helper()
	home, _ := url.Parse(b.i.URL)
	conn, err := net.Dial("tcp", home.Host)
	if err != nil {
		b.i.t.Fatal(err)
	}
	b.i.t.Cleanup(func() { _ = conn.Close() })
	_ = conn.(*net.TCPConn).SetReadBuffer(4096)
	var cookies []string
	for _, c := range b.Jar.Cookies(home) {
		cookies = append(cookies, c.Name+"="+c.Value)
	}
	if _, err := fmt.Fprintf(conn, "%s %s HTTP/1.1\r\nHost: %s\r\nOrigin: %s\r\nCookie: %s\r\n%s\r\n%s", method, path, home.Host, b.i.URL,
		strings.Join(cookies, "; "), headers, body); err != nil {
		b.i.t.Fatal(err)
	}
	return conn
}

// reply reads the answer to a request whose body never comes.
func reply(t *testing.T, conn net.Conn) *http.Response {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("no answer: %v", err)
	}
	return response
}

func (i *instance) transfers(want string) bool {
	for range 300 {
		if strings.Contains(i.metrics(), "\nnosquare.transfers "+want+"\n") {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func tight(c *config.Config) {
	c.Limits.TransfersOwn, c.Limits.Transfers, c.Limits.Stall, c.Limits.BytesPerSecond = 2, 3, 900*time.Millisecond, 1<<20
}

const zipType = "Content-Type: application/zip\r\n"

// Threat: one account holds uploads open until the memory of the server is used up.
func TestHeldUploads(t *testing.T) {
	i := start(t, tight)
	mallory, ada, bob := i.signIn("admin@example.org"), i.person("ada@example.org"), i.person("bob@example.org")
	hold := func(b *browser) net.Conn {
		return b.slow("POST", "/api/v1/buildings", zipType+"Content-Length: 1000000\r\n", make([]byte, 1000))
	}
	begin := time.Now()
	first := hold(mallory)
	hold(mallory)
	if !i.transfers("2") {
		t.Fatal("two uploads are not on their way")
	}
	if r := reply(t, hold(mallory)); r.StatusCode != 503 || r.Header.Get("Retry-After") != "10" {
		t.Errorf("a third one of the same account: %d %v", r.StatusCode, r.Header)
	}
	hold(bob)
	if !i.transfers("3") {
		t.Error("somebody else has no place")
	}
	if r := reply(t, hold(ada)); r.StatusCode != 503 && time.Since(begin) < 800*time.Millisecond { // later the first two may be gone
		t.Errorf("a fourth one of all: %d", r.StatusCode)
	}
	if r := reply(t, first); r.StatusCode != 408 {
		t.Errorf("a stalled upload: %d", r.StatusCode)
	}
	if !i.transfers("0") {
		t.Error("stalled uploads keep their place")
	}
	mallory.create("Again")
}

// An AI client tries again when the server is busy, but gives up on a request that is wrong.
func TestBusyForAnAI(t *testing.T) {
	i := start(t, tight)
	i.publish()
	ada := i.person("ada@example.org")
	house, _ := ada.create("House")
	token := i.exchange(ada.allow(i.ask(), false, house)).Access
	for range 2 {
		ada.slow("POST", "/api/v1/buildings", zipType+"Content-Length: 1000000\r\n", make([]byte, 1000))
	}
	if !i.transfers("2") {
		t.Fatal("two uploads are not on their way")
	}
	if a := i.rpc("/mcp", token, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "Mcp-Protocol-Version", "2025-11-25"); a.Status != 503 || a.Header.Get("Retry-After") != "10" {
		t.Errorf("%d %v %s", a.Status, a.Header, a.Body)
	}
}

// Threat: an upload that sends a byte now and then never stalls and never ends.
func TestTrickledUpload(t *testing.T) {
	i := start(t, tight)
	conn := i.signIn("admin@example.org").slow("POST", "/api/v1/buildings", zipType+"Content-Length: 1000000\r\n", nil)
	begin := time.Now()
	go func() {
		for range 100 {
			if _, err := conn.Write([]byte("x")); err != nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	if r := reply(t, conn); r.StatusCode != 408 || time.Since(begin) > 2*time.Second {
		t.Errorf("%d after %v", r.StatusCode, time.Since(begin))
	}
}

// Whatever can be refused without the body is refused before the body is read.
func TestRefusedBeforeTheBody(t *testing.T) {
	i := start(t)
	owner := i.signIn("admin@example.org")
	building, _ := owner.create("House")
	viewer := i.join(owner, building, "viewer@example.org", "viewer")
	versions := "/api/v1/buildings/" + building + "/versions"
	const long, wrong = "Content-Length: 1000000\r\n", "If-Match: \"01a2a393-c197-7eff-aeb1-5cd7d6f2b708\"\r\n"
	form := "Content-Type: multipart/form-data; boundary=x\r\n"
	for _, test := range []struct {
		who          *browser
		path, header string
		want         int
	}{
		{viewer, "/api/v1/buildings", zipType + long, 403}, // a guest has no buildings
		{viewer, "/buildings/new", form + long, 403},
		{viewer, versions, zipType + wrong + long, 403},
		{viewer, "/buildings/" + building + "/new", form + long, 403},
		{viewer, "/api/v1/buildings/" + building + "/observations", "Content-Type: application/json\r\n" + wrong + "Content-Length: 200000\r\n", 403},
		{i.person("eve@example.org"), versions, zipType + wrong + long, 404},
		{owner, versions, zipType + wrong + long, 412},
		{owner, versions, zipType + long, 428},
		{owner, "/api/v1/buildings", zipType + "Content-Length: 900000000\r\n", 413},
		{owner, "/buildings/new", form + "Content-Length: 900000000\r\n", 413},
		{owner, "/api/v1/buildings", zipType + "Transfer-Encoding: chunked\r\n", 411},
		{i.browser(), "/api/v1/buildings", zipType + long, 401},
	} {
		if r := reply(t, test.who.slow("POST", test.path, test.header, nil)); r.StatusCode != test.want {
			t.Errorf("%s %q: %d, want %d", test.path, test.header, r.StatusCode, test.want)
		}
	}
}

// Threat: slow readers of large answers. Every kind of them is counted, sent in pieces and cut off.
func TestSlowReaders(t *testing.T) {
	i := start(t, tight)
	b := i.signIn("admin@example.org")
	noise := make([]byte, 600_000)
	random := rand.New(rand.NewPCG(1, 2))
	for n := range noise {
		noise[n] = byte('a' + random.IntN(26))
	}
	settings, err := os.ReadFile("../../../examples/office/nosquare.yaml")
	if err != nil {
		t.Fatal(err)
	}
	large := b.api("POST", "/buildings", archive(t, "office", map[string]string{"nosquare.yaml": string(settings) + "# " + string(noise) + "\n"}),
		"Content-Type", "application/zip")
	if large.Status != 201 {
		t.Fatalf("%d %.300s", large.Status, large.Body)
	}
	// the report of a real building is too small to be slow
	if n := i.count(`with done as (update geometries set report = $1 returning 1) select count(*) from done`, store.Pack([]byte(`"`+string(noise)+`"`))); n != 1 {
		t.Fatalf("%d reports", n)
	}
	path := "/api/v1/buildings/" + field(t, large, "building") + "/versions/" + field(t, large, "id") + "/"
	for _, what := range []string{"archive", "geometry", "report"} {
		whole := b.get(path + what) // unpacked by the client
		if whole.Status != 200 {
			t.Fatalf("%s: %d", what, whole.Status)
		}
		one := b.slow("GET", path+what, "", nil)
		b.slow("GET", path+what, "Accept-Encoding: gzip\r\n", nil)
		if !i.transfers("2") {
			t.Fatalf("%s: slow readers are not counted (%d bytes)", what, len(whole.Body))
		}
		if a := b.get(path + what); a.Status != 503 || a.Header.Get("Content-Encoding") != "" || !strings.Contains(a.Body, "E_BUSY") {
			t.Errorf("%s: a third reader: %d %.200s", what, a.Status, a.Body)
		}
		if !i.transfers("0") {
			t.Errorf("%s: slow readers keep their place", what)
		}
		response := reply(t, one)
		if data, err := io.ReadAll(response.Body); err == nil {
			t.Errorf("%s: a cut answer of %d bytes looks complete", what, len(data))
		}
	}
	unpacked, err := zip.NewReader(strings.NewReader(b.get(path+"archive").Body), int64(len(b.get(path+"archive").Body)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := unpacked.Open("building/nosquare.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if data, err := io.ReadAll(f); err != nil || !bytes.Contains(data, noise) { // also checks the checksum
		t.Errorf("content of the archive: %d bytes, %v", len(data), err)
	}
}

// Visitors without an account have places of their own.
func TestSlowVisitors(t *testing.T) {
	for range 20 {
		if slowVisitors(t) {
			return
		}
	}
	t.Error("this machine needs longer for four requests than a slow visitor may take")
}

// slowVisitors is false when it says nothing, as the slow visitors may have been cut off before the fourth one asked.
func slowVisitors(t *testing.T) bool {
	i := start(t, tight, func(c *config.Config) { c.Examples = true })
	visitor := i.browser()
	var first net.Conn
	var held *http.Response
	begin := time.Now()
	for n := range 3 {
		conn := visitor.slow("GET", "/examples/office/geometry", "", nil)
		_ = conn.SetReadDeadline(time.Now().Add(time.Minute))
		response, err := http.ReadResponse(bufio.NewReader(conn), nil) // the head comes when the visitor has got a place
		if err != nil {
			t.Fatalf("no answer: %v", err)
		}
		if response.StatusCode != 200 {
			t.Fatalf("visitor %d: %d", n+1, response.StatusCode)
		}
		if n == 0 {
			first, held = conn, response
		}
	}
	a := visitor.get("/examples/office/geometry")
	if a.Status != 503 && time.Since(begin) >= i.auth.Config.Limits.Stall {
		return false
	}
	if a.Status != 503 || strings.Contains(a.Header.Get("Cache-Control"), "public") {
		t.Errorf("a fourth one of the same network: %d %v", a.Status, a.Header)
	}
	i.signIn("admin@example.org").create("House") // members are not affected
	time.Sleep(time.Second)
	_ = first.SetReadDeadline(time.Now().Add(time.Minute))
	if data, err := io.ReadAll(held.Body); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("a slow visitor was not cut off, %d bytes, %v", len(data), err)
	}
	for range 300 { // the others are cut off at about the same time
		if a = visitor.get("/examples/office/geometry"); a.Status == 200 {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("afterwards: %d", a.Status)
	return true
}

// The first answer comes back although the account has no room for another building by now.
func TestRepeatedUploadAtTheLimit(t *testing.T) {
	i := start(t, func(c *config.Config) { c.Limits.Buildings = 1 })
	b := i.signIn("admin@example.org")
	body := archive(t, "detached-house", nil)
	first := b.api("POST", "/buildings", body, "Content-Type", "application/zip", "Idempotency-Key", "key-0001")
	again := b.api("POST", "/buildings", body, "Content-Type", "application/zip", "Idempotency-Key", "key-0001")
	if first.Status != 201 || again.Status != 201 || first.Body != again.Body {
		t.Errorf("%d, then %d %.200s", first.Status, again.Status, again.Body)
	}
	if a := b.api("POST", "/buildings", body, "Content-Type", "application/zip", "Idempotency-Key", "key-0002"); a.Status != 403 {
		t.Errorf("another one: %d", a.Status)
	}
}
