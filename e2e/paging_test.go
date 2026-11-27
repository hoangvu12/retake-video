package e2e

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

// signedIn is an Env logged in to the fake site with its test cookie.
func signedIn(t *testing.T) (*testkit.FakePostsDesign, *testkit.Env) {
	t.Helper()
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)
	login(t, e, testkit.TestCookie)
	return site, e
}

// listRequests are the requests to path since the first `since` requests.
func listRequests(site *testkit.FakePostsDesign, since int, path string) []*http.Request {
	var out []*http.Request
	for _, r := range site.Requests()[since:] {
		if r.URL.Path == path {
			out = append(out, r)
		}
	}
	return out
}

func offsets(reqs []*http.Request) []int {
	var out []int
	for _, r := range reqs {
		n, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		out = append(out, n)
	}
	return out
}

// wantSynthetic checks items[from:] are the fake's synthetic posts of kind
// in list order, starting at position from.
func wantSynthetic(t *testing.T, items []listItem, kind string, from int) {
	t.Helper()
	for i := from; i < len(items); i++ {
		if want := fmt.Sprintf("synthetic-%s-%04d", kind, i); items[i].Slug != want {
			t.Fatalf("item %d is %q, want %q", i, items[i].Slug, want)
		}
	}
}

func TestSignedInSearchAllReturnsEveryPageInOrder(t *testing.T) {
	site, e := signedIn(t)
	before := len(site.Requests())

	out := testkit.JSON[listOut](e, "search", "launch", "video", "--all")

	if out.Total != 560 || out.Shown != 560 || len(out.Items) != 560 || out.More != "" {
		t.Fatalf("total %d shown %d items %d more %q, want all 560", out.Total, out.Shown, len(out.Items), out.More)
	}
	if out.Items[0].Slug != testkit.PostReflect {
		t.Errorf("first item %q, want the recorded first page first", out.Items[0].Slug)
	}
	wantSynthetic(t, out.Items, "search", 3)
	// Offsets step by the items actually returned: 3 on page 1, then 48.
	reqs := listRequests(site, before, testkit.SearchPath)
	want := []int{0, 3, 51, 99, 147, 195, 243, 291, 339, 387, 435, 483, 531}
	if got := offsets(reqs); !slices.Equal(got, want) {
		t.Errorf("offsets %v, want %v", got, want)
	}
	for _, r := range reqs[1:] {
		if r.URL.Query().Get("revision") != out.Revision || out.Revision == "" {
			t.Errorf("offset %s sent revision %q, want page 1's %q", r.URL.Query().Get("offset"), r.URL.Query().Get("revision"), out.Revision)
		}
	}
}

func TestSignedInGalleryAllReturnsEveryPageInOrder(t *testing.T) {
	site, e := signedIn(t)
	before := len(site.Requests())

	out := testkit.JSON[listOut](e, "gallery", "--colour", "blue", "--all")

	if out.Total != 293 || out.Shown != 293 || out.More != "" {
		t.Fatalf("total %d shown %d more %q, want all 293", out.Total, out.Shown, out.More)
	}
	wantSynthetic(t, out.Items, "gallery", 3)
	reqs := listRequests(site, before, testkit.GalleryPath)
	if got, want := offsets(reqs), []int{0, 3, 39, 75, 111, 147, 183, 219, 255, 291}; !slices.Equal(got, want) {
		t.Errorf("offsets %v, want %v", got, want)
	}
	for _, r := range reqs {
		if q := r.URL.Query(); q.Get("colour") != "blue" || q.Get("path") != "/" {
			t.Errorf("a page dropped the filters: %v", q)
		}
	}
}

func TestSignedInLimitStopsPagingAtN(t *testing.T) {
	site, e := signedIn(t)
	before := len(site.Requests())

	out := testkit.JSON[listOut](e, "search", "launch", "--limit", "60")
	if out.Shown != 60 || len(out.Items) != 60 || out.Items[59].Slug != "synthetic-search-0059" {
		t.Fatalf("shown %d, want the first 60", out.Shown)
	}
	if got := offsets(listRequests(site, before, testkit.SearchPath)); !slices.Equal(got, []int{0, 3, 51}) {
		t.Errorf("offsets %v, want 0 3 51", got)
	}
	if !strings.Contains(out.More, "limit") {
		t.Errorf("more = %q, want it to say the limit stopped the list", out.More)
	}

	before = len(site.Requests())
	g := testkit.JSON[listOut](e, "gallery", "top", "--limit=2")
	if g.Shown != 2 || len(listRequests(site, before, testkit.GalleryPath)) != 1 {
		t.Errorf("gallery --limit 2: shown %d", g.Shown)
	}
}

func TestSignedInWithoutAllOrLimitReadsThePageOneOnly(t *testing.T) {
	site, e := signedIn(t)
	before := len(site.Requests())
	out := testkit.JSON[listOut](e, "search", "launch")
	if n := len(site.Requests()) - before; n != 1 || out.Shown != 3 || !strings.Contains(out.More, "--all") {
		t.Errorf("%d requests, shown %d, more %q; want page 1 and a pointer to --all", n, out.Shown, out.More)
	}
}

func TestListLimitOptionsAreChecked(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)
	for _, args := range [][]string{
		{"search", "launch", "--all", "--limit", "5"},
		{"search", "launch", "--limit", "0"},
		{"gallery", "--limit", "many"},
		{"gallery", "--all=yes"},
	} {
		if r := e.Run(args...); r.Code != 1 || !strings.Contains(r.Stdout, `"error"`) {
			t.Errorf("%q: exit %d, stdout %s", args, r.Code, r.Stdout)
		}
	}
	if n := len(site.Requests()); n != 0 {
		t.Errorf("%d requests, want none", n)
	}
}

func TestAStaleRevisionRestartsFromPageOneOnce(t *testing.T) {
	site, e := signedIn(t)
	site.ChangeRevisionAt(2) // the list changes while the search is on page 3
	before := len(site.Requests())

	out := testkit.JSON[listOut](e, "search", "launch", "--all")

	if out.Shown != 560 || out.More != "" {
		t.Fatalf("shown %d more %q, want all 560 after the restart", out.Shown, out.More)
	}
	wantSynthetic(t, out.Items, "search", 3)
	reqs := listRequests(site, before, testkit.SearchPath)
	got := offsets(reqs)
	if want := []int{0, 3, 51, 0, 3, 51}; len(got) < len(want) || !slices.Equal(got[:len(want)], want) {
		t.Errorf("offsets %v, want a restart from 0 after the 409 at 51", got)
	}
	for _, r := range reqs[4:] {
		if r.URL.Query().Get("revision") != out.Revision {
			t.Errorf("after the restart, offset %s sent revision %q, want the new %q", r.URL.Query().Get("offset"), r.URL.Query().Get("revision"), out.Revision)
		}
	}
}

func TestASecondStaleRevisionFails(t *testing.T) {
	site, e := signedIn(t)
	site.ChangeRevisionAt(1, 2)
	before := len(site.Requests())

	r := e.Run("gallery", "--all")
	var out struct{ Error string }
	r.Decode(t, &out)
	if r.Code != 1 || !strings.Contains(out.Error, "409") {
		t.Errorf("exit %d, error %q; want exit 1 naming the 409", r.Code, out.Error)
	}
	if got := offsets(listRequests(site, before, testkit.GalleryPath)); !slices.Equal(got, []int{0, 3, 0, 3}) {
		t.Errorf("offsets %v, want one restart only", got)
	}
}

func TestAnExpiredLoginGivesANoticeAndThePageOne(t *testing.T) {
	site, e := signedIn(t)
	site.ExpireLogin()

	for _, args := range [][]string{{"search", "launch", "--all"}, {"gallery", "--limit", "100"}} {
		r := e.Run(args...)
		if r.Code != 0 {
			t.Fatalf("%q: exit %d, want 0\n%s", args, r.Code, r.Stdout)
		}
		var out listOut
		r.Decode(t, &out)
		if out.Shown != 3 || len(out.Items) != 3 {
			t.Errorf("%q: shown %d, want the 3 of the first page", args, out.Shown)
		}
		lines := strings.Split(strings.TrimSpace(r.Stderr), "\n")
		if len(lines) != 1 || !strings.Contains(lines[0], "login --cookie") || !strings.Contains(lines[0], "expired") {
			t.Errorf("%q: stderr %q, want one line saying to log in again", args, r.Stderr)
		}
	}
}

func TestTheCookieNeverAppearsInOutput(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)
	secrets := []string{"SECRET", "retake-test", "retake-expired", "abc123"}

	var results []testkit.Result
	run := func(stdin string, args ...string) { results = append(results, e.RunInput(stdin, args...)) }
	run(testkit.ExpiredCookie, "login", "--cookie", "--stdin")
	run("line one SECRET=1\nline two", "login", "--cookie", "--stdin")
	run("SECRET-without-pairs", "login", "--cookie", "--stdin")
	run("Cookie: "+testkit.TestCookie, "login", "--cookie", "--stdin")
	run("", "search", "launch", "--all")
	run("", "doctor")
	site.ChangeRevisionAt(1, 2)
	run("", "gallery", "--all")
	site.ExpireLogin()
	run("", "search", "launch", "--all")
	run("", "doctor")
	run("", "logout")

	if r := results[3]; r.Code != 0 {
		t.Fatalf("login with a Cookie: prefix: exit %d\n%s", r.Code, r.Stdout)
	}
	for _, r := range results {
		for _, s := range secrets {
			if strings.Contains(r.Stdout, s) || strings.Contains(r.Stderr, s) {
				t.Errorf("%q printed the cookie (%q):\nstdout: %s\nstderr: %s", r.Args, s, r.Stdout, r.Stderr)
			}
		}
	}
}
