package pd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// Post is one posts.design post: what `get` prints and what is saved with a
// downloaded film so later reports can credit it.
type Post struct {
	Slug              string   `json:"slug"`
	Title             string   `json:"title"`
	URL               string   `json:"url"`
	MarkdownURL       string   `json:"markdownUrl"`
	SourceURL         string   `json:"sourceUrl"`
	Caption           string   `json:"caption"`
	Brand             string   `json:"brand"`
	Author            Author   `json:"author"`
	Kind              string   `json:"kind"`
	Media             string   `json:"media"`
	Categories        []string `json:"categories"`
	Subjects          []string `json:"subjects"`
	SourcePublishedAt string   `json:"sourcePublishedAt"`
	CapturedAt        string   `json:"capturedAt"`
	PublishedAt       string   `json:"publishedAt"`
	ImageURL          string   `json:"imageUrl,omitempty"`
	// Video is null for posts without a video.
	Video *Video `json:"video"`
}

// Author is the account that posted the original.
type Author struct {
	Name   string `json:"name"`
	Handle string `json:"handle"`
	URL    string `json:"url,omitempty"`
}

// Video holds a post's video links. URL is the sharp detail copy with sound
// (role "analysis"); FeedURL is the lighter feed copy.
type Video struct {
	URL     string `json:"url"`
	Role    string `json:"role"`
	FeedURL string `json:"feedUrl,omitempty"`
}

// ErrNotFound is returned (wrapped) for a slug posts.design doesn't know.
var ErrNotFound = errors.New("no such posts.design post")

// Post reads a post from its public Markdown page, and its video links from
// the JSON-LD of its HTML page.
func (c *Client) Post(slug string) (Post, error) {
	if !IsSlug(slug) {
		return Post{}, fmt.Errorf("%q is not a posts.design slug", slug)
	}
	mdURL := c.abs("/" + slug + ".md")
	md, err := c.page(mdURL, "text/markdown")
	var se statusError
	if errors.As(err, &se) && se.code == http.StatusNotFound {
		return Post{}, fmt.Errorf("%w %q (%s answered 404)", ErrNotFound, slug, mdURL)
	}
	if err != nil {
		return Post{}, err
	}
	p, err := c.parseMarkdown(slug, md)
	if err != nil {
		return Post{}, fmt.Errorf("reading %s: %w; the site may have changed", mdURL, err)
	}
	if p.Media != "video" {
		return p, nil
	}
	pageURL := c.abs("/" + slug)
	html, err := c.page(pageURL, "text/html")
	if err != nil {
		return Post{}, err
	}
	v, err := c.videoFromHTML(slug, html)
	if err != nil {
		return Post{}, fmt.Errorf("reading %s: %w; the site may have changed", pageURL, err)
	}
	p.Video = v
	return p, nil
}

var (
	mdLinkRE  = regexp.MustCompile(`\[([^\]]*)\]\(([^)\s]+)\)`)
	mdImageRE = regexp.MustCompile(`^!\[[^\]]*\]\(([^)\s]+)\)$`)
	escapeRE  = regexp.MustCompile("\\\\([!-/:-@\\[-`{-~])")
)

// unescape undoes Markdown backslash escapes ("live\." → "live.").
func unescape(s string) string { return escapeRE.ReplaceAllString(s, "$1") }

// parseMarkdown reads the post's .md page:
//
//	# <title>
//	[Reference page](…) · [Markdown](…) · [Original source](…)
//	<caption paragraphs>
//	- Kind: post
//	- <Key>: <value>…
//	![alt](<image>)
func (c *Client) parseMarkdown(slug, md string) (Post, error) {
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "# ") {
		return Post{}, errors.New("no '# title' first line")
	}
	p := Post{Slug: slug, Title: unescape(strings.TrimSpace(lines[0][2:])), Categories: []string{}, Subjects: []string{}}

	i := 1
	for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
		i++
	}
	if i == len(lines) || !strings.Contains(lines[i], "[Reference page](") {
		return Post{}, errors.New("no 'Reference page' links line after the title")
	}
	for _, m := range mdLinkRE.FindAllStringSubmatch(lines[i], -1) {
		switch m[1] {
		case "Reference page":
			p.URL = c.abs(m[2])
		case "Markdown":
			p.MarkdownURL = c.abs(m[2])
		case "Original source":
			p.SourceURL = m[2]
		}
	}
	if p.URL == "" || p.MarkdownURL == "" {
		return Post{}, errors.New("the links line lacks the reference page or Markdown link")
	}

	// The caption runs from the links line to the first "- Kind:" bullet.
	start := i + 1
	for i = start; i < len(lines) && !strings.HasPrefix(lines[i], "- Kind:"); i++ {
	}
	if i == len(lines) {
		return Post{}, errors.New("no '- Kind:' bullet")
	}
	p.Caption = unescape(strings.TrimSpace(strings.Join(lines[start:i], "\n")))

	for ; i < len(lines) && strings.HasPrefix(lines[i], "- "); i++ {
		key, val, ok := strings.Cut(lines[i][2:], ": ")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		switch key {
		case "Kind":
			p.Kind = unescape(val)
		case "Media":
			p.Media = unescape(val)
		case "Posting account":
			name, handle, found := strings.Cut(unescape(val), " · ")
			if !found && strings.HasPrefix(name, "@") {
				name, handle = "", name
			}
			p.Author.Name, p.Author.Handle = name, strings.TrimPrefix(handle, "@")
		case "Account":
			if m := mdLinkRE.FindStringSubmatch(val); m != nil {
				p.Author.URL = m[2]
			}
		case "Represented brand":
			p.Brand = unescape(val)
		case "Categories":
			p.Categories = list(val)
		case "Subjects":
			p.Subjects = list(val)
		case "Source published":
			p.SourcePublishedAt = unescape(val)
		case "Captured":
			p.CapturedAt = unescape(val)
		case "Added to posts.design":
			p.PublishedAt = unescape(val)
		}
	}
	for ; i < len(lines); i++ {
		if m := mdImageRE.FindStringSubmatch(strings.TrimSpace(lines[i])); m != nil {
			p.ImageURL = c.abs(m[1])
			break
		}
	}
	if p.Kind == "" || p.Media == "" {
		return Post{}, errors.New("the bullets lack Kind or Media")
	}
	return p, nil
}

func list(v string) []string {
	out := []string{}
	for _, s := range strings.Split(unescape(v), ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

var ldRE = regexp.MustCompile(`(?s)<script type="application/ld\+json"[^>]*>(.*?)</script>`)

// videoFromHTML takes the detail video from the JSON-LD VideoObject whose
// url is this post's page. The page also links other posts' videos (the
// related grid), so nothing else on the page is trusted.
func (c *Client) videoFromHTML(slug, html string) (*Video, error) {
	blocks := ldRE.FindAllStringSubmatch(html, -1)
	if len(blocks) == 0 {
		return nil, errors.New("no JSON-LD on the post page")
	}
	for _, b := range blocks {
		var obj struct {
			Type       any    `json:"@type"`
			URL        string `json:"url"`
			ContentURL string `json:"contentUrl"`
		}
		if json.Unmarshal([]byte(b[1]), &obj) != nil || obj.Type != "VideoObject" {
			continue
		}
		u, err := url.Parse(obj.URL)
		if err != nil || strings.Trim(u.Path, "/") != slug {
			continue
		}
		cu, err := url.Parse(obj.ContentURL)
		if err != nil || !strings.HasSuffix(cu.Path, ".mp4") {
			return nil, fmt.Errorf("the post's VideoObject has contentUrl %q, not an MP4 link", obj.ContentURL)
		}
		v := &Video{URL: c.abs(obj.ContentURL), Role: "analysis"}
		if strings.HasSuffix(cu.Path, "-detail.mp4") {
			v.FeedURL = strings.Replace(v.URL, "-detail.mp4", ".mp4", 1)
		}
		return v, nil
	}
	return nil, fmt.Errorf("no JSON-LD VideoObject for /%s on a post marked as video", slug)
}
