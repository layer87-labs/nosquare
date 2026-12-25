// Package viewer carries the built 3D viewer: as a small web application over derived buildings and as one HTML file
// that needs neither network nor server. The sources are TypeScript; `npm run build` in this directory makes them
// ready, and a build with the tag `viewer` puts them into the binary.
package viewer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"regexp"

	"github.com/layer87-labs/nosquare/fault"
)

func built() (fs.FS, error) {
	if files == nil {
		return nil, fault.New(fault.NoViewer, "", "this binary was built without the 3D viewer")
	}
	return fs.Sub(files, "dist")
}

// Building is an entry of the list to choose from.
type Building struct {
	ID    string            `json:"id"`
	Name  string            `json:"name"`
	Names map[string]string `json:"names,omitempty"`
	// Live tells the page to ask for states/<id>.json again and again. Only `nosquare view` answers that.
	Live bool `json:"live,omitempty"`
	// Sun tells the page that suns/<id>.json has the shade on planned solar panels. Only `nosquare view` answers that.
	Sun bool `json:"sun,omitempty"`
}

// Handler serves the viewer and geometry.json of the listed buildings. geometry is called for every load of a page, so
// that a reload shows the present state; it has to be safe for concurrent use.
func Handler(list []Building, geometry func(ctx context.Context, id string) ([]byte, error)) (http.Handler, error) {
	dist, err := built()
	if err != nil {
		return nil, err
	}
	app, err := fs.Sub(dist, "app")
	if err != nil {
		return nil, err
	}
	index, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, b := range list {
		known[b.ID+".json"] = true
	}
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(app))
	mux.HandleFunc("GET /buildings/index.json", func(w http.ResponseWriter, _ *http.Request) { sendJSON(w, index) })
	mux.HandleFunc("GET /buildings/{file}", func(w http.ResponseWriter, r *http.Request) {
		file := r.PathValue("file")
		if !known[file] {
			http.NotFound(w, r)
			return
		}
		data, err := geometry(r.Context(), file[:len(file)-len(".json")])
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		sendJSON(w, data)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(w, r)
	}), nil
}

func sendJSON(w http.ResponseWriter, data []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data) // fails only when the browser has gone away
}

const start = `
const viewer = document.createElement('nosquare-viewer');
const page = document.documentElement;
const lang = page.hasAttribute('data-fixed-lang') ? page.lang : navigator.language;
viewer.setAttribute('lang', lang.startsWith('de') ? 'de' : 'en');
if (location.hash) viewer.setAttribute('view', location.hash.slice(1));
viewer.data = JSON.parse(document.getElementById('geometry').textContent);
document.body.append(viewer);
addEventListener('hashchange', () => (viewer.view = location.hash.slice(1)));
`

// The script is allowed by its hash and nothing may be loaded: the file cannot send the building anywhere.
var page = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="{{.Lang}}"{{if .Fixed}} data-fixed-lang{{end}}>
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<meta http-equiv="Content-Security-Policy" content="{{.Policy}}">
<title>{{.Title}}</title>
<style>html, body { margin: 0; height: 100% } nosquare-viewer { display: block; height: 100% }</style>
</head>
<body>
{{.Data}}
{{.Script}}
</body>
</html>
`))

// endOfScript matches what would end or confuse a script element. A backslash after the first character changes
// nothing inside strings, templates and regular expressions, the only places where a minified script has it.
var endOfScript = regexp.MustCompile(`(?i)<(/script|!--)`)

// Page returns one HTML file with the viewer and a geometry.json inside. It works offline. The interface
// has the language of the browser, or with fixed the given one.
func Page(title, lang string, fixed bool, geometry []byte) ([]byte, error) {
	dist, err := built()
	if err != nil {
		return nil, err
	}
	library, err := fs.ReadFile(dist, "lib/nosquare-viewer.js")
	if err != nil {
		return nil, err
	}
	if !json.Valid(geometry) {
		return nil, errors.New("geometry is not valid JSON")
	}
	script := string(endOfScript.ReplaceAll(library, []byte(`<\$1`))) + start
	sum := sha256.Sum256([]byte(script))
	policy := fmt.Sprintf("default-src 'none'; script-src 'sha256-%s'; style-src 'unsafe-inline'; img-src data: blob:; "+
		"base-uri 'none'; form-action 'none'", base64.StdEncoding.EncodeToString(sum[:]))
	data := bytes.ReplaceAll(geometry, []byte("<"), []byte(`\u003c`)) // "<" occurs only inside strings
	var out bytes.Buffer
	err = page.Execute(&out, struct {
		Title, Lang, Policy string
		Fixed               bool
		Data, Script        template.HTML
	}{
		title, lang, policy, fixed,
		template.HTML(`<script type="application/json" id="geometry">` + string(data) + `</script>`),
		template.HTML(`<script type="module">` + script + `</script>`),
	})
	return out.Bytes(), err
}
