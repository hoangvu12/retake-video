// Package pd is the posts.design website client: a post's public Markdown
// page, its video links and the video download. It uses the public website
// only (no MCP, no key). The site's endpoints are observed, not documented, so
// every reader checks the shape it relies on and fails with a clear message
// rather than returning wrong data.
package pd

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

// DefaultBase is the real site.
const DefaultBase = "https://posts.design"

// userAgent is deliberately plain and generic.
const userAgent = "Mozilla/5.0 (compatible; generic-client/1.0)"

// Client talks to one posts.design base address.
type Client struct {
	base *url.URL
	http *http.Client
	// cookie is the whole Cookie request header of a login, sent on list
	// requests; "" when signed out. It never goes into an error message.
	cookie string
}

// New returns a client for base, e.g. DefaultBase or a test server's URL.
func New(base string) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("posts.design address %q is not an http(s) URL", base)
	}
	return &Client{base: u, http: &http.Client{Timeout: 10 * time.Minute}}, nil
}

// Base is the site address the client uses, without a trailing slash.
func (c *Client) Base() string { return c.base.String() }

var slugRE = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// IsSlug reports whether s has the shape of a posts.design post slug.
func IsSlug(s string) bool { return slugRE.MatchString(s) }

// Slug returns the post slug in arg, which is a slug or a post link
// (https://posts.design/<slug>, its .md page, or the same on the client's
// base address). ok is false when arg is neither.
func (c *Client) Slug(arg string) (slug string, ok bool) {
	if IsSlug(arg) {
		return arg, true
	}
	s := arg
	if l := strings.ToLower(s); strings.HasPrefix(l, "posts.design/") || strings.HasPrefix(l, "www.posts.design/") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || !c.isSite(u) {
		return "", false
	}
	p := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".md")
	if !IsSlug(p) {
		return "", false
	}
	return p, true
}

// isSite reports whether u points at posts.design or the client's base.
func (c *Client) isSite(u *url.URL) bool {
	h := strings.ToLower(u.Host)
	return h == "posts.design" || h == "www.posts.design" || h == strings.ToLower(c.base.Host)
}

// abs resolves a site link (root-relative, or absolute on posts.design) on
// the client's base address. Links to other sites are returned unchanged.
func (c *Client) abs(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return link
	}
	if u.Host != "" && !c.isSite(u) {
		return link
	}
	r := *c.base
	r.Path = c.base.Path + "/" + strings.TrimPrefix(u.Path, "/")
	r.RawQuery = u.RawQuery
	return r.String()
}

// statusError is a non-200 answer.
type statusError struct {
	url  string
	code int
}

func (e statusError) Error() string {
	return fmt.Sprintf("posts.design answered %d %s for %s", e.code, http.StatusText(e.code), e.url)
}

func (c *Client) get(u string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("requesting %s: %w", u, err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, statusError{u, resp.StatusCode}
	}
	return resp, nil
}

// page fetches a text page, refusing answers of another content type.
func (c *Client) page(u, ctype string) (string, error) {
	resp, err := c.get(u)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if got := resp.Header.Get("Content-Type"); !strings.HasPrefix(got, ctype) {
		return "", fmt.Errorf("posts.design sent %q for %s, expected %s; the site may have changed", got, u, ctype)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", u, err)
	}
	return string(b), nil
}

// Download saves the video at link to dst, through a temporary file so an
// interrupted download never leaves a partial dst behind.
func (c *Client) Download(link, dst string) error {
	u := c.abs(link)
	resp, err := c.get(u)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	tmp := dst + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = checkMP4(tmp, u)
	}
	if err == nil {
		err = os.Rename(tmp, dst)
	}
	if err != nil {
		os.Remove(tmp)
		return fmt.Errorf("downloading %s: %w", u, err)
	}
	return nil
}

// checkMP4 makes sure the file is an MP4 (an "ftyp" box first), not an
// error page served with status 200.
func checkMP4(path, u string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	head := make([]byte, 8)
	if _, err := io.ReadFull(f, head); err != nil || string(head[4:8]) != "ftyp" {
		return fmt.Errorf("the answer is not an MP4 video")
	}
	return nil
}
