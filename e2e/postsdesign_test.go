package e2e

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type postOut struct {
	Slug        string   `json:"slug"`
	Title       string   `json:"title"`
	URL         string   `json:"url"`
	MarkdownURL string   `json:"markdownUrl"`
	SourceURL   string   `json:"sourceUrl"`
	Caption     string   `json:"caption"`
	Brand       string   `json:"brand"`
	Kind        string   `json:"kind"`
	Media       string   `json:"media"`
	Categories  []string `json:"categories"`
	Subjects    []string `json:"subjects"`
	Author      struct {
		Name   string `json:"name"`
		Handle string `json:"handle"`
		URL    string `json:"url"`
	} `json:"author"`
	SourcePublishedAt string `json:"sourcePublishedAt"`
	CapturedAt        string `json:"capturedAt"`
	PublishedAt       string `json:"publishedAt"`
	Video             *struct {
		URL     string `json:"url"`
		Role    string `json:"role"`
		FeedURL string `json:"feedUrl"`
	} `json:"video"`
}

func TestGetReadsThePostFromItsPublicPages(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)

	p := testkit.JSON[postOut](e, "get", testkit.PostReflect)

	want := map[string][2]string{
		"slug":              {p.Slug, testkit.PostReflect},
		"title":             {p.Title, "Create is live"},
		"url":               {p.URL, site.URL + "/" + testkit.PostReflect},
		"markdownUrl":       {p.MarkdownURL, site.URL + "/" + testkit.PostReflect + ".md"},
		"sourceUrl":         {p.SourceURL, "https://x.com/reflectmoney/status/2113332492505927746"},
		"brand":             {p.Brand, "Reflect"},
		"kind":              {p.Kind, "post"},
		"media":             {p.Media, "video"},
		"author.name":       {p.Author.Name, "Reflect"},
		"author.handle":     {p.Author.Handle, "reflectmoney"},
		"author.url":        {p.Author.URL, "https://x.com/reflectmoney"},
		"sourcePublishedAt": {p.SourcePublishedAt, "2026-10-22T18:11:44.000Z"},
		"capturedAt":        {p.CapturedAt, "2026-11-08"},
		"publishedAt":       {p.PublishedAt, "2026-11-08T23:16:14.915Z"},
		"caption": {p.Caption, "Create is live. Launch a stablecoin with your name on it, on @Solana, in one transaction.\n\n" +
			"Choose the collateral from a reviewed set and decide how the interest splits between you and your holders. Press build and the coin exists.\n\n" +
			"https://reflect.money/whitelabel"},
	}
	for k, v := range want {
		if v[0] != v[1] {
			t.Errorf("%s = %q, want %q", k, v[0], v[1])
		}
	}
	if len(p.Categories) != 1 || p.Categories[0] != "Launch" || len(p.Subjects) != 2 || p.Subjects[1] != "Finance" {
		t.Errorf("categories %q, subjects %q", p.Categories, p.Subjects)
	}
	if p.Video == nil {
		t.Fatal("no video links")
	}
	if p.Video.URL != site.URL+testkit.PostReflectVideo || p.Video.Role != "analysis" {
		t.Errorf("video %+v, want the post's own detail mp4 %s", *p.Video, testkit.PostReflectVideo)
	}
	if want := site.URL + "/media/posts/x-twitter-reflectmoney-2113332492505927746-reflect-create-live.mp4"; p.Video.FeedURL != want {
		t.Errorf("feedUrl %q, want %q", p.Video.FeedURL, want)
	}
	for _, r := range site.Requests() {
		if ua := r.UserAgent(); ua == "" || r.Header.Get("Cookie") != "" {
			t.Errorf("%s sent User-Agent %q, Cookie %q", r.URL, ua, r.Header.Get("Cookie"))
		}
	}
}

type fetchOut struct {
	Film       string `json:"film"`
	Folder     string `json:"folder"`
	Path       string `json:"path"`
	Downloaded bool   `json:"downloaded"`
}

func TestFetchDownloadsTheDetailVideoOnce(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)

	got := testkit.JSON[fetchOut](e, "fetch", "https://posts.design/"+testkit.PostReflect)
	if got.Film != testkit.PostReflect || !got.Downloaded {
		t.Fatalf("fetch: %+v", got)
	}
	if want := filepath.Join(e.Work, testkit.PostReflect); got.Folder != want || filepath.Dir(got.Path) != want {
		t.Errorf("folder %q, path %q, want both in %q", got.Folder, got.Path, want)
	}
	want, err := os.ReadFile(testkit.FilmCuts.Path(t))
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(got.Path); err != nil || !bytes.Equal(b, want) {
		t.Fatalf("downloaded file differs from the served video (err %v)", err)
	}

	// The post's attribution is kept with the film for later reports.
	var post postOut
	b, err := os.ReadFile(filepath.Join(got.Folder, "post.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &post); err != nil || post.Title != "Create is live" || post.Brand != "Reflect" ||
		post.Author.Handle != "reflectmoney" || post.SourceURL == "" || post.URL == "" {
		t.Errorf("post.json: %+v (err %v)", post, err)
	}

	before := len(site.Requests())
	again := testkit.JSON[fetchOut](e, "fetch", testkit.PostReflect)
	if again.Downloaded || again.Path != got.Path {
		t.Errorf("second fetch: %+v", again)
	}
	if n := site.Count(testkit.PostReflectVideo); n != 1 {
		t.Errorf("video requested %d times, want 1", n)
	}
	if n := len(site.Requests()) - before; n != 0 {
		t.Errorf("second fetch made %d requests, want none", n)
	}
}

func TestScenesOnAPostLinkDownloadsOnceAndCreditsThePost(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)
	type scenesOut struct {
		Key struct {
			Kind string `json:"kind"`
			ID   string `json:"id"`
		} `json:"key"`
		Title     string  `json:"title"`
		URL       *string `json:"url"`
		SourceURL *string `json:"sourceUrl"`
		Scenes    []struct {
			Start     float64 `json:"start"`
			OpensWith string  `json:"opensWith"`
		} `json:"scenes"`
	}
	link := "https://posts.design/" + testkit.PostReflect
	for run := 1; run <= 2; run++ {
		got := testkit.JSON[scenesOut](e, "scenes", link)
		if got.Key.ID != testkit.PostReflect || got.Key.Kind != "gallery-item" || got.Title != "Create is live" {
			t.Errorf("run %d: key %+v, title %q", run, got.Key, got.Title)
		}
		if got.URL == nil || *got.URL != site.URL+"/"+testkit.PostReflect ||
			got.SourceURL == nil || *got.SourceURL != "https://x.com/reflectmoney/status/2113332492505927746" {
			t.Errorf("run %d: url %v, sourceUrl %v", run, got.URL, got.SourceURL)
		}
		// The served video is FilmCuts: scenes at 0, 2 and 4 s.
		f := testkit.FilmCuts
		if len(got.Scenes) != len(f.Cuts)+1 {
			t.Fatalf("run %d: %d scenes, want %d: %+v", run, len(got.Scenes), len(f.Cuts)+1, got.Scenes)
		}
		for i, cut := range f.Cuts {
			if s := got.Scenes[i+1]; math.Abs(s.Start-cut) > f.Frame() || s.OpensWith != "cut" {
				t.Errorf("run %d: scene %d %+v, want a cut at %g", run, i+2, s, cut)
			}
		}
	}
	if n := site.Count(testkit.PostReflectVideo); n != 1 {
		t.Errorf("video downloaded %d times, want once", n)
	}
}

func TestFetchUnknownSlugFailsAndLeavesNoFolder(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)
	r := e.Run("fetch", "no-such-post-2026-01-01")
	if r.Code != 1 || !strings.Contains(r.Stdout, "no such posts.design post") {
		t.Fatalf("exit %d, stdout %s", r.Code, r.Stdout)
	}
	if _, err := os.Stat(filepath.Join(e.Work, "no-such-post-2026-01-01")); err == nil {
		t.Error("a folder was made for an unknown post")
	}
}

func TestGetAcceptsPostLinks(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)
	for _, link := range []string{
		"https://posts.design/" + testkit.PostReflect,
		"https://posts.design/" + testkit.PostReflect + ".md",
		"posts.design/" + testkit.PostReflect,
		site.URL + "/" + testkit.PostReflect,
	} {
		if p := testkit.JSON[postOut](e, "get", link); p.Slug != testkit.PostReflect || p.Title != "Create is live" {
			t.Errorf("get %s: slug %q title %q", link, p.Slug, p.Title)
		}
	}
}

func TestGetUnknownSlugFailsClearly(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)
	r := e.Run("get", "no-such-post-2026-01-01")
	var out struct{ Error string }
	r.Decode(t, &out)
	if r.Code != 1 || !strings.Contains(out.Error, "no such posts.design post") || !strings.Contains(out.Error, "no-such-post-2026-01-01") {
		t.Fatalf("exit %d, error %q", r.Code, out.Error)
	}
}

func TestGetRefusesAnythingButALinkOrSlug(t *testing.T) {
	e := testkit.New(t)
	for _, arg := range []string{"https://example.com/a-post", "Not A Slug"} {
		if r := e.Run("get", arg); r.Code != 1 || !strings.Contains(r.Stdout, "not a posts.design link or slug") {
			t.Errorf("get %q: exit %d, stdout %s", arg, r.Code, r.Stdout)
		}
	}
}

func TestGetFailsWhenTheVideoPageChangedShape(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	site.Handle("/"+testkit.PostReflect, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		// Only another post's video, and no VideoObject for this post.
		io.WriteString(w, `<html><video><source src="/media/posts/other-detail.mp4"></video>`+
			`<script type="application/ld+json">{"@type":"VideoObject","url":"https://posts.design/other-post","contentUrl":"https://posts.design/media/posts/other-detail.mp4"}</script></html>`)
	})
	e := testkit.New(t)
	site.Use(e)
	if r := e.Run("get", testkit.PostReflect); r.Code != 1 || !strings.Contains(r.Stdout, "VideoObject") || strings.Contains(r.Stdout, "other-detail") {
		t.Fatalf("exit %d, stdout %s", r.Code, r.Stdout)
	}
}

func TestGetFailsWhenTheMarkdownPageChangedShape(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	site.Handle("/"+testkit.PostReflect+".md", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/markdown")
		io.WriteString(w, "<html>Just a moment...</html>")
	})
	e := testkit.New(t)
	site.Use(e)
	if r := e.Run("get", testkit.PostReflect); r.Code != 1 || !strings.Contains(r.Stdout, "the site may have changed") {
		t.Fatalf("exit %d, stdout %s", r.Code, r.Stdout)
	}
}

// A post's downloaded video, given by its path in the post's folder, is the
// post: no second, local-file folder, and the post's credit stays.
func TestAPostsVideoPathResolvesToThePost(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)
	got := testkit.JSON[fetchOut](e, "fetch", testkit.PostReflect)
	type scenesOut struct {
		Key struct {
			Kind string `json:"kind"`
			ID   string `json:"id"`
		} `json:"key"`
		URL *string `json:"url"`
	}
	s := testkit.JSON[scenesOut](e, "scenes", got.Path)
	if s.Key.ID != testkit.PostReflect || s.Key.Kind != "gallery-item" || s.URL == nil {
		t.Errorf("scenes on the post's video path: key %+v, url %v; want the post %s", s.Key, s.URL, testkit.PostReflect)
	}
	entries, err := os.ReadDir(e.Work)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range entries {
		if d.IsDir() && d.Name() != testkit.PostReflect {
			t.Errorf("a second film folder %q in the work folder", d.Name())
		}
	}
}
