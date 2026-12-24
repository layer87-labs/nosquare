package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/layer87-labs/nosquare"
	"github.com/layer87-labs/nosquare/internal/server/i18n"
	"github.com/layer87-labs/nosquare/internal/server/store"
)

//go:embed templates
var templateFiles embed.FS

//go:embed assets
var assetFiles embed.FS

var contentTypes = map[string]string{
	".css": "text/css; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".svg": "image/svg+xml",
}

type asset struct {
	contentType string
	data        []byte // gzip
}

func (s *Server) noAsset(w http.ResponseWriter, r *http.Request) {
	s.fail(w, r, s.newCall(r), store.ErrNotFound)
}

func (s *Server) isAsset(path string) bool {
	_, ok := s.assets[strings.TrimPrefix(path, "/assets/")]
	return ok && strings.HasPrefix(path, "/assets/")
}

// loadAssets returns the files by served name, which contains a hash of the content, and the paths by plain name.
// fingerprint makes the address of a file change with its content.
func fingerprint(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:6])
}

func loadAssets(viewer []byte) (map[string]asset, map[string]string) {
	served, paths := map[string]asset{}, map[string]string{}
	add := func(name string, data []byte) {
		ext := path.Ext(name)
		hashed := strings.TrimSuffix(name, ext) + "." + fingerprint(data) + ext
		paths[name] = "/assets/" + hashed
		served[hashed] = asset{contentTypes[ext], store.Pack(data)}
	}
	if len(viewer) > 0 {
		add("viewer.js", viewer)
	}
	entries, err := assetFiles.ReadDir("assets")
	if err != nil {
		panic(err)
	}
	for _, entry := range entries {
		data, err := assetFiles.ReadFile("assets/" + entry.Name())
		if err != nil {
			panic(err)
		}
		add(entry.Name(), data)
	}
	return served, paths
}

func (s *Server) asset(w http.ResponseWriter, r *http.Request) {
	a, ok := s.assets[r.PathValue("name")]
	if !ok {
		s.fail(w, r, s.newCall(r), store.ErrNotFound)
		return
	}
	w.Header().Set("Content-Type", a.contentType)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	writePacked(w, r, a.data)
}

// writePacked sends content that is stored as gzip.
func writePacked(w http.ResponseWriter, r *http.Request, packed []byte) {
	_ = copyPacked(w, r, w, packed) // the client may have gone
}

func copyPacked(w http.ResponseWriter, r *http.Request, out io.Writer, packed []byte) error {
	w.Header().Add("Vary", "Accept-Encoding")
	var content io.Reader = bytes.NewReader(packed)
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
	} else if unpacked, err := gzip.NewReader(content); err != nil {
		return err
	} else {
		content = unpacked
	}
	_, err := io.Copy(out, struct{ io.Reader }{content}) // in pieces, also when all of it is in memory
	return err
}

var pages = parsePages()

func parsePages() map[string]*template.Template {
	base := template.Must(template.New("").ParseFS(templateFiles, "templates/layout.html"))
	names, err := fs.Glob(templateFiles, "templates/*.html")
	if err != nil {
		panic(err)
	}
	result := map[string]*template.Template{}
	for _, name := range names {
		if short := strings.TrimSuffix(path.Base(name), ".html"); short != "layout" {
			result[short] = template.Must(template.Must(base.Clone()).ParseFS(templateFiles, name))
		}
	}
	return result
}

// View is what a template sees.
type View struct {
	Language, Title, Page   string
	Instance, Contact       string
	Terms, Privacy, Imprint string // links, empty when not configured
	Examples                bool
	Version, TraceID        string
	Registration            string
	Mail                    bool // whether this instance can send mail
	Person                  *store.Person
	OpenRequests            int
	Data                    any

	assets map[string]string
}

// With hands a value and the page to a part of a template.
func (v View) With(value any) []any { return []any{value, v} }

// Asset returns the path of a file, or "" when this binary has none of that name.
func (v View) Asset(name string) string { return v.assets[name] }

// Home is where the name in the corner leads. Not to "/": an operator may show a page of their own there.
func (v View) Home() string {
	if v.Person == nil {
		return "/sign-in"
	}
	return startPage
}

// T returns a text in the language of the page.
func (v View) T(key string, pairs ...string) string { return i18n.T(v.Language, key, pairs...) }

// ProblemText and ProblemNext are the texts of an error.
func (v View) ProblemText(p *Problem) string { return p.text(v.Language) }
func (v View) ProblemNext(p *Problem) string { return p.next(v.Language) }

// Machine is a moment for a <time> element; the browser then shows it in local time.
func (v View) Machine(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// Area writes square metres the way the language does.
func (v View) Area(m2 float64, digits int) string {
	text := strconv.FormatFloat(m2, 'f', digits, 64)
	if v.Language == "de" {
		text = strings.Replace(text, ".", ",", 1)
	}
	return text
}

// Size writes a number of bytes in megabytes.
func (v View) Size(bytes int64) string {
	if bytes < 1<<20 {
		return v.Area(float64(bytes)/(1<<10), 0) + " kB"
	}
	digits := 0
	if bytes < 100<<20 && bytes%(1<<20) != 0 {
		digits = 1
	}
	return strings.Replace(v.Area(float64(bytes)/(1<<20), digits), "-0", "0", 1) + " MB"
}

// Length writes a length in centimetres, as on the sheets.
func (v View) Length(mm *float64) string {
	if mm == nil {
		return "–"
	}
	text := strconv.FormatFloat(*mm/10, 'f', -1, 64)
	if v.Language == "de" {
		text = strings.Replace(text, ".", ",", 1)
	}
	return text + " cm"
}

// Administering tells whether this is a page of the administration.
func (v View) Administering() bool { return strings.HasPrefix(v.Page, "admin") }

// On is a date without the time.
func (v View) On(t time.Time) string {
	if v.Language == "de" {
		return t.UTC().Format("02.01.2006")
	}
	return t.UTC().Format(time.DateOnly)
}

// Date is what people see without JavaScript.
func (v View) Date(t time.Time) string {
	if v.Language == "de" {
		return t.UTC().Format("02.01.2006, 15:04") + " UTC"
	}
	return t.UTC().Format("2006-01-02, 15:04") + " UTC"
}

func (s *Server) render(w http.ResponseWriter, c *call, status int, page, title string, data any) {
	v := View{Language: c.language, Title: i18n.T(c.language, title), Page: page, Instance: s.Config.InstanceName,
		Contact: s.Config.Contact, Terms: s.Config.TermsURL, Privacy: s.Config.PrivacyURL, Imprint: s.Config.ImprintURL, Examples: len(s.examples) > 0, Version: nosquare.Version, TraceID: c.origin.TraceID,
		Registration: string(s.Config.Registration), Mail: s.Config.SMTP.Host != "", Person: c.person,
		OpenRequests: c.openRequests, Data: data, assets: s.assetPaths}
	var out bytes.Buffer // so that an error in a template does not leave half a page
	if err := pages[page].ExecuteTemplate(&out, "layout", v); err != nil {
		s.Log.Error("template failed", "error", err)
		http.Error(w, "Internal error, trace id "+c.origin.TraceID, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(out.Bytes()) // the client may have gone
}

func signInPath(next string) string {
	if next == "" || next == "/" {
		return "/sign-in"
	}
	return "/sign-in?next=" + url.QueryEscape(next)
}
