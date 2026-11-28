package e2e

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type loginOut struct {
	LoggedIn bool   `json:"loggedIn"`
	Store    string `json:"store"`
}

// login stores cookie through `login --cookie --stdin` and requires success.
func login(t *testing.T, e *testkit.Env, cookie string) testkit.Result {
	t.Helper()
	r := e.RunInput(cookie+"\r\n", "login", "--cookie", "--stdin")
	if r.Code != 0 {
		t.Fatalf("login: exit %d\nstdout: %s\nstderr: %s", r.Code, r.Stdout, r.Stderr)
	}
	return r
}

func TestLoginStoresACookieThatUnlocksPageTwo(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)

	r := login(t, e, testkit.TestCookie)
	var out loginOut
	r.Decode(t, &out)
	if !out.LoggedIn || out.Store != "file" {
		t.Errorf("login result %+v, want logged in to the file store", out)
	}
	// The check asked for page 2 of a search, with page 1's revision.
	var deeper int
	for _, req := range site.Requests() {
		q := req.URL.Query()
		if req.URL.Path == testkit.SearchPath && q.Get("offset") != "0" {
			deeper++
			if q.Get("revision") == "" || req.Header.Get("Cookie") != testkit.TestCookie {
				t.Errorf("page 2 check sent revision %q and cookie %v", q.Get("revision"), req.Header.Get("Cookie") == testkit.TestCookie)
			}
		}
	}
	if deeper != 1 {
		t.Errorf("%d deeper search requests, want 1", deeper)
	}

	// The stored login is used: search --all pages past page 1.
	before := len(site.Requests())
	testkit.JSON[listOut](e, "search", "launch", "--all")
	if n := len(site.Requests()) - before; n < 2 {
		t.Errorf("search --all made %d requests after login, want more than 1", n)
	}
}

func TestLoginsAtOnceEachStoreAWholeLogin(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)
	results := make([]testkit.Result, 6)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = e.RunInput(testkit.TestCookie+"\r\n", "login", "--cookie", "--stdin")
		}()
	}
	wg.Wait()
	for i, r := range results {
		if r.Code != 0 {
			t.Errorf("login %d: exit %d\nstdout: %s\nstderr: %s", i, r.Code, r.Stdout, r.Stderr)
		}
	}
	left, _ := filepath.Glob(filepath.Join(e.ConfigDir, "*tmp*"))
	if len(left) > 0 {
		t.Errorf("temporary files left behind: %v", left)
	}
	before := len(site.Requests())
	testkit.JSON[listOut](e, "search", "launch", "--all")
	if n := len(site.Requests()) - before; n < 2 {
		t.Errorf("search --all made %d requests after the logins, want more than 1", n)
	}
}

func TestLoginRefusesACookieThePageTwoCheckRejects(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)

	r := e.RunInput(testkit.ExpiredCookie, "login", "--cookie", "--stdin")
	var out struct{ Error string }
	r.Decode(t, &out)
	if r.Code != 1 || !strings.Contains(out.Error, "not stored") {
		t.Fatalf("exit %d, error %q; want exit 1 saying it was not stored", r.Code, out.Error)
	}
	// Nothing was stored: lists stay signed out.
	before := len(site.Requests())
	l := testkit.JSON[listOut](e, "search", "launch", "--all")
	if n := len(site.Requests()) - before; n != 1 || l.Shown != 3 {
		t.Errorf("after a refused login, search --all made %d requests and showed %d", n, l.Shown)
	}
	for _, req := range site.Requests()[before:] {
		if req.Header.Get("Cookie") != "" {
			t.Errorf("a refused cookie was sent later")
		}
	}
}

func TestLoginRefusesAnEmptyClipboardOrNoCookieFlag(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)
	for _, c := range []struct {
		stdin string
		args  []string
	}{
		{"", []string{"login", "--cookie", "--stdin"}},
		{"just some words", []string{"login", "--cookie", "--stdin"}},
		{testkit.TestCookie, []string{"login"}},
		{testkit.TestCookie, []string{"login", "--cookie"}}, // the clipboard is off in tests
	} {
		if r := e.RunInput(c.stdin, c.args...); r.Code != 1 || !strings.Contains(r.Stdout, `"error"`) {
			t.Errorf("%q: exit %d, stdout %s", c.args, r.Code, r.Stdout)
		}
	}
	if n := len(site.Requests()); n != 0 {
		t.Errorf("%d requests, want none", n)
	}
}

type doctorLogin struct {
	Login *struct {
		Stored bool   `json:"stored"`
		Valid  *bool  `json:"valid"`
		Store  string `json:"store"`
	} `json:"login"`
	OK bool `json:"ok"`
}

func TestDoctorReportsWhetherALoginIsStoredAndValid(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)

	d := testkit.JSON[doctorLogin](e, "doctor")
	if d.Login == nil || d.Login.Stored || d.Login.Valid != nil || !d.OK {
		t.Errorf("no login: %+v, want stored false and no validity", d.Login)
	}
	if n := len(site.Requests()); n != 0 {
		t.Errorf("doctor without a login made %d requests", n)
	}

	login(t, e, testkit.TestCookie)
	d = testkit.JSON[doctorLogin](e, "doctor")
	if d.Login == nil || !d.Login.Stored || d.Login.Valid == nil || !*d.Login.Valid || d.Login.Store != "file" {
		t.Errorf("valid login: %+v", d.Login)
	}

	site.ExpireLogin()
	r := e.MustRun("doctor")
	r.Decode(t, &d)
	if d.Login == nil || !d.Login.Stored || d.Login.Valid == nil || *d.Login.Valid {
		t.Errorf("expired login: %+v, want stored but not valid", d.Login)
	}
	if !strings.Contains(r.Stderr, "login --cookie") {
		t.Errorf("stderr %q, want a pointer to login --cookie", r.Stderr)
	}
}

func TestLogoutRemovesTheStoredCookie(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)
	login(t, e, testkit.TestCookie)

	out := testkit.JSON[struct {
		LoggedOut bool `json:"loggedOut"`
		Removed   bool `json:"removed"`
	}](e, "logout")
	if !out.LoggedOut || !out.Removed {
		t.Errorf("logout %+v, want a removed login", out)
	}
	before := len(site.Requests())
	l := testkit.JSON[listOut](e, "search", "launch", "--all")
	if n := len(site.Requests()) - before; n != 1 || l.Shown != 3 || !strings.Contains(l.More, "login") {
		t.Errorf("after logout: %d requests, %d shown, more %q; want the signed-out first page", n, l.Shown, l.More)
	}
	// A second logout has nothing to remove and still succeeds.
	again := testkit.JSON[struct {
		Removed bool `json:"removed"`
	}](e, "logout")
	if again.Removed {
		t.Error("second logout says it removed something")
	}
}
