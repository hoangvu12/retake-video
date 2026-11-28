# retake-video

Break down launch films the way [posts.design](https://posts.design) does, on your own machine, for free.

retake-video is a Go command-line tool plus four agent skills. The CLI handles everything that can be measured or checked. It finds a film's scenes (hard cuts and transitions), picks about one sharp frame a second, lists the stretches no frame covers, cuts stills and silent clips of any scene, measures the sound and the colour palette, and checks a breakdown against posts.design's rules. Your coding agent does the looking. It reads the frames the CLI picked and writes the breakdown in posts.design's format: the hook, the timed beats, the type, the colour, the end card and what to borrow. `validate` rejects the breakdown until every claim cites a frame the agent was shown, every beat's frames sit inside the beat, and the beats cover the whole film.

It works on any film: a file on your disk, or a posts.design post. To find references it uses posts.design's public website, so it needs no MCP server, no key and no credits.

## Install

retake-video runs on Windows. You need [Go](https://go.dev/dl/) and FFmpeg (which includes ffprobe).

```powershell
go install github.com/hoangvu12/retake-video@latest
winget install --id Gyan.FFmpeg -e
```

`go install` puts `retake-video.exe` in `%USERPROFILE%\go\bin` (or `%GOBIN%`). Make sure that folder is on your `PATH`.

Install the skills for your agents (Claude Code, Cursor, Codex and others):

```powershell
npx skills add hoangvu12/retake-video
```

To install just one skill, add `--skill breakdown` (or `remake`, `rebuild`, `launch-video-direction`).

| Skill | What it does |
|---|---|
| `breakdown` | Walks the agent through the whole loop. It runs `breakdown`, fetches closer stills with `frames` (every scene of a film under a minute; for a longer film, each unseen or changing stretch plus the first and last scenes), reads the frames, measures sizes, positions, element colours and small text with `look`, writes the breakdown, lists its claims with `claims` and has a blind checker (a helper on the same model that sees only the claims and their stills) confirm every claim and name any legible text left unquoted (after fixes, only the claims `claims --changed` lists, each list marked with `claims --sent` once handed over), runs `validate` until it passes and acts on its warnings, then runs `report`. Films longer than 60 seconds, or with more than 60 stills to read, are split across helper agents running the same model. An optional `--review` pass reopens each cited frame to check the claim against it. |
| `remake` | Rebuilds a reference film shot by shot with your brand's words, logo, colours and fonts, using retake-video's breakdown, scenes, frames and clips. It renders with [HyperFrames](https://github.com/heygen-com/hyperframes). |
| `rebuild` | Turns your own local video into an editable HyperFrames project, so you can change its words, colours and size. |
| `launch-video-direction` | Plans a launch film as a timed beat plan, based on references found with `search` and broken down with `breakdown`. |

`remake` and `rebuild` also need Node.js 22 or later. HyperFrames runs through `npx` and downloads a headless Chrome the first time it renders. `retake-video doctor` checks all of this.

## First steps

```powershell
retake-video doctor                                   # check ffmpeg, ffprobe, the work folder and the login
retake-video scenes "C:\films\launch.mp4"             # a local film's scenes
retake-video search "product launch" --video          # find references on posts.design
retake-video get <posts.design link or slug>          # a post's caption, credits and links
retake-video breakdown <posts.design link or slug>    # prepare the film for a breakdown
```

You'll usually skip running these by hand and ask your agent instead, for example "break down this film" or "remake this film for my product". The skills tell it which commands to run.

## Films

Every command that works on a video takes a **film**, which is either:

- **A local file path.** The file is analysed where it is and is never copied or changed.
- **A posts.design post link or slug.** The CLI downloads the post's sharp video (the 1080p copy with sound) into the film's folder once, along with the post's attribution. Later runs reuse that copy.

## Output contract

- **stdout** carries JSON only: one document per run.
- **stderr** carries notes for humans: progress, what was cached, what to do next.
- **Exit code** is `0` on success and `1` on failure. On failure stdout is `{"error": "..."}` and stderr explains the problem. A usage mistake also prints the command's usage line.

Running `retake-video` with no arguments lists the commands.

## Commands

### `retake-video doctor`

Checks ffmpeg and ffprobe (printing the exact install command for anything missing), the work folder and the posts.design login. For `remake` and `rebuild` it also checks Node.js 22 and HyperFrames. It exits 1 when a required program is missing. A missing or expired login only produces a note, because searches still work without one.

### `retake-video config [work <path>]`

Prints the config file, the work folder, and where the work folder setting comes from (`config` or `default`). `config work <path>` sets the work folder. See [The work folder](#the-work-folder).

### `retake-video scenes <film>`

Lists the film's scenes, in the same shape as posts.design's `get_video_scenes`. Each scene has `index` (starting at 1), `start`, `end`, `seconds`, `opensWith` (`start`, `cut` or `transition`), `transition` (null for the first scene, else `{kind, from, to, confidence, evidence}`: `kind` is judged by evidence and is `cut` (one frame to the next, also inside a camera move), `dissolve` (through a plain ground), `crossfade` (a double image), `whip` (a move with strong motion blur), `push` (the picture grows), `pull` (it shrinks), `slide` (it moves one way without blur) or `change` (no kind well supported); `from`..`to` is the change from where it begins to where the new picture settles; `confidence` (0 to 1) says how well the measurements support the kind, under 0.6 being uncertain, and `evidence` what they show), `camera` (the camera's motion over the scene as stretches `{from, to, move, amount, factor, note}`, `move` being `hold`, `pan-left`, `pan-right`, `tilt-up`, `tilt-down`, `push-in`, `pull-out`, `drift`, `layer` (part of the frame moves while a large part holds; the note says which) or `unclear` (a fade, text typing on, graphics appearing, or nothing readable), `amount` how far in % of the frame, `factor` a push-in or pull-out's scale (2.2 grows the picture 2.2×, 0.75 shrinks it; the note also gives the fastest-growing part's when the subject grows faster than the frame); a hold means nothing moves or appears, and over a push, pull, slide, whip or scale change into the next scene, or the move a cut sits inside, the stretch makes the move the transition measured, with the same span and factor as its evidence, its note saying so; a move that keeps going past that span is a row of the same move, its note saying so) and `stills` (once the film has been prepared with `breakdown`, the frames sampled in that scene as `{time, url}`; empty before). Scenes begin at hard cuts and at transitions (whips, light streaks, morphs, push-ins that land on a new picture). Changes closer than 0.75 s are merged, and scenes shorter than 0.5 s are folded into the next, so a title popping on or a two-frame flash never becomes its own scene. The measurements are cached in the film's folder.

### `retake-video frames <film> <scene> [--from <seconds>] [--to <seconds>]`

Writes 960 px stills a quarter second apart across one scene, or only across `--from`..`--to` within it (both ends included), and prints `{scene, start, end, stills: [{seconds, path}]}` with full paths. Each still is the exact film frame its `seconds` names (the frame's own time, to the millisecond). Where a sampled frame already shows that frame, its path is given instead of writing a copy. These stills count as frames the agent has seen, so a breakdown may cite them. `--step <seconds>` sets the spacing and `--sheet` also tiles the stills into contact sheets (`sheets`, not citable).

`retake-video frames <film> --index` lists every still a draft may cite, sampled or fetched, once each in time order: `{stills: [{seconds, scene, path}]}`, one still a line.

### `retake-video look <film> <seconds> [--crop x,y,w,h] [--grid]`

Writes one full-resolution still of the film frame nearest `<seconds>` into the film's `look/` folder and prints `{seconds, path, width, height, crop, content, mean, dominant}`. `seconds` is that frame's exact time: cite it. `--crop` keeps only a box given in % of the frame (`x,y,w,h`, so `0,80,50,20` is the bottom-left strip), at the film's full resolution: use it to read small text. `--grid` draws a labelled line at every 10% of the frame. `content` is the box (`{x, y, w, h, clipped}`, in % of the frame) around everything that stands out from the dominant colour, so its `h` gives the cap height of a line of text alone in a crop; when the box runs into an edge of the crop that lies inside the frame (within 1 px), `clipped` is true, `w` and `h` are null and a `note` says which edges to widen the crop at; `mean` and `dominant` are hex colours of the still (or crop). The frame counts as seen, so a breakdown may cite it.

### `retake-video clip <film> <scene>`

Writes a silent MP4 of one scene and prints its path. Use it to study a move that stills can't show.

### `retake-video breakdown <film> [--full]`

Returns the film's direction breakdown, like posts.design's `get_video_breakdown`. The `state` field tells you which case you got:

- **`ready`:** a checked breakdown exists, and this is it: the contents of `breakdown.json` in the film's folder (see `validate`). If `draft.json` was changed after the last pass (or the film was sampled again), the checked file no longer stands: it is removed, a note says to run `validate` again, and you get `needs-writing`.
- **`needs-writing`:** no checked breakdown exists yet, so the command prepares one. It measures the film and picks about one sharp 960 px frame per second, placed at scene starts and visible changes and preferring settled moments over blur. Any stretch longer than 2 s with no frame is listed as `unseen`. The command then writes a task file containing the frame list, the measured summary opening, the unseen stretches, the measured arrivals (each moment text or a mark arrived on a held picture, per scene, with the box where it landed and a `look --crop` around it), the measured sound, the measured colour palette (up to 8 dominant colours as hex with their share of the picture, and up to 4 per scene; also in the output as `palette` and kept in the checked breakdown), the format and the rules. The output is a compact summary: the paths to the task file, `sampled.json` and the draft to write, the number of frames sampled, each scene with its transition and the number of frames in it, the unseen and changing stretches, the palette, the sound in brief, the end-card candidate (`endCard`: the last held picture that isn't plain, `{from, to, still, startSampled, scaleIn}`, starting where the picture stops changing, `scaleIn` (`{from, to, scale, by, fromBox, toBox}`, left out for none) being the picture growing, shrinking or moving into place just before it, measured on a plain ground by the box of what stands out from it (`by` `content`, the boxes `{x, y, w, h}` in % of the frame at both ends) and otherwise by the whole frame (`by` `frame`), or null when the last picture moves), and the next steps. The frame list itself is in the task file. `--full` prints everything instead (every frame with its full path, the scenes with their stills, the whole sound measurement). A stretch is `changing` when something arrived on screen (text typing on, things appearing one by one, a countdown) at more than one moment between two sampled frames, so a state between them was never sampled; look closer with `frames --from --to`. Each still is the exact frame its time names, and every scene change that is not a cut has a frame sampled inside it. The next steps list the `frames` runs one a line: every scene for a film under a minute (with `--sheet`); for a longer one, the first and last scenes and each unseen or changing stretch with `--from` and `--to`; dense `--step` runs before a scene change that cuts off changing text, and every frame of the last 0.5 s before each scene change. They end by pointing to `frames <film> --index`, one list of every citable still.

The agent writes only the judgement parts (`breakdown`, `acts` and its model name) into the draft. The CLI fills in every measured part.

### `retake-video validate <film>`

Checks the agent's draft (`draft.json` in the film's folder, written after `breakdown` prepared the film) against posts.design's rules, in code, and lists every problem at once. The draft fails when:

- an `at` time doesn't match a frame the agent was given (sampled, or fetched with `frames` or `look`), within 0.01 s
- a beat cites a frame outside its own time range
- beats leave a gap, overlap, or don't run from 0 to the film's end (within 0.05 s)
- the summary doesn't open with the measured line (length, aspect, scene count, change rate)
- there are fewer than 1 or more than 4 acts, or the acts don't cover the film
- a required field is missing, has the wrong type or is empty, a field isn't part of the format, a beat's `purpose` isn't one of `hook`, `claim`, `proof`, `feature`, `reveal`, `brand`, `cta`, or the draft includes a part the CLI fills in
- `endCard.present` is false while the film has an end-card candidate (the last held picture that isn't plain, held 1 s or more; `breakdown` names it), unless the description names the candidate's span and says it is not a sign-off

Each problem names its place as a path into the draft, for example:

```json
{
  "valid": false,
  "draft": "…\\work\\stampede\\draft.json",
  "errors": [
    { "path": "breakdown.beats[2].at[1]", "message": "4.120 is not a frame you were shown (nearest: 4.000, 4.250)" },
    { "path": "breakdown.beats[3].startSeconds", "message": "9.500 leaves a gap of 0.300 s after breakdown.beats[2], which ends at 9.200; start where it ends" }
  ],
  "error": "…\\draft.json has 2 problems:\n  breakdown.beats[2].at[1]: …",
  "next": ["Fix every problem in …\\draft.json, then run: retake-video validate stampede"]
}
```

A failing draft exits 1 (and removes any earlier checked breakdown). When the draft passes, it exits 0 with `{"valid": true, "draft", "checked", "errors": [], "next"}`, and writes `breakdown.json` in the film's folder: the draft completed with `key`, `title`, `url`, `sourceUrl`, `state: "ready"`, `video`, `frameImages` (one `{seconds, url}` per cited second, the url being the still's local path), `unseen`, `speechState: "pending"`, `method` (`rubric: "video-direction-v1-r2"`, `model`, `sampledFrames`, `createdAt`, `note`) and the measured `sound`. From then on `breakdown` returns it with `state: ready`, and `scenes` lists under each scene the checked beats that overlap it.

`validate` also lists `warnings`, which don't fail the draft: more beats than 2.5 per scene; a `typeTreatment` giving no size for a kind of text the film shows (title or headline; interface, chat or typed text; poster or card titles; wordmark), named in a sentence with its height; text left out (any sentence saying text, digits, labels or names were not quoted, read, given, claimed or listed, or parking it as left out or texture, unless the same entry calls it illegible, blurred or cut off on a `look` crop it cites); a size by eye ("fills the left half", "covers the left side") with no measured %; a measured arrival of text or a mark (listed in the task file with where it lands) inside a beat that cites no still from it to 0.5 s after it; a first beat over 3 s that something arrives in after its first 1.5 s; and a beat calling a scene change of uncertain kind (confidence under 0.6) by a kind of transition without saying it is uncertain or naming its time in `uncertainty`.

### `retake-video claims <film> [--changed | --sent]`

Writes `claims.md` in the film's folder from `draft.json`, for the blind re-check: one numbered claim per sentence of every judgement field (the summary after its measured opening, the structure, the hook, each beat's purpose, shot and on-screen text, the type treatment, colour and ground, the end card including `present`, the borrow ideas and the act titles), word for word, each followed by the full path of every still its `at` cites (sampled, fetched with `frames`, or written by `look`). Under a claim saying "between a and b s" it lists the stills at a and at b again, for the checker to say what each end shows, and after each beat's last on-screen text it asks the checker for the legible text the beat's stills show that no quote gives (`unquoted: …`). A closing "Measured, don't check" block lists the scene changes with their kinds. Prints `{claims, count, changed, unresolved, next}`, `unresolved` being the cited times no still on disk shows and `changed` the claims new, reworded or citing other stills since the list last sent to the checker. `--changed` also writes `claims-changed.md` with only those claims (and prints its path as `changedClaims`). `--sent` marks the list last written as given to the checker (the first `claims` run marks itself); until then each `--changed` run lists the same claims again, with any changed since. When nothing changed, `--changed` reports `changed: 0` and its next step is `validate`.

### `retake-video report <film>`

Turns the checked breakdown (`breakdown.json`) into readable Markdown, writes it to `report.md` in the film's folder, and prints `{"report": "<path to report.md>"}`.

The report covers the summary, the structure and acts, the hook, and each beat with its time range, shot, on-screen text and cited frames. It also covers type, colour and ground, the end card, ideas to borrow, uncertainty, the unseen stretches and speech ("Speech not yet transcribed"). Every cited frame appears inline as an image. Images are linked relative to the report (for example `sampled/0004.000.jpg`), so you can move or zip the whole folder.

The sound section is written in plain words, for example "a hit lands on the cut to scene 4 at 17.71 s" or "The mix is silent from 3.50 s to 4.50 s". It also gives the loudness, the hits and the tempo. A film with no audio stream gets the line "The film has no audio stream". For a posts.design film the report opens by crediting the brand, the author (with a link to their account), the original post and the posts.design page.

`report` exits 1 when the film has no checked breakdown, and tells you to run `breakdown`, write the draft, and run `validate`. It also exits 1 when the checked breakdown no longer stands, because the draft or the sampled frames are newer than it or the source changed. In that case it tells you to run `validate` again, as `breakdown` does.

### `retake-video fetch <posts.design link or slug>`

Downloads a post's sharp video into its film folder, once. You rarely need this, because every film command downloads on first use.

### `retake-video get <posts.design link or slug>`

Returns a post's caption, attribution (brand, author), dates, original source link and video links. It reads them from the post's free public Markdown page, and the video links from the JSON-LD `VideoObject` on its HTML page.

### `retake-video search <words> [--brand B] [--style S] [--colour C] [--tone T] [--category C] [--subject S] [--video] [--sort relevance|recent] [--all | --limit N]`

Searches posts.design. Each result has its slug, title, brand, author, dates, type, format, style, tone, length and video links. The options are turned into search words. The output passes through posts.design's `interpretation`, which shows which words became which filters and which were dropped. `--video` keeps only videos, and `--sort recent` puts the newest first.

### `retake-video gallery [recent|top|launches|trends|carousels|explorations|studios|in-house|indie | category <id> | subject <id> | brand <slug>] [--colour C] [--video] [--all | --limit N]`

Lists a posts.design gallery, the same way the website browses. The default list is `recent`. `--colour` takes one of red, orange, yellow, green, lime, mint, teal, turquoise, blue, purple, lavender, pink or magenta. It works with the home lists and subjects, but not with brands.

**Paging:** `search` and `gallery` return the first page without a login. With a login, `--limit N` pages on until N results and `--all` pages to the end. If the stored login is rejected, you get a one-line notice and the first page instead of a failure.

### `retake-video login --cookie [--stdin]`

Stores your posts.design login. See [Logging in to posts.design](#logging-in-to-posts-design).

### `retake-video logout`

Deletes the stored login.

## Logging in to posts.design

Searching and browsing work without a login, but only return the first page of results. A login lets them page to the end. It uses your browser's cookie, copied once:

1. Sign in to posts.design in your browser.
2. Open DevTools (F12) and go to the **Network** tab, then reload the page.
3. Click any request to `posts.design`. Under **Request Headers**, find `cookie` and copy its whole value.
4. Run `retake-video login --cookie` in your own terminal.

The CLI reads the cookie from your clipboard and checks that it opens page 2 of a search. If it does, the CLI stores it in Windows Credential Manager. A cookie that fails the check is not stored. The CLI never prints the cookie. `--stdin` reads it from standard input instead of the clipboard.

**Never paste the cookie into an agent's chat.** It is your posts.design session, and anything pasted into a chat may end up in logs. The skills never ask you for it. If an agent asks for it, refuse and run `login --cookie` yourself.

Run `retake-video logout` to delete the stored login. Signing out of posts.design in your browser also ends that session.

## The work folder

Every result goes under one work folder, with one sub-folder per film. A local film's folder is named after the file plus a short hash of its path. A posts.design film's folder is named after its slug. A film's folder holds:

- its measurements
- the sampled frames and any frames you asked for
- its clips
- the task file, the agent's draft and the checked breakdown
- the report
- for posts.design films, the downloaded video and the post's attribution

Delete a film's folder to start that film over, or delete the whole work folder to clear everything. When the source file changes, its cached measurements are thrown away automatically.

By default the work folder is `work\` at the root of the git repository you run the CLI in, or `work\` in the current folder when you're outside a repository. When the CLI creates the work folder it puts a `.gitignore` of `*` in it, so films and frames are never staged in that repository. A work folder that already existed is left as it is. To use one fixed folder everywhere:

```powershell
retake-video config work D:\retake-video-work
retake-video config            # shows the config file, the work folder and its source
```

The config file is `%AppData%\retake-video\config.json`. Setting `RETAKE_VIDEO_CONFIG_DIR` points the CLI at a different config folder.

## posts.design

retake-video is an independent project. It is not made by, affiliated with or endorsed by posts.design. It reads posts.design's **public website** (search, gallery and each post's public page) the way a browser does. It does not use posts.design's MCP server, API key, credits, Pro features or playbooks. The breakdown format and the `scenes`, `frames`, `clip` and `breakdown` command names follow posts.design's MCP video tools, so an agent that knows their tools knows these.

posts.design is a hand-picked gallery. The films in it belong to their brands and authors. Use retake-video within posts.design's terms:

- **Study and cite.** Use posts.design to study references, and always credit the original post (brand, author and link). `get`, `report` and the skills keep that attribution with every reference.
- **Download only for your own analysis.** A post's video is downloaded into your work folder so you can analyse it. Don't share it.
- **Don't reuse footage or logos.** Don't reuse any of a film's footage or a brand's logo in your own work. `remake` rebuilds a film's direction with *your* product, words and assets. The posts.design name and logo are not covered by any licence here either.
- **Don't mirror the library.** Don't republish posts.design's library or breakdowns as a collection of your own, and don't use the tool to get around their access limits. Paging past the first page needs your own signed-in login.
- **One request at a time.** The CLI makes its requests to posts.design one after another, never in parallel. Keep your scripts and agents that way too.

The website's endpoints were observed, not documented, and can change without notice. If they change, the CLI fails with a clear message rather than returning wrong data.

## Scope

- **Windows only.** v1 is built and tested on Windows. It reads the clipboard through PowerShell and stores the login in Windows Credential Manager. There are no macOS or Linux builds and no installers.
- **No speech.** Speech isn't transcribed. Every breakdown has `speechState: "pending"` and no `speech` or per-beat `spoken` fields. The agent must not quote speech or describe sound from frames.
- **Sound is measured, not described.** The extra `sound` section (not part of posts.design's format) comes from the mix, measured with ffmpeg. It covers loudness and true peak, the strongest hits, silences, an estimated tempo with a confidence, and how many scene changes land on a hit. A film with no audio gets a section that says so.
- **Only posts.design links.** X, YouTube and other link sources aren't supported. For those, download the file yourself and pass its path.

## Credits

- **[posts.design](https://posts.design)**: the gallery, the breakdown format and the rules this tool checks against. The `remake`, `rebuild` and `launch-video-direction` skills are adapted from [posts.design's MIT-licensed skills](https://github.com/posts-design/mcp/tree/main/skills). The scene detection starts from the hard-cut and soft-boundary method in their MIT-licensed [breakdown kit](https://github.com/posts-design/mcp/tree/main/breakdown). Both are MIT License, Copyright (c) 2026 posts.design. See [NOTICE](NOTICE).
- **[HyperFrames](https://github.com/heygen-com/hyperframes)** (Apache-2.0), which `remake` and `rebuild` use to build and render films. It runs through `npx` and is not bundled here.
- **[FFmpeg](https://ffmpeg.org)** does all the measuring and cutting. It is installed separately.

## License

[MIT](LICENSE). The adapted posts.design work keeps its own MIT notice, listed in [NOTICE](NOTICE).
