# retake-video v1

## Problem Statement

I study launch films from other brands so I can make my own, and posts.design is the best gallery of them. But their direction breakdowns (the hook, the timed beats, the type, the colour, the end card, what to borrow) and the scene, frame and clip tools that a remake needs sit behind their hosted MCP server: one free film, then Pro. Those tools also only work on films in their library, never on a film of my own. Their open-source skills (remake, rebuild, launch-video-direction) are free, but they depend on those closed server calls, so they don't run without Pro.

I want my coding agents (Claude Code on Opus 5.5 or Sonnet 5.5) to break down any launch film, local or from posts.design, to the same standard as posts.design's breakdowns. I want them to find references on posts.design for free, and to run the remake-style skills on top of that, all on my own Windows machine at no cost beyond my agent's usage.

## Solution

`retake-video`: a Go command-line tool plus four agent skills, installed with `npx skills add hoangvu12/retake-video`.

- The CLI does everything that can be measured and checked:
  - probes a film
  - finds its scenes (hard cuts and transitions)
  - picks about one sharp frame a second at the changes, as posts.design does
  - lists the stretches no frame covers
  - cuts stills and silent clips of any scene
  - measures the sound with ffmpeg
  - checks a breakdown against posts.design's own rules
- The agent does the vision work. It reads the frames the CLI picked and writes the breakdown in posts.design's exact format. The CLI's validator rejects it until every claim cites a frame the agent was shown, every beat's frames sit inside its time range, and the beats cover the whole film.
- For references, the CLI uses posts.design's public website, never the MCP, so no credits are spent:
  - search, with filters expressed as words (brand, style, colour, tone, video, category, subject), and gallery lists (top, launches, trends, explorations…) with a colour filter
  - a post's public Markdown page, and its HTML page for the video links
  - the post's sharp video file
- Without login it returns the first page. With a posts.design cookie that I copy from my browser once, it pages to the end.
- The skills tell agents how to drive it:
  - `breakdown` (new)
  - `remake`, `rebuild` and `launch-video-direction`, adapted from posts.design's MIT skills to call this CLI instead of their server

## User Stories

1. As an agent user, I want to install the skills with one `npx skills add` command, so that every agent on my machine can use them.
2. As an agent user, I want to install the CLI with one `go install`, so that I don't need Python, pip or a runtime.
3. As an agent user, I want a `doctor` command that checks ffmpeg, ffprobe, the work folder, the posts.design login and (for remake and rebuild) Node and HyperFrames, and prints the exact install command for anything missing, so that my agent can fix setup on its own.
4. As an agent user, I want every result written under one work folder inside the repo (gitignored), one sub-folder per film, so that I can manage, inspect and delete everything in one place.
5. As an agent user, I want to change the work folder with a `config` command, so that the installed CLI still finds it after I move things.
6. As an agent, I want every video command to accept either a local file path or a posts.design post link (or slug), so that I don't download anything by hand.
7. As an agent, I want a posts.design link resolved to the post's sharp video (the 1080p analysis copy with sound) and downloaded once into its film folder, so that the analysis uses the best copy and reruns don't download again.
8. As an agent, I want a local file analysed in place, never copied or modified, so that my own films stay where they are.
9. As an agent, I want `scenes` to print a scene list shaped like posts.design's get_video_scenes (index, start, end, seconds, how it opens, its stills), so that an agent that knows their tools knows mine.
10. As an agent, I want scenes that start at both hard cuts and transitions (whips, light streaks, morphs, push-ins that become a new picture), so that films that rarely cut still split where a viewer would say the scene changed.
11. As an agent, I want near-identical changes merged and flashes shorter than about half a second folded into a neighbour, so that a title popping on or a two-frame flash doesn't become its own scene.
12. As an agent, I want `frames <film> <scene>` to give me stills a quarter second apart across one scene, so that I can look closer at a moment the sampled frames miss.
13. As an agent, I want `clip <film> <scene>` to give me a silent MP4 of one scene, so that I can study a move that stills can't show.
14. As an agent, I want `breakdown <film>` to print the finished breakdown when a checked one already exists, so that it behaves like posts.design's get_video_breakdown.
15. As an agent, I want `breakdown <film>` to prepare the film when no checked breakdown exists, so that I know exactly what to write. Preparing means measuring it, picking the frames, writing a task file with the frame list, the measured summary line, the unseen stretches, the format and the rules, and telling me to write the breakdown and validate it.
16. As an agent, I want about one sharp frame per second (960 px wide), placed at scene starts and visible changes and preferring settled moments over mid-motion blur, so that I see the film the way posts.design's model sees it, at about the same token cost.
17. As an agent, I want every stretch of more than 2 seconds with no sampled frame listed as unseen, with the scenes it overlaps, so that nobody trusts a claim about a moment no one looked at.
18. As an agent, I want frames I request later with `frames` to count as seen frames that I may cite, so that looking closer lets me write about previously unseen moments.
19. As an agent, I want the breakdown in posts.design's exact fields, so that results compare field for field with theirs:
    - summary, structure (type, note), hook (on screen, why it holds)
    - beats (start, end, purpose, shot, on-screen text)
    - type treatment, colour and ground, end card (present, description)
    - borrow ideas, uncertainty
    - acts (1–4, titled)
    - frame images, speech state, unseen, method
    - frame-time citations (`at`) on every claim
20. As an agent, I want to write only the judgement parts (breakdown, acts, my model name), with the CLI filling in the measured parts (video facts, frame images, unseen stretches, speech state, method, sound), so that I can't get the facts wrong.
21. As an agent, I want `validate` to reject a breakdown that cites a frame I was never shown, so that every claim rests on a real frame.
22. As an agent, I want `validate` to reject a beat whose cited frames fall outside its own time range, so that claims sit in the right beat.
23. As an agent, I want `validate` to reject beats that leave gaps, overlap, or don't run from 0 to the film's end, so that the beats cover the whole film.
24. As an agent, I want `validate` to reject a summary whose measured opening (length, aspect, scene count, change rate) doesn't match the film, so that the headline facts are right.
25. As an agent, I want `validate` to reject acts outside 1–4, or acts that don't cover the film, so that acts match posts.design's rule.
26. As an agent, I want every `validate` error to say exactly what is wrong and where (which beat, which time, which field), so that I can fix it without guessing.
27. As an agent, I want `validate` to mark the breakdown as checked and complete it when it passes, so that `breakdown` returns it from then on.
28. As an agent user, I want `report <film>` to turn a checked breakdown into readable Markdown with the cited frames inline, so that I can read and share it.
29. As an agent user, I want `speechState` set to "pending" on every breakdown, so that nobody reads a missing speech section as silence.
30. As an agent user, I want an extra measured `sound` section, so that the breakdown says things like "a hit lands on the cut to the logo after 0.4 s of silence". It covers integrated loudness and true peak, the strongest hits with their times, silences, an estimated tempo with a confidence, and how many scene changes land on a hit.
31. As an agent user, I want a film without sound to get a sound section that says so plainly, so that nothing is invented.
32. As an agent, I want `search <words>` to call posts.design's website search and return each result's slug, title, brand, author, dates, type, format, style, tone, length and video links, so that I can pick references.
33. As an agent, I want `--brand`, `--style`, `--colour`, `--tone`, `--video`, `--category` and `--subject` options turned into search words, so that I can filter without knowing the word syntax.
34. As an agent, I want search to print posts.design's interpretation (which words became which filters, which were dropped), so that I know what was applied.
35. As an agent, I want `--sort recent`, so that I can find the newest references.
36. As an agent, I want gallery lists (recent, top by views, launches, trends, carousels, explorations, studios, in-house, indie, a category, a subject, a brand) with an optional colour filter, so that I can browse the way the website does.
37. As an agent, I want results filtered to videos when I ask for videos, so that I don't get stills I can't break down.
38. As an agent, I want `get <link or slug>` to return a post's caption, attribution, dates, original source link and video links from its free public pages (the Markdown page, and the HTML page's JSON-LD `VideoObject` for the video links), so that I can cite the reference without spending credits.
39. As an agent user, I want search and get to work with no login at all, returning the first page, so that the tool is useful from the first minute.
40. As an agent user, I want `login --cookie` to read posts.design's cookie header from my clipboard (copied from my browser's DevTools), check that it unlocks page 2, and store it in Windows Credential Manager, so that the cookie never passes through an agent's chat.
41. As an agent user, I want `logout` to delete the stored cookie, so that I can revoke access.
42. As an agent, I want search and gallery to page to the end when logged in, carrying the snapshot revision from page 1, so that I can go past the first 24 results.
43. As an agent, I want a clear one-line notice when the stored cookie is rejected (and first-page results instead of a failure), so that an expired login never breaks a run.
44. As an agent, I want every command to print JSON on stdout and human notes on stderr, with a non-zero exit code on failure, so that I can parse results reliably.
45. As an agent, I want posts.design attribution (brand, author, original post) kept with every reference and in every report, so that the work is credited as their terms ask.
46. As an agent, I want the `breakdown` skill to walk me through prepare, read frames, write, validate, fix and report, so that any capable agent produces a checked breakdown.
47. As an agent, I want the skill to tell me to split scenes across helper agents when a film runs over 60 seconds or has more than 60 sampled-plus-fetched stills to read (short films with many scenes stay with one agent), with the helpers on my own model, so that long films stay fast and a test of one model stays that model.
48. As an agent user, I want an optional `--review` pass in the skill, where the agent reopens each cited frame and checks each claim, so that wrong descriptions (which the validator can't catch) can be caught when I want the extra cost.
49. As an agent, I want the skill to forbid describing sound from frames and quoting speech, so that breakdowns stay honest.
50. As an agent user, I want the `remake` skill to rebuild a reference film shot by shot in my brand using retake-video's breakdown, scenes, frames and clips, so that remaking no longer needs posts.design Pro.
51. As an agent user, I want the `rebuild` skill to turn my own local video into an editable HyperFrames project using retake-video's measurements, so that I can edit its words, colours and size.
52. As an agent user, I want the `launch-video-direction` skill to plan a launch film from several references found with `search` and broken down with `breakdown`, without posts.design's closed playbooks, so that I get a timed beat plan for free.
53. As an agent user, I want the adapted skills to credit posts.design and keep their MIT notice, so that the reuse is honest and licensed.
54. As an agent user, I want the repo public under MIT with a README explaining install, commands and the posts.design relationship, so that I can share it later.
55. As the project owner, I want each of Opus 5.5 and Sonnet 5.5 to break down Stampede twice in fresh chats and be scored against posts.design's breakdown, so that I know the tool reaches their standard. Passing means:
    - scene changes within 0.5 s of theirs
    - the same five beats, each starting within 0.5 s
    - all five on-screen texts
    - type sizes within about 2% of frame height
    - the same end card and main borrow ideas
    - no claim the film contradicts
    - where we disagree with theirs, the film decides
56. As the project owner, I want two more films of different styles (a product UI demo, a typography-heavy launch) broken down by both models and judged by eye, so that the tool isn't tuned to one film.
57. As the project owner, I want each adapted skill run once per model after breakdown passes, so that the whole kit is known to work.

## Implementation Decisions

- **Language and platform:** Go, one executable, Windows only for v1. Only ffmpeg and ffprobe are needed at run time. HyperFrames (Apache-2.0, run with npx, needs Node 22 and a headless Chrome) is needed only by `remake` and `rebuild`.
- **Command names mirror posts.design's MCP video tools:** `breakdown`, `scenes`, `frames`, `clip`. Our own commands are `validate`, `report`, `fetch`, `search`, `get`, `login`, `logout`, `doctor`, `config`.
- **Modules:**
  - **media**: ffmpeg/ffprobe wrapper. Probe, raw frame decode, audio decode, loudness, stills, silent clips.
  - **analysis**:
    - Scene detection, starting from the hard-cut and soft-boundary method in posts.design's MIT breakdown kit and extended with motion-burst transitions, merging and flash folding.
    - Frame sampling.
    - Colour palette.
    - Sound measurement.
  - **store**: config file, work folder, film identity (posts.design slug, or file name plus a short hash for local files), film folder layout, JSON read/write.
  - **breakdown**: the format (types matching posts.design's breakdown fields plus our `sound`), `validate`, finalize and `report`.
  - **posts.design client**: website search, gallery, post Markdown and HTML pages, video download, paging with revision, cookie handling, expired-login detection. Its base address is configurable, which is how tests point it at a fake server.
  - **credentials**: Windows Credential Manager, with a user-only file as fallback.
- **Film folder:** probe facts, scenes, sampled frames, requested frames, clips, the task file, the agent's draft breakdown, the checked breakdown and the report all live in the film's folder. Reruns reuse measurements; a changed source invalidates them.
- **Scenes:** posts.design describes theirs as "measured changes (hard cuts and transitions) of this exact file, near-identical ones merged." Ours:
  - **Hard cuts:** a one-frame spike in frame-to-frame change across most of the frame (a localised overlay such as a title appearing doesn't count).
  - **Transitions:** a burst of motion, or a strong before/after difference, with the boundary placed where the new picture settles: where the change drops to the usual motion of the shot it lands on. Bursts with a picture held under about 0.5 s between them are one transition.
  - **Going blank:** the picture giving way to a plain frame (black, or one colour) held over about 0.5 s is a cut, however small the thing that went away.
  - Boundaries closer than about 0.75 s merge; scenes shorter than about 0.5 s fold into the next.
  - `opensWith` is `start`, `cut` or `transition`.
- **Frame sampling:**
  - Budget about 0.9 frames per second of film (bounded at both ends).
  - Always a frame at each scene start.
  - The rest placed where the picture differs most from the last picked frame, at the least-blurred frame within a quarter second, at least 0.4 s apart.
  - Frames are 960 px wide JPEGs.
  - Stretches over 2 s without a frame are recorded as unseen.
- **Validation rules (code, not model):**
  - Every `at` time matches a frame the agent was given.
  - Each beat's `at` times fall inside the beat.
  - Beats are contiguous and cover 0 to the film's end within a small tolerance.
  - The summary opens with the measured line.
  - Acts are 1–4 and cover the film.
  - Required fields are present.
  - Errors are listed all at once, each naming its place.
- **Who writes what:** the agent writes `breakdown`, `acts` and its model name. The CLI writes video facts, `frameImages`, `unseen`, `speechState` ("pending"), `method` (rubric id, sampled frame count, created time, model) and `sound`.
- **Sound (extra, not in posts.design's format):** measured from the mix with ffmpeg only.
  - Integrated loudness and true peak.
  - An onset envelope giving the strongest hits.
  - Silences below a floor for at least 0.3 s.
  - A tempo estimate from autocorrelation with a confidence.
  - Cut-to-hit alignment within about 80 ms.
- **posts.design access:**
  - Search uses the website's post-search endpoint. The query carries filter words, and the response's `interpretation` is passed through.
  - Gallery uses the website's gallery endpoint with a path and an optional `colour` (13 colours). Colour combines with the home list and subjects, not with brands.
  - Paging uses `offset` plus the `revision` from page 1. Signed out, deeper pages answer 403 "Sign in to continue". A stale revision answers 409.
  - Paging past page 1 is opt-in with `--all` or `--limit N`, even when logged in, to keep requests to posts.design light. Without them a list is its first page, and a note says there is more.
  - A post's caption, attribution and dates are read from its public Markdown page (`/<slug>.md`). Its video links are not on that page: they come from the post's HTML page, from its JSON-LD `VideoObject` (`contentUrl`), as ticket #9 found. No MCP, no key, no credits.
- **Login:** `login --cookie` reads the whole cookie request header from the clipboard. The cookie name isn't needed and the cookie is never echoed. The CLI verifies by requesting page 2 of a search, then stores the header in Credential Manager. A 403 on a deeper page means expired: one-line notice, first-page results.
- **Output contract:** JSON on stdout, notes on stderr, exit 0 on success and 1 on failure. The `breakdown` output's `state` is either `ready` (the checked breakdown) or `needs-writing` (paths to the task file and frames).
- **Skills:**
  - `breakdown` (new).
  - `remake`, `rebuild`, `launch-video-direction`: adapted from posts.design's MIT skills, with every posts.design MCP call replaced by the matching CLI command and playbooks removed. Each keeps posts.design's MIT notice and credit.
- **Distribution:** public GitHub repo `hoangvu12/retake-video`, MIT. Skills in the layout `npx skills add` expects. CLI installed with `go install`.

## Testing Decisions

- **One seam: the `retake-video` executable.** Tests build it, run its commands as a subprocess, and check only what it gives back: stdout JSON, files in a temporary work folder, exit codes. Nothing tests internal functions directly, so the internals can be rewritten freely.
- **Generated test films:** ffmpeg generates short fixtures at known times:
  - hard cuts between solid and patterned sources
  - a fade transition
  - a text overlay appearing mid-scene (which must not count as a cut)
  - a sub-half-second flash (which must fold)
  - a long static stretch (which must be reported as unseen)
  - tone bursts for hits, and a silent gap
  - a fixture with no audio stream

  Assertions use exact known times with a one-frame tolerance.
- **Fake posts.design:** the CLI's posts.design address points at a local fake server serving recorded responses. Recorded cases:
  - search with interpretation
  - gallery with colour
  - a post's Markdown page, HTML page (JSON-LD `VideoObject`) and video file
  - page 2 returning 403 without the test cookie and 200 with it
  - a 409 stale revision

  Tests never touch the real site.
- **Validator tests:** hand-written breakdown files, one per rule:
  - a valid one
  - a citation of an unshown frame
  - a beat citing outside its range
  - a gap, an overlap
  - a wrong summary opening
  - five acts

  Plus a check that frames fetched with `frames` become citable.
- **Login tests:** clipboard and Credential Manager are reached only through the CLI. Tests use the file fallback in a temporary profile and never touch the real credential store.
- **What makes a good test here:** it describes behaviour a user or agent relies on ("a title appearing mid-shot is not a scene change", "a cookie that fails on page 2 is rejected and not stored"), survives a rewrite of the internals, and needs no network.
- **Prior art:** none in this repo yet. The fixture approach follows posts.design's breakdown kit, which tests its own render pipeline on generated media.
- **Acceptance (manual, real models):** child chats on Opus 5.5 and Sonnet 5.5, two fresh runs each on Stampede (scored against the saved posts.design breakdown, which the test chats can't see), and on two further films judged by eye. Then each adapted skill once per model.

## Out of Scope

- Speech transcription (`speech` and per-beat `spoken`). `speechState` stays "pending".
- Full stem-separated sound analysis and the `sound-breakdown` / `layered-sound` skills.
- posts.design's MCP and API key, credits, saves, collections, playbooks, OG image and X header search, and its prompts.
- Reading cookies from the browser automatically (the browser locks and encrypts them), or through its debugging connection.
- X, YouTube and other link sources (yt-dlp).
- macOS and Linux builds, installers, winget/scoop/brew, release pipelines.
- Hosting, a shared library of breakdowns, or redistributing posts.design's breakdowns, library or footage.
- Models other than Opus 5.5 and Sonnet 5.5.

## Further Notes

- **posts.design's terms:** studying references, downloading a post's video "for your own analysis", and third-party agent tools are all allowed. Republishing the library as a competing collection, getting around access limits, and reusing footage or logos are not. Keep requests one at a time, always credit the original post, and never redistribute footage or their breakdowns.
- **Known posts.design facts this design relies on:**
  - Their breakdown method note names `claude-sonnet-5.5-agent`, rubric `video-direction-v1-r2`, and 24 sampled frames for the 27-second Stampede film.
  - Their stills are 960×540.
  - Every claim cites frame times, and stretches over 2 s with no frame are listed as unseen.
  - Their checks are described as automatic.
- **The website's endpoints and parameters were observed, not documented.** They can change without notice. The client should fail with a clear message, never with wrong data.
- **Stampede (Cowboy Space Corp., "Chapter 1: Introducing Stampede") is the reference film for acceptance.** posts.design's full breakdown and scene list for it are saved outside the repo for scoring.
- **Lessons from the hand-built first pass:**
  - Hard-cut detection alone misses most of this film's scene changes, which are whips, morphs and push-ins.
  - Reading a thumbnail contact sheet missed a wireframe-to-render swap. That's why the design uses sharp single frames and a `frames` command for close looks.
