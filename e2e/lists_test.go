package e2e

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type listItem struct {
	Slug   string `json:"slug"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Brand  string `json:"brand"`
	Author struct {
		Name   string `json:"name"`
		Handle string `json:"handle"`
	} `json:"author"`
	SourcePublishedAt string   `json:"sourcePublishedAt"`
	PublishedAt       string   `json:"publishedAt"`
	Type              string   `json:"type"`
	Format            string   `json:"format"`
	Style             []string `json:"style"`
	Tone              string   `json:"tone"`
	DurationSeconds   *float64 `json:"durationSeconds"`
	Video             *struct {
		URL     string `json:"url"`
		Role    string `json:"role"`
		FeedURL string `json:"feedUrl"`
	} `json:"video"`
}

type listOut struct {
	Query          string          `json:"query"`
	Path           string          `json:"path"`
	Colour         string          `json:"colour"`
	Interpretation json.RawMessage `json:"interpretation"`
	Items          []listItem      `json:"items"`
	Shown          int             `json:"shown"`
	Total          int             `json:"total"`
	Revision       string          `json:"revision"`
	More           string          `json:"more"`
}

func bySlug(items []listItem) map[string]listItem {
	m := map[string]listItem{}
	for _, it := range items {
		m[it.Slug] = it
	}
	return m
}

func TestSearchReturnsResultsWithInterpretationAndTotal(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)

	out := testkit.JSON[listOut](e, "search", "launch", "video")

	if out.Query != "launch video" || out.Total != 560 || out.Shown != 3 || len(out.Items) != 3 {
		t.Fatalf("query %q total %d shown %d items %d", out.Query, out.Total, out.Shown, len(out.Items))
	}
	var interp struct {
		Query  string `json:"query"`
		Facets []struct{ Word, Facet string }
	}
	if err := json.Unmarshal(out.Interpretation, &interp); err != nil || interp.Query != "launch video" ||
		len(interp.Facets) != 2 || interp.Facets[0].Word != "launch" || interp.Facets[0].Facet != "category:announcement" {
		t.Errorf("interpretation %s (err %v)", out.Interpretation, err)
	}

	items := bySlug(out.Items)
	r := items[testkit.PostReflect]
	want := map[string][2]string{
		"title":             {r.Title, "Reflect: Create is live"},
		"url":               {r.URL, site.URL + "/" + testkit.PostReflect},
		"brand":             {r.Brand, "Reflect"},
		"author.name":       {r.Author.Name, "Reflect"},
		"author.handle":     {r.Author.Handle, "reflectmoney"},
		"sourcePublishedAt": {r.SourcePublishedAt, "2026-10-22"},
		"publishedAt":       {r.PublishedAt, "2026-11-08T23:16:14.915Z"},
		"type":              {r.Type, "announcement"},
		"format":            {r.Format, "video-cover"},
		"tone":              {r.Tone, "light"},
	}
	for k, v := range want {
		if v[0] != v[1] {
			t.Errorf("%s = %q, want %q", k, v[0], v[1])
		}
	}
	if r.DurationSeconds == nil || *r.DurationSeconds < 35.9 || *r.DurationSeconds > 36.1 {
		t.Errorf("durationSeconds %v, want about 36", r.DurationSeconds)
	}
	if r.Video == nil || r.Video.URL != site.URL+testkit.PostReflectVideo || r.Video.Role != "analysis" ||
		r.Video.FeedURL != site.URL+"/media/posts/x-twitter-reflectmoney-2113332492505927746-reflect-create-live.mp4" {
		t.Errorf("video %+v", r.Video)
	}

	// A post without a brand is still credited to its author.
	if g := items["akshit-pareek-we-re-launching-gridline-2026-11-18"]; g.Brand != "" || g.Author.Handle != "apareek05" || g.Tone != "dark" {
		t.Errorf("unbranded item: %+v", g)
	}
	// An image post has no video and no length.
	fal := items["fal-we-re-announcing-we-raised-our-series-2026-11-03"]
	if fal.Video != nil || fal.DurationSeconds != nil || fal.Brand != "fal" || len(fal.Style) != 1 || fal.Style[0] != "editorial" {
		t.Errorf("image item: %+v", fal)
	}

	// Signed out, only page 1 is asked for, and the output says more need login.
	if n := site.Count("/api/post-search"); n != 1 {
		t.Errorf("%d search requests, want 1", n)
	}
	if !strings.Contains(out.More, "557") || !strings.Contains(out.More, "login") {
		t.Errorf("more = %q, want the 557 not shown and that they need login", out.More)
	}
}

func TestSearchTurnsFilterOptionsIntoWords(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)

	out := testkit.JSON[listOut](e, "search", "launch", "--brand", "Ava Studio", "--style=minimal", "--colour", "blue",
		"--tone", "dark", "--category", "funding", "--subject", "crypto", "--sort", "recent")

	reqs := site.Requests()
	if len(reqs) != 1 {
		t.Fatalf("%d requests, want 1", len(reqs))
	}
	q := reqs[0].URL.Query()
	if want := "launch Ava Studio minimal blue dark funding crypto"; q.Get("q") != want || out.Query != want {
		t.Errorf("q = %q, output query %q, want %q", q.Get("q"), out.Query, want)
	}
	if q.Get("sort") != "recent" || q.Get("offset") != "0" {
		t.Errorf("sort %q offset %q, want recent and 0", q.Get("sort"), q.Get("offset"))
	}
	for _, p := range []string{"brand", "style", "colour", "tone", "category", "subject", "revision"} {
		if q.Has(p) {
			t.Errorf("sent a %s parameter; filters belong in the words", p)
		}
	}
}

func TestSearchRefusesBadOptionsWithoutARequest(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)
	for _, args := range [][]string{
		{"search", "launch", "--colour", "beige"},
		{"search", "launch", "--sort", "views"},
		{"search", "launch", "--format", "video"},
		{"search"},
	} {
		if r := e.Run(args...); r.Code != 1 || !strings.Contains(r.Stdout, `"error"`) {
			t.Errorf("%q: exit %d, stdout %s", args, r.Code, r.Stdout)
		}
	}
	if n := len(site.Requests()); n != 0 {
		t.Errorf("%d requests, want none", n)
	}
}

func TestGalleryWithAColourReturnsTheRecordedList(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)

	out := testkit.JSON[listOut](e, "gallery", "--colour", "blue")

	reqs := site.Requests()
	if len(reqs) != 1 || reqs[0].URL.Path != "/api/gallery/v2" {
		t.Fatalf("requests %v", reqs)
	}
	q := reqs[0].URL.Query()
	if q.Get("path") != "/" || q.Get("colour") != "blue" || q.Get("offset") != "0" {
		t.Errorf("query %v, want path=/ colour=blue offset=0", q)
	}
	if out.Path != "/" || out.Colour != "blue" || out.Total != 293 || out.Shown != 3 || len(out.Items) != 3 {
		t.Fatalf("path %q colour %q total %d shown %d items %d", out.Path, out.Colour, out.Total, out.Shown, len(out.Items))
	}
	items := bySlug(out.Items)
	w := items["will-king-2026-11-25"]
	if w.Brand != "Cloudflare" || w.Video == nil || w.Video.URL != site.URL+"/media/posts/x-twitter-willking-2125613785666957404-king-detail.mp4" ||
		w.DurationSeconds == nil || *w.DurationSeconds != 6 {
		t.Errorf("video item: %+v", w)
	}
	if fal := items["fal-we-re-announcing-we-raised-our-series-2026-11-03"]; fal.Video != nil || fal.Format != "single-image" {
		t.Errorf("image item: %+v", fal)
	}
	if !strings.Contains(out.More, "290") || !strings.Contains(out.More, "login") {
		t.Errorf("more = %q", out.More)
	}

	video := testkit.JSON[listOut](e, "gallery", "recent", "--colour=blue", "--video")
	if video.Shown != 2 || len(video.Items) != 2 {
		t.Errorf("--video kept %d items, want 2", len(video.Items))
	}
}

func TestGalleryListsMapToSitePaths(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)
	for args, path := range map[string]string{
		"top": "/top", "launches": "/launches", "trends": "/trends", "carousels": "/carousels",
		"explorations": "/explorations", "studios": "/studios", "in-house": "/in-house", "indie": "/indie",
		"category launch": "/categories/launch", "subject crypto": "/subjects/crypto", "brand reflectmoney": "/brands/reflectmoney",
	} {
		before := len(site.Requests())
		out := testkit.JSON[listOut](e, append([]string{"gallery"}, strings.Fields(args)...)...)
		reqs := site.Requests()[before:]
		if len(reqs) != 1 || reqs[0].URL.Query().Get("path") != path || out.Path != path {
			t.Errorf("gallery %s: requests %d, output path %q, want %s", args, len(reqs), out.Path, path)
		}
	}
	if q := testkit.JSON[listOut](e, "gallery", "subject", "ai", "--colour", "green"); q.Colour != "green" {
		t.Errorf("subject with colour: %+v", q)
	}
}

func TestGalleryRefusesColourOnABrandWithoutARequest(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)

	r := e.Run("gallery", "brand", "reflectmoney", "--colour", "blue")
	var out struct{ Error string }
	r.Decode(t, &out)
	if r.Code != 1 || !strings.Contains(out.Error, "colour") || !strings.Contains(out.Error, "brand") {
		t.Errorf("exit %d, error %q", r.Code, out.Error)
	}
	for _, args := range [][]string{
		{"gallery", "recent", "--colour", "beige"},
		{"gallery", "our-picks"},
		{"gallery", "category"},
		{"gallery", "top", "extra"},
	} {
		if r := e.Run(args...); r.Code != 1 || !strings.Contains(r.Stdout, `"error"`) {
			t.Errorf("%q: exit %d, stdout %s", args, r.Code, r.Stdout)
		}
	}
	if n := len(site.Requests()); n != 0 {
		t.Errorf("%d requests, want none", n)
	}
}

func TestListsFailClearlyOnAnUnexpectedAnswer(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	site.Handle("/api/post-search", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[]}`)
	})
	e := testkit.New(t)
	site.Use(e)
	if r := e.Run("search", "launch"); r.Code != 1 || !strings.Contains(r.Stdout, "the site may have changed") {
		t.Errorf("exit %d, stdout %s", r.Code, r.Stdout)
	}
}

func TestSearchVideoDropsResultsWithoutAVideo(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)

	out := testkit.JSON[listOut](e, "search", "launch", "--video")

	if q := site.Requests()[0].URL.Query().Get("q"); q != "launch video" {
		t.Errorf("q = %q, want the word video added", q)
	}
	if len(out.Items) != 2 || out.Shown != 2 || out.Total != 560 {
		t.Fatalf("items %d shown %d total %d, want the 2 video posts of 560", len(out.Items), out.Shown, out.Total)
	}
	for _, it := range out.Items {
		if it.Video == nil || it.Video.URL == "" {
			t.Errorf("%s has no video", it.Slug)
		}
	}
}
