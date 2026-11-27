package store

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/hoangvu12/retake-video/internal/pd"
)

// A posts.design film's folder holds, besides film.json:
//
//	video.mp4   the post's detail (analysis) video, downloaded once
//	post.json   the post as `get` prints it (pd.Post): title, caption, brand,
//	            author, dates, url, sourceUrl and video links, for crediting
//	            the post in later reports
const (
	PostVideoFile = "video.mp4"
	PostFile      = "post.json"
)

// KindPost is a film taken from a posts.design post (their key kind).
const KindPost = "gallery-item"

// postFilm opens the film of a posts.design post, downloading its video and
// saving the post the first time. Once both files exist, nothing is fetched.
func postFilm(client *pd.Client, work, slug string) (Film, error) {
	dir := filepath.Join(work, slug)
	f := Film{ID: slug, Kind: KindPost, Dir: dir, Video: filepath.Join(dir, PostVideoFile)}
	var p pd.Post
	_, videoErr := os.Stat(f.Video)
	postErr := ReadJSON(f.Path(PostFile), &p)
	if videoErr != nil || postErr != nil {
		var err error
		if p, err = client.Post(slug); err != nil {
			return Film{}, err
		}
		if p.Video == nil {
			return Film{}, fmt.Errorf("posts.design post %q has no video (media: %s)", slug, p.Media)
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return Film{}, err
		}
		if videoErr != nil {
			if err := client.Download(p.Video.URL, f.Video); err != nil {
				return Film{}, err
			}
			f.Downloaded = true
		}
		if err := WriteJSON(f.Path(PostFile), p); err != nil {
			return Film{}, err
		}
	}
	f.Title, f.URL, f.SourceURL = p.Title, p.URL, p.SourceURL
	return f, nil
}

// Post reads the posts.design post saved with a film, if it has one.
func (f Film) Post() (pd.Post, bool) {
	var p pd.Post
	if f.Kind != KindPost || ReadJSON(f.Path(PostFile), &p) != nil {
		return pd.Post{}, false
	}
	return p, true
}
