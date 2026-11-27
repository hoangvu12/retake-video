package pd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// The website's list endpoints.
const (
	searchPath  = "/api/post-search"
	galleryPath = "/api/gallery/v2"
)

// Colours are the gallery and search colour families.
var Colours = []string{"red", "orange", "yellow", "green", "lime", "mint", "teal", "turquoise", "blue", "purple", "lavender", "pink", "magenta"}

// Sorts are the search orders the site knows; relevance is its default.
var Sorts = []string{"relevance", "recent"}

// GalleryLists are the gallery lists that need no name, mapped to their site
// paths. category, subject and brand lists take a name instead (see
// GalleryPath).
var GalleryLists = map[string]string{
	"recent": "/", "top": "/top", "launches": "/launches", "trends": "/trends", "carousels": "/carousels",
	"explorations": "/explorations", "studios": "/studios", "in-house": "/in-house", "indie": "/indie",
}

// galleryNamed are the lists that take a name, mapped to their path prefix.
var galleryNamed = map[string]string{"category": "/categories/", "subject": "/subjects/", "brand": "/brands/"}

// ErrBadQuery is returned (wrapped) for a search or gallery request the site
// would refuse, before anything is sent.
var ErrBadQuery = errors.New("bad posts.design query")

func badQuery(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrBadQuery, fmt.Sprintf(format, a...))
}

// GalleryPath is the site path of a gallery list: one of GalleryLists with no
// name, or category, subject or brand with one (e.g. "brand", "reflectmoney"
// → /brands/reflectmoney).
func GalleryPath(list, name string) (string, error) {
	if p, ok := GalleryLists[list]; ok {
		if name != "" {
			return "", badQuery("the %s list takes no name", list)
		}
		return p, nil
	}
	pre, ok := galleryNamed[list]
	if !ok {
		names := []string{"category <id>", "subject <id>", "brand <slug>"}
		for l := range GalleryLists {
			names = append(names, l)
		}
		slices.Sort(names)
		return "", badQuery("unknown gallery list %q; use one of: %s", list, strings.Join(names, ", "))
	}
	if !IsSlug(name) {
		return "", badQuery("the %s list needs a name like %q, got %q", list, "launch", name)
	}
	return pre + name, nil
}

func checkColour(c string) error {
	if c != "" && !slices.Contains(Colours, c) {
		return badQuery("unknown colour %q; use one of: %s", c, strings.Join(Colours, ", "))
	}
	return nil
}

// Item is one post in a search or gallery list.
type Item struct {
	Slug              string   `json:"slug"`
	Title             string   `json:"title"`
	URL               string   `json:"url"`
	Brand             string   `json:"brand"`
	Author            Author   `json:"author"`
	SourcePublishedAt string   `json:"sourcePublishedAt"`
	PublishedAt       string   `json:"publishedAt"`
	Type              string   `json:"type"`
	Format            string   `json:"format"`
	Style             []string `json:"style,omitempty"`
	Tone              string   `json:"tone,omitempty"`
	DurationSeconds   *float64 `json:"durationSeconds"`
	// Video is null for posts without a video.
	Video *Video `json:"video"`
}

// Listing is a search or gallery list as the CLI prints it.
type Listing struct {
	Query  string `json:"query,omitempty"`
	Sort   string `json:"sort,omitempty"`
	Path   string `json:"path,omitempty"`
	Colour string `json:"colour,omitempty"`
	// Interpretation is posts.design's reading of the search words (which
	// became which filters, which were dropped), passed through as sent.
	Interpretation json.RawMessage `json:"interpretation,omitempty"`
	// ColourOptions is the gallery's colour list for this path, as sent.
	ColourOptions json.RawMessage `json:"colourOptions,omitempty"`
	Items         []Item          `json:"items"`
	// Shown is len(Items); Total is how many the site has for the query.
	Shown    int    `json:"shown"`
	Total    int    `json:"total"`
	Revision string `json:"revision,omitempty"`
	// More says why the list stops before Total, when it does.
	More string `json:"more,omitempty"`
}

// SearchQuery is a website search. The filters become search words: the site
// reads filters from the words (its brand, style and similar parameters are
// ignored), and says how it read them in the interpretation.
type SearchQuery struct {
	Words                                         []string
	Brand, Style, Colour, Tone, Category, Subject string
	Video                                         bool // add the word "video" and keep only posts with a video
	Sort                                          string
	// Limit is how many items to return: 0 for the first page, n to page
	// until n are kept, All for every page. Past page 1 needs a login.
	Limit int
}

// Q is the q parameter the query sends.
func (s SearchQuery) Q() string {
	words := append([]string(nil), s.Words...)
	for _, w := range []string{s.Brand, s.Style, s.Colour, s.Tone, s.Category, s.Subject} {
		if w = strings.TrimSpace(w); w != "" {
			words = append(words, w)
		}
	}
	if s.Video {
		words = append(words, "video")
	}
	return strings.Join(strings.Fields(strings.Join(words, " ")), " ")
}

// Search runs a website search.
func (c *Client) Search(s SearchQuery) (Listing, error) {
	q := s.Q()
	if q == "" {
		return Listing{}, badQuery("no search words")
	}
	if err := checkColour(s.Colour); err != nil {
		return Listing{}, err
	}
	if s.Sort != "" && !slices.Contains(Sorts, s.Sort) {
		return Listing{}, badQuery("unknown sort %q; use relevance or recent", s.Sort)
	}
	params := url.Values{"q": {q}}
	if s.Sort != "" {
		params.Set("sort", s.Sort)
	}
	l, err := c.collect(searchPath, params, s.Limit, videoOnly(s.Video))
	if err != nil {
		return Listing{}, err
	}
	l.Query, l.Sort = q, s.Sort
	return l, nil
}

// GalleryQuery is a gallery list: a site path (see GalleryPath) and an
// optional colour.
type GalleryQuery struct {
	Path   string
	Colour string
	Video  bool // keep only posts with a video
	Limit  int  // as in SearchQuery
}

// Gallery reads a gallery list. A colour on a brand is refused here, since the
// site answers it with 400.
func (c *Client) Gallery(g GalleryQuery) (Listing, error) {
	if !strings.HasPrefix(g.Path, "/") {
		return Listing{}, badQuery("gallery path %q does not start with /", g.Path)
	}
	if err := checkColour(g.Colour); err != nil {
		return Listing{}, err
	}
	if g.Colour != "" && strings.HasPrefix(g.Path, "/brands/") {
		return Listing{}, badQuery("posts.design has no colour filter on brand lists; drop the colour, or use it with the recent list or a subject")
	}
	params := url.Values{"path": {g.Path}}
	if g.Colour != "" {
		params.Set("colour", g.Colour)
	}
	l, err := c.collect(galleryPath, params, g.Limit, videoOnly(g.Video))
	if err != nil {
		return Listing{}, err
	}
	l.Path, l.Colour = g.Path, g.Colour
	return l, nil
}

// videoOnly keeps posts with a video when on; nil keeps everything.
func videoOnly(on bool) func(Item) bool {
	if !on {
		return nil
	}
	return func(it Item) bool { return it.Video != nil }
}

// All as a Limit asks for every item of a list.
const All = -1

// SetCookie makes the client send cookie, the whole Cookie request header of
// a posts.design login (see CleanCookie), on list requests.
func (c *Client) SetCookie(cookie string) { c.cookie = cookie }

// CleanCookie checks a cookie request header as copied from the browser
// (an optional "cookie:" prefix and surrounding space are dropped). Its
// errors never contain the cookie.
func CleanCookie(raw string) (string, error) {
	h := strings.TrimSpace(raw)
	if len(h) >= 7 && strings.EqualFold(h[:7], "cookie:") {
		h = strings.TrimSpace(h[7:])
	}
	if h == "" {
		return "", errors.New("no cookie header was given")
	}
	for _, r := range h {
		if r < 0x20 || r == 0x7f {
			return "", errors.New("the cookie header spans several lines or holds control characters; copy only the value of the cookie request header")
		}
	}
	if !strings.Contains(h, "=") {
		return "", errors.New("that is not a cookie header (no name=value pairs); copy the value of the cookie request header from DevTools")
	}
	return h, nil
}

// ErrLoginRefused is returned by CheckLogin when posts.design refuses the
// cookie past page 1.
var ErrLoginRefused = errors.New("posts.design refused the login on page 2 of a search")

// CheckLogin asks for page 2 of a search with the client's cookie: nil means
// the login works.
func (c *Client) CheckLogin() error {
	params := url.Values{"q": {"video"}}
	first, err := c.listPage(searchPath, params, 0, "")
	if err != nil {
		return err
	}
	if len(first.Items) == 0 || *first.Total <= len(first.Items) {
		return errors.New("could not check the login: the check search has no page 2")
	}
	_, err = c.listPage(searchPath, params, len(first.Items), first.Revision)
	if code := statusOf(err); code == http.StatusUnauthorized || code == http.StatusForbidden {
		return ErrLoginRefused
	}
	return err
}

// statusOf is the HTTP status of a list endpoint's error, or 0.
func statusOf(err error) int {
	var ae apiError
	if errors.As(err, &ae) {
		return ae.code
	}
	return 0
}

// collect reads a list endpoint: page 1, then, with a login and a limit
// (All, or n items kept), later pages. A 409 (the list changed under the
// page-1 revision) restarts from page 1 once.
func (c *Client) collect(endpoint string, params url.Values, limit int, keep func(Item) bool) (Listing, error) {
	l, err := c.collectOnce(endpoint, params, limit, keep)
	if statusOf(err) == http.StatusConflict {
		l, err = c.collectOnce(endpoint, params, limit, keep)
		if statusOf(err) == http.StatusConflict {
			return Listing{}, fmt.Errorf("posts.design's list changed twice while paging (409 stale revision); try again: %w", err)
		}
	}
	return l, err
}

// collectOnce reads page 1 at offset 0, then each later page at the offset
// of the items received so far (page sizes vary, so the step is never
// assumed), carrying page 1's revision, until the total, an empty page or
// the limit. keep, when not nil, picks the items to return.
//
// Signed out, posts.design answers 403 past page 1, so only page 1 is asked
// for, and More says how many more need a login. With a login, a 403 past
// page 1 means it expired: the first page comes back with More saying to log
// in again.
func (c *Client) collectOnce(endpoint string, params url.Values, limit int, keep func(Item) bool) (Listing, error) {
	first, err := c.listPage(endpoint, params, 0, "")
	if err != nil {
		return Listing{}, err
	}
	l := Listing{
		Interpretation: first.Interpretation,
		ColourOptions:  first.ColourOptions,
		Total:          *first.Total,
		Revision:       first.Revision,
		Items:          []Item{},
	}
	fetched := 0
	add := func(p listPage) error {
		for _, raw := range p.Items {
			it, err := c.item(raw)
			if err != nil {
				return fmt.Errorf("reading %s: %w; the site may have changed", endpoint, err)
			}
			if keep == nil || keep(it) {
				l.Items = append(l.Items, it)
			}
		}
		fetched += len(p.Items)
		return nil
	}
	if err := add(first); err != nil {
		return Listing{}, err
	}
	firstItems, firstFetched := len(l.Items), fetched
	wantMore := func() bool {
		return fetched < l.Total && (limit == All || len(l.Items) < limit)
	}

	switch {
	case fetched >= l.Total || fetched == 0:
	case c.cookie == "":
		l.More = fmt.Sprintf("signed out, posts.design shows the first page only: %d of %d fetched, the other %d need a login (retake-video login --cookie)", fetched, l.Total, l.Total-fetched)
	case limit == 0:
		l.More = fmt.Sprintf("first page only: %d of %d fetched; add --all or --limit <n> for more", fetched, l.Total)
	default:
		for wantMore() {
			p, err := c.listPage(endpoint, params, fetched, l.Revision)
			if code := statusOf(err); code == http.StatusUnauthorized || code == http.StatusForbidden {
				l.Items, fetched = l.Items[:firstItems], firstFetched
				l.More = fmt.Sprintf("posts.design refused the stored login past page 1 (it may have expired), so this is the first page only: %d of %d fetched; run retake-video login --cookie again", fetched, l.Total)
				break
			}
			if err != nil {
				return Listing{}, err
			}
			if len(p.Items) == 0 {
				l.More = fmt.Sprintf("posts.design ended the list early: %d of %d fetched", fetched, l.Total)
				break
			}
			if err := add(p); err != nil {
				return Listing{}, err
			}
		}
		if l.More == "" && limit > 0 && len(l.Items) >= limit && fetched < l.Total {
			l.More = fmt.Sprintf("stopped at --limit %d: %d of %d fetched", limit, fetched, l.Total)
		}
	}
	if limit > 0 && len(l.Items) > limit {
		l.Items = l.Items[:limit]
	}
	l.Shown = len(l.Items)
	return l, nil
}

// listPage is one answer of a list endpoint.
type listPage struct {
	OK             *bool           `json:"ok"`
	Items          []rawItem       `json:"items"`
	Total          *int            `json:"total"`
	Revision       string          `json:"revision"`
	Interpretation json.RawMessage `json:"interpretation"`
	ColourOptions  json.RawMessage `json:"colourOptions"`
}

// apiError is a list endpoint's non-200 answer, with the site's message.
type apiError struct {
	url     string
	code    int
	message string
}

func (e apiError) Error() string {
	msg := fmt.Sprintf("posts.design answered %d %s for %s", e.code, http.StatusText(e.code), e.url)
	if e.message != "" {
		msg += ": " + e.message
	}
	return msg
}

// listPage asks endpoint for the page at offset; revision is "" on page 1.
func (c *Client) listPage(endpoint string, params url.Values, offset int, revision string) (listPage, error) {
	q := url.Values{}
	for k, v := range params {
		q[k] = v
	}
	q.Set("offset", strconv.Itoa(offset))
	if revision != "" {
		q.Set("revision", revision)
	}
	u := c.abs(endpoint + "?" + q.Encode())

	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return listPage{}, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	if c.cookie != "" {
		req.Header.Set("Cookie", c.cookie)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return listPage{}, fmt.Errorf("requesting %s: %w", u, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return listPage{}, fmt.Errorf("reading %s: %w", u, err)
	}
	if resp.StatusCode != http.StatusOK {
		var body struct {
			Error string `json:"error"`
		}
		json.Unmarshal(b, &body)
		return listPage{}, apiError{u, resp.StatusCode, body.Error}
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		return listPage{}, fmt.Errorf("posts.design sent %q for %s, expected JSON; the site may have changed", ct, u)
	}
	var p listPage
	if err := json.Unmarshal(b, &p); err != nil {
		return listPage{}, fmt.Errorf("reading %s: %w; the site may have changed", u, err)
	}
	if p.Items == nil || p.Total == nil || (p.OK != nil && !*p.OK) {
		return listPage{}, fmt.Errorf("reading %s: no items or total in the answer; the site may have changed", u)
	}
	return p, nil
}

// rawItem is the part of a list item the CLI reads.
type rawItem struct {
	Slug              string   `json:"slug"`
	Title             string   `json:"title"`
	BrandName         string   `json:"brandName"`
	AuthorName        string   `json:"authorName"`
	AuthorHandle      string   `json:"authorHandle"`
	SourcePublishedAt string   `json:"sourcePublishedAt"`
	PublishedAt       string   `json:"publishedAt"`
	Type              string   `json:"type"`
	Format            string   `json:"format"`
	VisualStyle       []string `json:"visualStyle"`
	ColorMode         string   `json:"colorMode"`
	Duration          *float64 `json:"videoDurationSeconds"`
	Identity          struct {
		PrimaryBrand *struct {
			Name string `json:"name"`
		} `json:"primaryBrand"`
		Source *struct {
			URL string `json:"url"`
		} `json:"source"`
	} `json:"identity"`
	Media *struct {
		Type      string `json:"type"`
		Src       string `json:"src"`
		DetailSrc string `json:"detailSrc"`
	} `json:"media"`
}

func (c *Client) item(r rawItem) (Item, error) {
	if !IsSlug(r.Slug) {
		return Item{}, fmt.Errorf("an item has slug %q", r.Slug)
	}
	it := Item{
		Slug: r.Slug, Title: r.Title, URL: c.abs("/" + r.Slug), Brand: r.BrandName,
		Author:            Author{Name: r.AuthorName, Handle: r.AuthorHandle},
		SourcePublishedAt: r.SourcePublishedAt, PublishedAt: r.PublishedAt,
		Type: r.Type, Format: r.Format, Style: r.VisualStyle, Tone: r.ColorMode,
	}
	if it.Brand == "" && r.Identity.PrimaryBrand != nil {
		it.Brand = r.Identity.PrimaryBrand.Name
	}
	if r.Identity.Source != nil {
		it.Author.URL = r.Identity.Source.URL
	}
	if m := r.Media; m != nil && m.Type == "video" && m.DetailSrc != "" {
		it.Video = &Video{URL: c.abs(m.DetailSrc), Role: "analysis"}
		if m.Src != "" {
			it.Video.FeedURL = c.abs(m.Src)
		}
		it.DurationSeconds = r.Duration
	}
	return it, nil
}
