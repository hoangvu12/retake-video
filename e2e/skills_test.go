package e2e

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// skillsDir is the repo's skills folder, the one `npx skills add` installs.
func skillsDir(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Join(filepath.Dir(file), "..", "skills")
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

// creditURL is the one place "mcp" may appear: the link to posts.design's
// repository in each adapted skill's credit line.
var creditURL = regexp.MustCompile(`https://github\.com/posts-design/mcp\S*`)

// forbidden are things no skill may mention: posts.design's MCP server and
// its tools, its credits, Pro plan, playbooks and API keys, and asking the
// person to paste their cookie into the chat (retake-video login --cookie
// reads the clipboard instead).
var forbidden = []struct{ what, re string }{
	{"an MCP server", `(?i)\bmcp\b`},
	{"a posts.design MCP tool", `(?i)\b(get_my_access|search_references|get_reference|get_video_breakdown|get_video_scenes|get_scene_frames|get_scene_clip|list_playbooks|get_playbook)\b`},
	// "Credit the original post" (attribution) is required wording; only
	// posts.design's paid credits are forbidden.
	{"credits", `(?i)\bcredits\b|\b(one|a|per|free|spends?|spending|costs?|uses?)\s+credit\b`},
	{"the Pro plan", `\bPro\b`},
	{"playbooks", `(?i)playbook`},
	{"an API key", `(?i)\bapi[ _-]?keys?\b`},
	{"pasting a cookie into the chat", `(?i)paste[^.\n]*cookie|cookie[^.\n]*paste`},
}

func TestSkillsMentionNoPostsDesignServiceCreditsPlaybooksOrKeys(t *testing.T) {
	root := skillsDir(t)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Base(path) == "LICENSE" {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		for i, line := range strings.Split(string(b), "\n") {
			line = creditURL.ReplaceAllString(line, "")
			for _, f := range forbidden {
				if m := regexp.MustCompile(f.re).FindString(line); m != "" {
					t.Errorf("skills/%s:%d mentions %s (%q): %s", filepath.ToSlash(rel), i+1, f.what, m, strings.TrimSpace(line))
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// `npx skills add` finds a skill by its folder's SKILL.md, whose frontmatter
// names it (the folder's name) and says when to use it.
func TestEveryOneOfTheFourSkillsHasFrontmatterNamingItsFolder(t *testing.T) {
	root := skillsDir(t)
	for _, name := range []string{"breakdown", "remake", "rebuild", "launch-video-direction"} {
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join(root, name, "SKILL.md"))
			if err != nil {
				t.Fatal(err)
			}
			s := string(b)
			if !strings.HasPrefix(s, "---\nname: "+name+"\n") {
				t.Fatalf("SKILL.md should open with frontmatter naming %q", name)
			}
			front, _, ok := strings.Cut(strings.TrimPrefix(s, "---\n"), "\n---\n")
			if !ok {
				t.Fatal("SKILL.md's frontmatter is not closed with ---")
			}
			if !regexp.MustCompile(`(?m)^description: \S`).MatchString(front) {
				t.Error("SKILL.md's frontmatter has no description")
			}
		})
	}
}

// The adapted skills keep posts.design's MIT notice and credit them.
func TestAdaptedSkillsCarryPostsDesignsMITNoticeAndCredit(t *testing.T) {
	root := skillsDir(t)
	for _, name := range []string{"remake", "rebuild", "launch-video-direction"} {
		t.Run(name, func(t *testing.T) {
			skill, err := os.ReadFile(filepath.Join(root, name, "SKILL.md"))
			if err != nil {
				t.Fatal(err)
			}
			s := string(skill)
			if !strings.HasPrefix(s, "---\nname: "+name+"\n") {
				t.Errorf("SKILL.md should open with frontmatter naming %q", name)
			}
			credit := "Adapted from posts.design's " + name + " skill (https://github.com/posts-design/mcp/tree/main/skills/" + name + "), MIT License, Copyright (c) 2026 posts.design."
			if !strings.Contains(s, credit) {
				t.Errorf("SKILL.md lacks the credit line %q", credit)
			}
			lic, err := os.ReadFile(filepath.Join(root, name, "LICENSE"))
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"MIT License", "Copyright (c) 2026 posts.design", "Permission is hereby granted, free of charge", `THE SOFTWARE IS PROVIDED "AS IS"`} {
				if !strings.Contains(string(lic), want) {
					t.Errorf("LICENSE lacks %q", want)
				}
			}
		})
	}
}
