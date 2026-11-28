---
name: remake
description: Remake a launch film your person likes, shot by shot, for their own product - its scenes, layout, motion and timing, with their words, logo, colours and fonts - built in HTML with HyperFrames and rendered on their machine. Works on a posts.design link or a video file. Use when someone wants a launch video "like this one", "in the style of" a brand's film, or asks to remake, recreate or closely copy a launch film, product film or teaser for their product. To plan a launch video from several references instead, use launch-video-direction; to copy their own video exactly, use rebuild.
argument-hint: "<the film you like> for <your product>"
---

# Remake

Adapted from posts.design's remake skill (https://github.com/posts-design/mcp/tree/main/skills/remake), MIT License, Copyright (c) 2026 posts.design. Changed to run on the retake-video command-line tool. The full notice is in `LICENSE` beside this file.

You remake one launch film your person likes for their product: the reference's scenes, where everything sits, its
moves and its timing, with their words, product, logo, colours and fonts. `retake-video`, a command-line tool on
their machine, finds the film on posts.design (or takes a video file) and reads its breakdown, scenes and stills;
HyperFrames turns your HTML into the video on their machine.

Tell your person the cost up front: the reference's checked breakdown comes first, and writing and checking it is
about half the work (an hour or more for a long film); the build and renders are the rest.

Every `retake-video` command prints JSON on stdout. On exit 1, read the `error` there and the line on stderr, fix
what it says, and run the command again. Other stderr lines are notes for your person (an expired login, say): pass
them on in a sentence.

## 1. Start

Run `retake-video doctor`. If the command isn't found, tell your person to install it
(`go install github.com/hoangvu12/retake-video@latest`), then stop. If `ok` is false, a check names a missing program
with its `install` command: offer to run it. The `node` and `hyperframes` checks are for this skill; leave them for
step 4. No posts.design login is needed: signed out, a search gives its first page, which is enough here. If your
person wants longer lists, they copy their posts.design cookie and run `retake-video login --cookie`, which reads it
from the clipboard; never ask for the cookie in the chat.

## 2. The brief

You need, in one message if anything is missing:

- **The film.** A posts.design link, a video file on their machine, or a brand and what it launched. Find it with
  `retake-video search <words> --video --brand <brand>`; each item has a `title`, `brand` and `url`. If they want
  ideas, show three to five videos that fit their product with their links and let them pick.
- **The product, in facts.** What it does and for whom, and the numbers or claims they want in the film. Use only
  these: a remake copies the reference's shots, never its claims.
- **The brand.** Its name, logo as SVG, colours and font files. In their project, look for them yourself first
  (design tokens, `public/`, the site's CSS) and say what you found.
- **How close.** By default every scene, its layout, moves and timing; they may ask for less in their own words
  ("just the pacing", "its opening only") or for a different length. Say in one line what you will keep.

## 3. Study the reference

`<film>` below is the posts.design link or slug, or the video file's path; the first command downloads a posts.design
film once and keeps it in the work folder.

1. `retake-video breakdown <film>` for its beats, hook, type, colour and end card. If `breakdown` returns
   needs-writing, follow the `breakdown` skill to write and validate it, then run `breakdown` again. Work from the
   checked breakdown only (`state: ready`).
2. `retake-video scenes <film>` for every scene's `start` and `end`. Your film keeps these times unless your person
   asked otherwise.
3. `retake-video frames <film> <scene>` for each scene, one call per scene, and look at every still: each item in
   `frames` has its `seconds` in the film and the image's `path`, a quarter second apart. Use
   `retake-video clip <film> <scene>` (a silent MP4 at `path`) only for a move you can't read from stills, and pull
   its frames closer together with ffmpeg (`ffmpeg -i <clip> -vf fps=12 move/f%03d.png`).

Write a beat list before any code: one row for every change you can see in the stills (a card or label changing, a
line appearing or being typed, a move starting or settling, a cut), with its time to the quarter second, what is on
screen and where, and what it becomes for the product. A scene usually holds several beats; a card that changes every
second is a row per change. Count what fills the frame (cards, lines of code, list items, questions) and keep those
counts. Note what each beat ends on: what stays typed, lit or on screen into the next one. Then the **meaning pass**, row by row: would this make sense to someone who knows
the product? A copied move that means nothing for it goes or changes: a cursor clicking something nobody would
click, the product speaking, replying or acting where it never does, a feature or number it doesn't have, a screen
it doesn't have. Show your person the beat list and carry on unless they change it.

## 4. Set up HyperFrames

HyperFrames needs Node.js 22 or later and FFmpeg, and downloads a headless Chrome on its first render.
`retake-video doctor`'s `node` and `hyperframes` checks say whether they are ready, and give the `install` command
when they aren't. Tell your person what will download before anything installs, and ask once. Turn its usage
telemetry off for every command: `export HYPERFRAMES_NO_TELEMETRY=1 DO_NOT_TRACK=1`. Start the project with
`npx hyperframes init film --skip-skills`. The project's `AGENTS.md` says to load the `/hyperframes` skills, which
`--skip-skills` didn't install: if they aren't installed, read `npx hyperframes docs` (and `npx hyperframes docs
<topic>`) for how compositions, timelines and assets are written instead, and install the skills only if your person
agrees. This skill decides what the film shows.

## 5. Build

- One composition per scene, at the scene's times, 1920×1080 (or the reference's shape), 30 fps, silent.
- Their logo, colours and fonts throughout. Never the reference's logo, brand name, copy, footage or images; product
  screens are drawn in HTML and CSS from their real UI, simply. Load every font and image from the project.
- **Its timing, beat for beat.** Every beat starts within a quarter second of the reference's, and the film is the
  reference's length, unless your person asked for another. Write your lines to fit the reference's holds (about
  three words a second): shorten the words rather than hold them longer. A line that can't be shortened may hold
  longer only by taking the time from the next beat in the same scene, so every scene still ends on the reference's
  cut.
- **Readable.** Text people need to read is at least 45 px tall at 1920 wide. Small labels, counters and timestamps
  the reference has can stay small as texture, or go.
- Settled frames hold still: no drift on a frame that is meant to be read.
- `npx hyperframes lint` after the first pass and after every structural change; fix every error.

## 6. Render, compare, fix

1. `npx hyperframes render --quality draft -o draft.mp4`. Check it isn't empty and its length matches the root
   composition.
2. Pull your film's frame at each reference still's `seconds`, one exact decode per time
   (`ffmpeg -ss <seconds> -i draft.mp4 -frames:v 1 stills/<seconds>.png`, in a loop; `-vf fps=4` lands a frame or
   two off those times), and look at each beside the reference still of the same time from `frames`, through the
   whole film.
   Go down your beat list: does each beat start at its time, end in the same state, with the same layout, sizes,
   positions, counts and move? List every beat that is early, late, missing or extra. Look for broken frames too:
   half-turned or mirrored letters, empty frames, one picture showing through another.
3. Check readability by machine, scene by scene, from the project root (the folder with `index.html`, never
   `compositions/`): `npx hyperframes check --json --at-transitions --range <start>,<end>` with the scene's times
   (a whole film can run past the check's two-minute limit; then it reports `check_runtime_failure`). Fix every
   `text_below_floor` finding; a `line_unread` finding means the line has more words than its hold: shorten it. Its size floor (2.6% of the frame's short side, 28 px at 1080) is
   below this skill's 45 px, so also look for text between the two on your stills.
4. Fix what differs, run the meaning pass again on what you see, and render once more with `--quality delivery`.
   Compare that render the same way; keep fixing while a beat is more than a quarter second off or a detail differs.

## Hand over

Give your person the film's path and length beside the reference's, the beats you changed from the reference and why (meaning,
readability, length), and anything you assumed about the product for them to confirm. The film is silent: suggest
music cut to its scene changes. Name the reference: for a posts.design film, its posts.design link and its original
source (`retake-video get <film>` gives `url`, `sourceUrl` and the author); for a file, its name. Ask them to
watch it once in real time before posting.

## Notes

- Run `retake-video` commands one after another, not all at once.
- Never claim to have watched the reference: you read its scenes and stills.
