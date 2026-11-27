package testkit

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/hoangvu12/retake-video/internal/store"
)

// PostReflect is the recorded post in testdata/postsdesign: its slug, and the
// path of its detail (analysis) video on the site.
const (
	PostReflect      = "reflect-create-is-live-2026-10-22"
	PostReflectVideo = "/media/posts/x-twitter-reflectmoney-2113332492505927746-reflect-create-live-detail.mp4"
)

// FakePostsDesign is a local stand-in for posts.design. It serves the recorded
// pages in testdata/postsdesign (`/<slug>.md` from <slug>.md, `/<slug>` from
// <slug>.html), the search and gallery APIs from testdata/postsdesign/api
// (first page only, deeper pages answer the signed-out 403), videos generated
// by ffmpeg at the paths in Videos, and any extra routes added with Handle,
// which win over everything else. Everything else is a 404.
type FakePostsDesign struct {
	*httptest.Server
	t testing.TB

	mu       sync.Mutex
	videos   map[string]Film
	routes   map[string]http.HandlerFunc
	requests []*http.Request
}

// NewFakePostsDesign starts the fake site; it stops when the test ends. The
// recorded post's detail video is served as FilmCuts.
func NewFakePostsDesign(t testing.TB) *FakePostsDesign {
	t.Helper()
	f := &FakePostsDesign{t: t, videos: map[string]Film{PostReflectVideo: FilmCuts}, routes: map[string]http.HandlerFunc{}}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

// Use points env's CLI at this fake site.
func (f *FakePostsDesign) Use(e *Env) { e.Setenv(store.PostsURLEnv, f.URL) }

// Video serves film at path (e.g. "/media/posts/<id>-detail.mp4").
func (f *FakePostsDesign) Video(path string, film Film) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.videos[path] = film
}

// Handle serves path with h, ahead of the recorded pages.
func (f *FakePostsDesign) Handle(path string, h http.HandlerFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.routes[path] = h
}

// Requests returns the requests made so far, in order.
func (f *FakePostsDesign) Requests() []*http.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*http.Request(nil), f.requests...)
}

// Count is how many requests asked for path.
func (f *FakePostsDesign) Count(path string) int {
	n := 0
	for _, r := range f.Requests() {
		if r.URL.Path == path {
			n++
		}
	}
	return n
}

func (f *FakePostsDesign) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests = append(f.requests, r)
	h := f.routes[r.URL.Path]
	film, isVideo := f.videos[r.URL.Path]
	f.mu.Unlock()
	switch {
	case h != nil:
		h(w, r)
	case isVideo:
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeFile(w, r, film.Path(f.t))
	case r.URL.Path == SearchPath:
		f.serveSearch(w, r)
	case r.URL.Path == GalleryPath:
		f.serveGallery(w, r)
	default:
		f.servePage(w, r)
	}
}

// The website's list endpoints, and what the fake answers on them.
const (
	SearchPath  = "/api/post-search"
	GalleryPath = "/api/gallery/v2"
	// SearchTotal is the total of the recorded search ("launch video", 3 of
	// its 24 first-page items kept).
	SearchTotal = 560
	// GalleryTotal is the total of the recorded home gallery in blue (3 of
	// its 60 first-page items kept).
	GalleryTotal = 293
)

// serveSearch answers any query's first page with the recorded "launch
// video" search, and deeper pages with the signed-out 403.
func (f *FakePostsDesign) serveSearch(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("offset") != "0" {
		f.serveAPI(w, http.StatusForbidden, "sign-in-403.json")
		return
	}
	f.serveAPI(w, http.StatusOK, "search-launch-video.json")
}

// serveGallery answers the first page of every gallery path the site knows
// with the recorded home list in blue, refuses a colour on a brand and
// unknown paths with 400 as the site does, and deeper pages with 403.
func (f *FakePostsDesign) serveGallery(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p := q.Get("path")
	known := p == "/"
	for _, l := range []string{"/top", "/launches", "/carousels", "/trends", "/explorations", "/studios", "/in-house", "/indie"} {
		known = known || p == l
	}
	for _, pre := range []string{"/categories/", "/subjects/", "/brands/"} {
		known = known || (strings.HasPrefix(p, pre) && len(p) > len(pre))
	}
	switch {
	case !known:
		f.serveError(w, http.StatusBadRequest, "Invalid gallery page.")
	case strings.HasPrefix(p, "/brands/") && q.Get("colour") != "":
		f.serveError(w, http.StatusBadRequest, "Colour is not available here.")
	case q.Get("offset") != "0":
		f.serveAPI(w, http.StatusForbidden, "sign-in-403.json")
	default:
		f.serveAPI(w, http.StatusOK, "gallery-home-blue.json")
	}
}

func (f *FakePostsDesign) serveAPI(w http.ResponseWriter, code int, file string) {
	b, err := os.ReadFile(filepath.Join(moduleRoot(), "testdata", "postsdesign", "api", file))
	if err != nil {
		f.t.Errorf("fake posts.design: %v", err)
		code, b = http.StatusInternalServerError, []byte(`{"error":"fixture missing"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	w.Write(b)
}

func (f *FakePostsDesign) serveError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	fmt.Fprintf(w, `{"error":%q}`, msg)
}

func (f *FakePostsDesign) servePage(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	file, ctype := name+".html", "text/html; charset=utf-8"
	if strings.HasSuffix(name, ".md") {
		file, ctype = name, "text/markdown; charset=utf-8"
	}
	b, err := os.ReadFile(filepath.Join(moduleRoot(), "testdata", "postsdesign", file))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Write(b)
}
