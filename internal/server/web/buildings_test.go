package web_test

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"

	"github.com/layer87-labs/nosquare/examples"
	"github.com/layer87-labs/nosquare/internal/server/config"
)

// archive packs an example. change replaces or adds files.
func archive(t testing.TB, name string, change map[string]string) []byte {
	t.Helper()
	root := filepath.Join("..", "..", "..", "examples", name)
	files := map[string][]byte{}
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		relative, _ := filepath.Rel(root, path)
		files[filepath.ToSlash(relative)] = data
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for path, content := range change {
		files[path] = []byte(content)
	}
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for path, data := range files {
		f, _ := w.Create(path)
		_, _ = f.Write(data)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func (b *browser) api(method, path string, body []byte, headers ...string) answer {
	b.i.t.Helper()
	r, err := http.NewRequest(method, b.i.URL+"/api/v1"+path, bytes.NewReader(body))
	if err != nil {
		b.i.t.Fatal(err)
	}
	r.Header.Set("Origin", b.i.URL)
	for n := 0; n+1 < len(headers); n += 2 {
		r.Header.Set(headers[n], headers[n+1])
	}
	return b.do(r)
}

func (b *browser) upload(path string, file []byte, fields ...string) answer {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for n := 0; n+1 < len(fields); n += 2 {
		_ = w.WriteField(fields[n], fields[n+1])
	}
	f, _ := w.CreateFormFile("archive", "building.zip")
	_, _ = f.Write(file)
	_ = w.Close()
	r, _ := http.NewRequest("POST", b.i.URL+path, &body)
	r.Header.Set("Content-Type", w.FormDataContentType())
	r.Header.Set("Origin", b.i.URL)
	return b.do(r)
}

func field(t testing.TB, a answer, name string) string {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal([]byte(a.Body), &body); err != nil {
		t.Fatalf("%d %.200s: %v", a.Status, a.Body, err)
	}
	text, _ := body[name].(string)
	return text
}

// create uploads the detached house and returns the ids of building and version.
func (b *browser) create(name string) (building, version string) {
	b.i.t.Helper()
	a := b.api("POST", "/buildings?name="+name, archive(b.i.t, "detached-house", nil), "Content-Type", "application/zip")
	if a.Status != http.StatusCreated {
		b.i.t.Fatalf("create: %d %.500s", a.Status, a.Body)
	}
	return field(b.i.t, a, "building"), field(b.i.t, a, "id")
}

const newRow = `{"session": "2026-12-23-a", "message": "one more", "confirmed": true, "observations": [{"kind": "note", "note": "seen"}]}`

// person signs in somebody who has been approved.
func (i *instance) person(email string) *browser {
	i.t.Helper()
	i.account(email)
	return i.signIn(email)
}

// TestContract runs every operation of api/openapi.yaml as the owner, as a stranger and without a session, and compares
// the answers with the file. An operation without a request here, or a route without an operation, fails.
func TestContract(t *testing.T) {
	source, err := os.ReadFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Paths map[string]map[string]yaml.Node
	}
	var tree any
	if err := yaml.Unmarshal(source, &document); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(source, &tree); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(tree)
	if err != nil {
		t.Fatal(err)
	}
	contract, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	if err := compiler.AddResource("openapi.json", contract); err != nil {
		t.Fatal(err)
	}
	described := map[string]bool{}
	for path, item := range document.Paths {
		for method := range item {
			if method != "parameters" {
				described[strings.ToUpper(method)+" "+path] = true
			}
		}
	}
	routes, err := os.ReadFile("routes.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`"([A-Z]+) /api/v1([^"]*)"`).FindAllStringSubmatch(string(routes), -1) {
		if !described[m[1]+" "+m[2]] {
			t.Errorf("%s %s is not in openapi.yaml", m[1], m[2])
		}
	}
	// check follows the references of the contract for one answer
	check := func(operation string, a answer) {
		t.Helper()
		method, path, _ := strings.Cut(operation, " ")
		responses := walk(contract, "paths", path, strings.ToLower(method), "responses").(map[string]any)
		status := http.StatusText(a.Status)
		response, ok := responses[itoa(a.Status)]
		if !ok {
			response, ok = responses["default"], a.Status >= 400
		}
		if !ok {
			t.Errorf("%s: status %d %s is not described", operation, a.Status, status)
			return
		}
		response = resolve(contract, response)
		content, _ := response.(map[string]any)["content"].(map[string]any)
		if content == nil {
			if a.Body != "" {
				t.Errorf("%s: %d has a body", operation, a.Status)
			}
			return
		}
		kind := a.Header.Get("Content-Type")
		media, ok := content[kind].(map[string]any)
		if !ok {
			t.Errorf("%s: content type %q is not described", operation, kind)
			return
		}
		schema, ok := media["schema"].(map[string]any)
		if !ok {
			return
		}
		body, err := jsonschema.UnmarshalJSON(strings.NewReader(a.Body))
		if err != nil {
			t.Errorf("%s: %v", operation, err)
			return
		}
		name := "schema-" + strings.NewReplacer(" ", "", "/", "-", "{", "", "}", "").Replace(operation) + "-" + itoa(a.Status) + ".json"
		compiled, err := compiler.Compile("openapi.json" + pointerOf(contract, schema))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := compiled.Validate(body); err != nil {
			t.Errorf("%s: %v\n%.300s", operation, err, a.Body)
		}
	}

	i := start(t)
	owner, stranger, nobody := i.signIn("admin@example.org"), i.person("stranger@example.org"), i.browser()
	building, first := owner.create("House")
	zipped := archive(t, "detached-house", nil)
	changed := archive(t, "detached-house", map[string]string{"observations/2026-12-22-z.jsonl": ""})
	head, invitation, account := first, "", i.account("admin@example.org")
	type request struct {
		operation string
		body      []byte
		kind      string
		status    int
	}
	js, zp := "application/json", "application/zip"
	for _, r := range []request{
		{"GET /buildings", nil, "", 200},
		{"POST /buildings", zipped, zp, 201},
		{"GET /buildings/{building}", nil, "", 200},
		{"PATCH /buildings/{building}", []byte(`{"name": "Home"}`), js, 200},
		{"GET /buildings/{building}/versions", nil, "", 200},
		{"POST /buildings/{building}/versions", zipped, zp, 200}, // nothing has changed
		{"POST /buildings/{building}/versions", changed, zp, 201},
		{"POST /buildings/{building}/observations", []byte(newRow), js, 201},
		{"GET /buildings/{building}/versions/{version}", nil, "", 200},
		{"GET /buildings/{building}/versions/{version}/geometry", nil, "", 200},
		{"GET /buildings/{building}/versions/{version}/sun", nil, "", 200},
		{"GET /buildings/{building}/versions/{version}/report", nil, "", 200},
		{"GET /buildings/{building}/versions/{version}/archive", nil, "", 200},
		{"PUT /buildings/{building}/versions/{version}/pin", nil, "", 204},
		{"DELETE /buildings/{building}/versions/{version}", nil, "", 409}, // pinned
		{"DELETE /buildings/{building}/versions/{version}/pin", nil, "", 204},
		{"POST /buildings/{building}/versions/{version}/restore", nil, "", 201},
		{"DELETE /buildings/{building}/versions/{version}", nil, "", 204},
		{"GET /buildings/{building}/members", nil, "", 200},
		{"PATCH /buildings/{building}/members/{account}", []byte(`{"role": "viewer"}`), js, 409}, // the last owner
		{"DELETE /buildings/{building}/members/{account}", nil, "", 409},
		{"GET /buildings/{building}/invitations", nil, "", 200},
		{"POST /buildings/{building}/invitations", []byte(`{"email": "guest@example.org", "role": "viewer"}`), js, 201},
		{"DELETE /buildings/{building}/invitations/{invitation}", nil, "", 204},
		{"GET /buildings/{building}/audit", nil, "", 200},
		{"GET /invitations", nil, "", 200},
		{"POST /invitations/{invitation}/accept", nil, "", 404}, // not the invited one
		{"POST /invitations/{invitation}/decline", nil, "", 404},
		{"DELETE /buildings/{building}", nil, "", 204},
		{"POST /buildings/{building}/restore", nil, "", 200},
	} {
		method, path, _ := strings.Cut(r.operation, " ")
		delete(described, r.operation)
		path = strings.NewReplacer("{building}", building, "{version}", first, "{account}", account, "{invitation}", invitation).Replace(path)
		headers := []string{"Content-Type", r.kind, "If-Match", `"` + head + `"`}
		if a := nobody.api(method, path, r.body, headers...); a.Status != 401 {
			t.Errorf("%s without a session: %d", r.operation, a.Status)
		} else {
			check(r.operation, a)
		}
		if strings.Contains(r.operation, "{building}") {
			before := i.count(`select count(*) from versions`)
			a := stranger.api(method, path, r.body, headers...)
			if a.Status != 404 {
				t.Errorf("%s as a stranger: %d", r.operation, a.Status)
			}
			check(r.operation, a)
			if strings.Contains(a.Body, "Home") || i.count(`select count(*) from versions`) != before {
				t.Errorf("%s: a stranger has seen or changed something", r.operation)
			}
		}
		a := owner.api(method, path, r.body, headers...)
		if a.Status != r.status {
			t.Errorf("%s: %d, want %d: %.400s", r.operation, a.Status, r.status, a.Body)
		}
		check(r.operation, a)
		if strings.HasPrefix(r.operation, "POST") && strings.HasSuffix(r.operation, "/invitations") {
			invitation = field(t, a, "id")
		}
		if etag := strings.Trim(a.Header.Get("ETag"), `"`); a.Status < 300 && strings.HasPrefix(path, "/buildings/"+building) && len(etag) == 36 {
			head = etag
		}
	}
	for operation := range described {
		t.Errorf("%s has no request in this test", operation)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func walk(node any, keys ...string) any {
	for _, key := range keys {
		m, _ := node.(map[string]any)
		node = m[key]
	}
	return node
}

func resolve(document, node any) any {
	if m, ok := node.(map[string]any); ok {
		if ref, ok := m["$ref"].(string); ok {
			return walk(document, strings.Split(strings.TrimPrefix(ref, "#/"), "/")...)
		}
	}
	return node
}

// pointerOf finds the place of a schema object in the document, so that its references resolve there.
func pointerOf(document any, target map[string]any) string {
	var find func(node any, path string) string
	find = func(node any, path string) string {
		m, ok := node.(map[string]any)
		if !ok {
			return ""
		}
		if sameMap(m, target) {
			return path
		}
		for key, value := range m {
			if found := find(value, path+"/"+strings.NewReplacer("~", "~0", "/", "~1", "{", "%7B", "}", "%7D").Replace(key)); found != "" {
				return found
			}
		}
		return ""
	}
	return find(document, "#")
}

func sameMap(a, b map[string]any) bool {
	const mark = "x-found"
	b[mark] = true
	_, same := a[mark]
	delete(b, mark)
	return same
}

// targz packs the files of a zip archive the other way.
func targz(t testing.TB, packed []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	w := tar.NewWriter(z)
	for name, content := range unzip(t, string(packed)) {
		if err := w.WriteHeader(&tar.Header{Name: "my house/" + name, Mode: 0o600, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(content))
	}
	if err := errors.Join(w.Close(), z.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// Defect: fittings that were counted per room were missing after an upload, and nobody was told.
func TestUploadKeepsEveryFile(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	more := map[string]string{"sheets/m-1.json": `{"id": "m-1"}`, "sheets/latest": "m-1\n", "types/mine/deep/own.yaml": "types: []\n"}
	for _, name := range examples.Names {
		packed := archive(t, name, more)
		sent := unzip(t, string(packed))
		for mediaType, data := range map[string][]byte{"application/zip": packed, "application/gzip": targz(t, packed)} {
			a := ada.api("POST", "/buildings", data, "Content-Type", mediaType)
			if a.Status != http.StatusCreated || strings.Contains(a.Body, "left_out") {
				t.Fatalf("%s as %s: %d %.500s", name, mediaType, a.Status, a.Body)
			}
			download := ada.api("GET", "/buildings/"+field(t, a, "building")+"/versions/"+field(t, a, "id")+"/archive", nil)
			if download.Status != http.StatusOK {
				t.Fatalf("%s as %s: %d %s", name, mediaType, download.Status, download.Body)
			}
			back := unzip(t, download.Body)
			for file, content := range sent {
				if got, there := back["building/"+file]; !strings.HasPrefix(file, "derived/") && (!there || got != content) {
					t.Errorf("%s as %s: %s is lost or changed", name, mediaType, file)
				}
			}
		}
	}
}

func TestUploadNamesWhatIsNotKept(t *testing.T) {
	i := start(t)
	ada := i.person("ada@example.org")
	photo := map[string]string{"evidence/<b>photo.jpg": "x", ".git/config": "x"}
	const want = `"left_out":{"count":1,"files":["evidence/\u003cb\u003ephoto.jpg"]}`
	a := ada.api("POST", "/buildings", archive(t, "terraced-house", photo), "Content-Type", "application/zip")
	if a.Status != http.StatusCreated || !strings.Contains(a.Body, want) {
		t.Errorf("new building: %d %.300s", a.Status, a.Body)
	}
	id, head := field(t, a, "building"), field(t, a, "id")
	// the same files again: nothing new is stored, but the photo is not kept either
	if a = ada.api("POST", "/buildings/"+id+"/versions", archive(t, "terraced-house", photo), "If-Match", head, "Content-Type", "application/zip"); a.Status != http.StatusOK || !strings.Contains(a.Body, want) {
		t.Errorf("same version: %d %.300s", a.Status, a.Body)
	}
	for path, fields := range map[string][]string{"/buildings/new": nil, "/buildings/" + id + "/new": {"head", head}} {
		if page := ada.upload(path, archive(t, "terraced-house", photo), fields...); page.Status != http.StatusOK ||
			!strings.Contains(page.Body, "<code>evidence/&lt;b&gt;photo.jpg</code>") || strings.Contains(page.Body, ".git") {
			t.Errorf("%s: %d %.2000s", path, page.Status, page.Body)
		}
	}
	many := map[string]string{}
	for n := range 25 {
		many[fmt.Sprintf("evidence/%02d.jpg", n)] = "x"
	}
	if page := ada.upload("/buildings/new", archive(t, "terraced-house", many)); !strings.Contains(page.Body, "and 5 more") || strings.Contains(page.Body, "20.jpg") {
		t.Errorf("many files: %.2000s", page.Body)
	}
}

func TestUploadInTheBrowser(t *testing.T) {
	i := start(t)
	b := i.signIn("admin@example.org")
	a := b.upload("/buildings/new", archive(t, "detached-house", nil), "name", `<script>alert(1)</script>`)
	if a.Status != 303 {
		t.Fatalf("%d %.800s", a.Status, a.Body)
	}
	page := b.get(a.Location)
	if page.Status != 200 || strings.Contains(page.Body, "<script>alert") || !strings.Contains(page.Body, "&lt;script&gt;alert(1)") {
		t.Errorf("%d: the name is markup", page.Status)
	}
	if list := b.get("/buildings").Body; !strings.Contains(list, `<svg class="plan"`) || strings.Contains(list, "<script>alert") {
		t.Error("no preview, or the name is markup")
	}
	// all problems of the files at once, the form stays, nothing is stored
	broken := b.upload("/buildings/new", archive(t, "detached-house", map[string]string{"model/building.yaml": "a: ["}))
	if broken.Status != 422 || !strings.Contains(broken.Body, "model/building.yaml") || !strings.Contains(broken.Body, `type="file"`) {
		t.Errorf("%d %.300s", broken.Status, broken.Body)
	}
	if n := i.count(`select count(*) from buildings`); n != 1 {
		t.Errorf("%d buildings", n)
	}
	if other := i.person("stranger@example.org").get(a.Location); other.Status != 404 {
		t.Errorf("a stranger gets %d", other.Status)
	}
}

func TestTwoPeopleDoNotOverwriteEachOther(t *testing.T) {
	i := start(t)
	b := i.signIn("admin@example.org")
	building, head := b.create("House")
	path := "/buildings/" + building + "/versions"
	one := archive(t, "detached-house", map[string]string{"observations/2026-12-22-y.jsonl": ""})
	two := archive(t, "detached-house", map[string]string{"observations/2026-12-22-z.jsonl": ""})
	for name, test := range map[string]struct {
		headers []string
		want    int
		code    string
	}{
		"no If-Match": {[]string{"Content-Type", "application/zip"}, 428, "E_IF_MATCH"},
	} {
		if a := b.api("POST", path, one, test.headers...); a.Status != test.want || field(t, a, "code") != test.code {
			t.Errorf("%s: %d %s", name, a.Status, a.Body)
		}
	}
	if a := b.api("POST", path, one, "Content-Type", "application/zip", "If-Match", `"`+head+`"`); a.Status != 201 {
		t.Fatalf("first: %d %s", a.Status, a.Body)
	}
	if a := b.api("POST", path, two, "Content-Type", "application/zip", "If-Match", `"`+head+`"`); a.Status != 412 || field(t, a, "code") != "E_VERSION_CONFLICT" {
		t.Errorf("second: %d %s", a.Status, a.Body)
	}
}

func TestIdempotencyKey(t *testing.T) {
	i := start(t)
	b := i.signIn("admin@example.org")
	file := archive(t, "detached-house", nil)
	send := func(who *browser, key string, body []byte) answer {
		return who.api("POST", "/buildings", body, "Content-Type", "application/zip", "Idempotency-Key", key)
	}
	first, second := send(b, "key-00000001", file), send(b, "key-00000001", file)
	if first.Status != 201 || second.Status != 201 || first.Body != second.Body || second.Header.Get("ETag") != first.Header.Get("ETag") {
		t.Errorf("%d %d", first.Status, second.Status)
	}
	if n := i.count(`select count(*) from buildings`); n != 1 {
		t.Errorf("%d buildings, want 1", n)
	}
	if a := send(b, "key-00000001", []byte("else")); a.Status != 422 || field(t, a, "code") != "E_IDEMPOTENCY_KEY" {
		t.Errorf("another request with the same key: %d", a.Status)
	}
	if a := send(i.person("other@example.org"), "key-00000001", file); a.Status != 201 || a.Body == first.Body {
		t.Errorf("the key of somebody else: %d", a.Status)
	}
	// a failed request does not use up the key
	if a := send(b, "key-00000002", []byte("broken")); a.Status != 422 {
		t.Errorf("broken: %d", a.Status)
	}
	if a := send(b, "key-00000002", file); a.Status != 201 {
		t.Errorf("after the failure: %d %s", a.Status, a.Body)
	}
}

func TestLimitsOfAnAccount(t *testing.T) {
	house := archive(t, "detached-house", nil)
	i := start(t, func(c *config.Config) { c.Limits.Buildings = 1; c.Limits.UploadBytes = int64(len(house)) + 10_000 })
	b := i.signIn("admin@example.org")
	b.create("House")
	a := b.api("POST", "/buildings", house, "Content-Type", "application/zip")
	if a.Status != 403 || field(t, a, "code") != "E_QUOTA_BUILDINGS" {
		t.Errorf("second building: %d %s", a.Status, a.Body)
	}
	if a := b.api("POST", "/buildings", bytes.Repeat([]byte("x"), len(house)+20_000), "Content-Type", "application/zip"); a.Status != 413 {
		t.Errorf("large upload: %d", a.Status)
	}
	if a := b.upload("/buildings/new", bytes.Repeat([]byte("x"), 300_000)); a.Status != 413 || !strings.Contains(a.Body, `type="file"`) {
		t.Errorf("large form: %d", a.Status)
	}
}

// Threat: a building that takes very long. The caller is told, and the log has the code.
func TestRunawayDerive(t *testing.T) {
	i := start(t, func(c *config.Config) { c.Limits.DeriveTimeout = time.Millisecond })
	b := i.signIn("admin@example.org")
	a := b.api("POST", "/buildings", archive(t, "office", nil), "Content-Type", "application/zip")
	if a.Status != 422 || field(t, a, "code") != "E_DERIVE_TIMEOUT" || i.count(`select count(*) from buildings`) != 0 {
		t.Errorf("%d %s", a.Status, a.Body)
	}
}

func TestDownloadsAndCaching(t *testing.T) {
	i := start(t)
	b := i.signIn("admin@example.org")
	building, version := b.create("House")
	path := "/buildings/" + building + "/versions/" + version
	g := b.api("GET", path+"/geometry", nil)
	if g.Header.Get("Cache-Control") != "private, no-cache" {
		t.Errorf("Cache-Control %q", g.Header.Get("Cache-Control"))
	}
	if again := b.api("GET", path+"/geometry", nil, "If-None-Match", g.Header.Get("ETag")); again.Status != 304 || again.Body != "" {
		t.Errorf("unchanged: %d", again.Status)
	}
	a := b.api("GET", path+"/archive", nil)
	r, err := zip.NewReader(strings.NewReader(a.Body), int64(len(a.Body)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range r.File {
		names = append(names, f.Name)
		content, _ := f.Open()
		got, _ := io.ReadAll(content)
		want, err := os.ReadFile(filepath.Join("../../../examples/detached-house", strings.TrimPrefix(f.Name, "building/")))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s is not what was uploaded", f.Name)
		}
	}
	if !slices.Contains(names, "building/nosquare.yaml") {
		t.Errorf("files %v", names)
	}
}
