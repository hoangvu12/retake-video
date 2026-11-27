package testkit

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
// (the recorded first page; deeper pages answer the signed-out 403 unless the
// request carries TestCookie, see serveList), videos generated
// by ffmpeg at the paths in Videos, and any extra routes added with Handle,
// which win over everything else. Everything else is a 404.
type FakePostsDesign struct {
	*httptest.Server
	t testing.TB

	mu       sync.Mutex
	videos   map[string]Film
	routes   map[string]http.HandlerFunc
	requests []*http.Request
	// changes counts revision changes; deeper is how many signed-in
	// deeper-page requests arrived; changeAt are the deeper-page requests
	// (1-based) on which the lists change just before answering.
	changes  int
	deeper   int
	changeAt []int
	expired  bool
}

// ExpireLogin makes the fake refuse TestCookie from now on, as the site
// refuses an expired login: the signed-out 403 past page 1.
func (f *FakePostsDesign) ExpireLogin() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.expired = true
}

// Cookies the fake knows. TestCookie is a whole cookie request header that
// unlocks deeper pages; ExpiredCookie (like any other cookie) is refused on
// them with the signed-out 403, the way the site treats an expired login.
const (
	TestCookie    = "theme=dark; __Secure-pd-session=retake-test-SECRET-7f3a9c; cf_clearance=abc123"
	ExpiredCookie = "theme=dark; __Secure-pd-session=retake-expired-SECRET-0b81e2"
)

// Signed-in page sizes after the first page (the first page is the recorded
// one, 3 items).
const (
	SearchPageSize  = 48
	GalleryPageSize = 36
)

// ChangeRevisionAt makes the lists change (a new revision) just before the
// fake answers the n-th signed-in deeper-page request from now (counted from
// 1), so that request gets the 409 a stale revision gets.
func (f *FakePostsDesign) ChangeRevisionAt(n ...int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, k := range n {
		f.changeAt = append(f.changeAt, f.deeper+k)
	}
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

// serveSearch answers any query with the recorded "launch video" search
// (see serveList).
func (f *FakePostsDesign) serveSearch(w http.ResponseWriter, r *http.Request) {
	f.serveList(w, r, "search-launch-video.json", "search", SearchPageSize, false)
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
	default:
		f.serveList(w, r, "gallery-home-blue.json", "gallery", GalleryPageSize, true)
	}
}

// serveList answers a list endpoint. Offset 0 is the recorded first page.
// Deeper pages answer the signed-out 403 unless the request's Cookie header
// is exactly TestCookie (and ExpireLogin was not called); then a revision other than page 1's (or none)
// answers 409 {"error":"Gallery changed."}, and otherwise the page holds
// synthetic items "synthetic-<kind>-NNNN", NNNN being the item's position in
// the list, pageSize of them from offset up to the recorded total.
func (f *FakePostsDesign) serveList(w http.ResponseWriter, r *http.Request, file, kind string, pageSize int, ok bool) {
	q := r.URL.Query()
	b, err := os.ReadFile(filepath.Join(moduleRoot(), "testdata", "postsdesign", "api", file))
	if err != nil {
		f.t.Errorf("fake posts.design: %v", err)
		f.serveError(w, http.StatusInternalServerError, "fixture missing")
		return
	}
	var page map[string]json.RawMessage
	if err := json.Unmarshal(b, &page); err != nil {
		f.t.Errorf("fake posts.design: %s: %v", file, err)
		f.serveError(w, http.StatusInternalServerError, "fixture broken")
		return
	}
	var total int
	var recorded string
	json.Unmarshal(page["total"], &total)
	json.Unmarshal(page["revision"], &recorded)
	f.mu.Lock()
	signedIn := r.Header.Get("Cookie") == TestCookie && !f.expired
	if q.Get("offset") != "0" && signedIn {
		f.deeper++
		if slices.Contains(f.changeAt, f.deeper) {
			f.changes++
		}
	}
	rev := recorded
	if f.changes > 0 {
		rev = fmt.Sprintf("%s-%d", recorded, f.changes)
	}
	f.mu.Unlock()

	if q.Get("offset") == "0" {
		if rev != recorded {
			page["revision"], _ = json.Marshal(rev)
			b, _ = json.Marshal(page)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(b)
		return
	}
	offset, err := strconv.Atoi(q.Get("offset"))
	switch {
	case !signedIn:
		f.serveAPI(w, http.StatusForbidden, "sign-in-403.json")
		return
	case err != nil || offset < 0:
		f.serveError(w, http.StatusBadRequest, "Invalid offset.")
		return
	case q.Get("revision") != rev:
		f.serveError(w, http.StatusConflict, "Gallery changed.")
		return
	}
	items := []map[string]any{}
	for i := offset; i < offset+pageSize && i < total; i++ {
		items = append(items, map[string]any{
			"slug":   fmt.Sprintf("synthetic-%s-%04d", kind, i),
			"title":  fmt.Sprintf("Synthetic %s post %d", kind, i),
			"type":   "announcement",
			"format": "single-image",
		})
	}
	out := map[string]any{"items": items, "total": total, "offset": offset, "revision": rev}
	if ok {
		out["ok"] = true
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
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
