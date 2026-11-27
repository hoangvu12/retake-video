---
name: breakdown
description: Break down a launch film the way posts.design does - the hook, timed beats, exact on-screen text, type, colour, end card and ideas to borrow, every claim tied to a frame, checked by retake-video and written up as a report. Works on a posts.design link or a video file. Use when someone wants to break down, analyse or study a launch film, product video or posts.design post, or when `retake-video breakdown` returns needs-writing.
argument-hint: "<film> [--review]"
---

# Breakdown

You write a launch film's direction breakdown from its frames. `retake-video`, a command-line tool on your
person's machine, measures everything that can be measured (scenes and the kind of each scene change, camera
motion, sampled frames, unseen and changing stretches, sound, colour, and the size, place and colour of anything
you point `look` at), lists your draft's claims for checking and checks your draft in code; you do the looking and the judging. The task file it writes holds the draft's
format and the rules `validate` enforces. This skill holds the order of work and the standard to write to.

`<film>` below is a posts.design link or slug, or a video file's path; in Git Bash, quote a Windows path or write it
with forward slashes. Every `retake-video` command prints pure JSON on stdout, with full paths, and progress notes on
stderr: read the JSON yourself, without python or jq, which may not be installed. On exit 1, read the `error` and the
line on stderr, fix what it says, and run the command again. Run `retake-video` commands one after another, never two
at once. `breakdown` and `frames` can take over 2 minutes on a one-minute film: give them a 10-minute timeout, or run
them in the background and wait for them to finish.

## 1. Prepare

1. `retake-video breakdown <film>`. If the command isn't found, tell your person to install it
   (`go install github.com/hoangvu12/retake-video@latest`) and stop; if ffmpeg is missing, `retake-video doctor`
   gives the install command.
   - `state: ready`: a checked breakdown already exists. Go to step 7.
   - `state: needs-writing`: the film is prepared. The output is an overview: the `task` file, the `draft` path,
     the `scenes` with each one's `transition`, the `unseen` and `changing` stretches, the `titleCards`, the
     `palette` and the `next` steps. The sampled frames are listed in the task file.
2. Read the whole task file. Its format and rules are what `validate` checks, and it lists every sampled frame,
   each scene change with its kind and mid-change still, the camera moves and the title cards.

No posts.design login is needed. If a command says the login expired, tell your person they can run
`retake-video login --cookie` in their own terminal, which reads the cookie from their clipboard; never ask for
the cookie in the chat.

## 2. Look closer first

Before you write anything, and before any helper starts, run the `retake-video frames` commands the task file's
step 2 lists, one command a line, one after another: every scene of a film under a minute; for a longer one the first (hook) and last
(end card) scenes and each `unseen` stretch (no sampled frame inside) and `changing` stretch (things arrived at more
than one moment, so the sampled frames may show them half arrived); and for any film a dense `--step` run before
each scene change that cuts off a changing stretch, and a run of every frame over the last 0.5 s before each scene
change, where short states (a mark flashing on, a ring shrinking) fall between stills. Each run writes stills about
a quarter second apart (or every `--step` s) and lists them under `stills`, each with its `seconds` and `path`;
`--from <seconds> --to <seconds>` limits it to a stretch of the scene, and `--sheet` also writes contact sheets
(`sheets`: 25 stills each with their seconds printed, not citable) to read many stills at a glance. Those stills
join the frames you may cite. Then run `retake-video frames <film> --index` once: it lists every still you may
cite (sampled or fetched) with its seconds, scene and path, so you read one list instead of every run's output.
Cite every still by its seconds exactly as printed, never rounded.

## 3. Look

1. Open every frame in the task file's Frames table, one image at a time, and note what each shows: the picture,
   every word on screen, where things sit, the colours.
2. Open the `frames` stills inside the unseen and changing stretches, the dense ones, and those of the hook and
   the end card, plus the stills on both sides of anything you will time; read the every-frame runs through their
   contact sheets and open the stills where something changes. You needn't open every other one.
3. For a move that stills can't show, `retake-video clip <film> <scene>` writes a silent MP4 at `path`. Its frames
   are not citable: cite the still where the move shows.

You read stills; you never watch the film. Say so if asked, and never claim to have watched it.

If the film runs over 60 s, or the sampled frames plus the stills you must open from step 3.2 come to more than 60,
split the reading across helper agents now (see [Helper agents](#helper-agents)). A film just over that line that
you can read comfortably yourself may stay with you, and so does a short film with many scenes.

### Measure with `look`

Stills are scaled down, and the eye misjudges size and place on them. **Measure, don't guess.**
`retake-video look <film> <seconds> [--crop x,y,w,h] [--grid]` writes the frame at `<seconds>` at full resolution,
or a crop of it, and prints:

- `seconds`, the exact frame's time, now citable as printed; `path`, `width`, `height`: the image (open it to see
  what you measured) and its px. `--crop` takes a left, top, width and height in % of the frame (`30,40,40,20`).
- `content`: the box around what stands out from the ground, `x`, `y`, `w`, `h` in % of the frame, and its `ink`
  (the hex of its main colour). `clipped` names the edges of the crop the box runs into: at the left or right `w`
  is null, at the top or bottom `h` is, and the `note` says where to widen the crop and look again. A size comes
  only from a box not clipped along it: a crop through touching or glowing letters, clipped only at the left and
  right, keeps its `h`.
- `mean`, `dominant` and `ground`: the crop's hex colours; the box is measured against `ground`, the dominant colour
  unless `--ground #rrggbb` names another.

`--grid` draws a labelled 10 % grid on the image. When the thing fills most of the crop (a white window on a
near-white ground, a white phone on violet) the box comes out around the wrong side: name the ground with
`--ground`. Run `look` on the seconds of a still you cite.

- **Size, extent and position:** every claim that something fills, spans, sits above centre, moved down or is
  N % tall comes from `look` on the cited frame, with a crop around the thing or the grid, and gives the measured
  numbers: "the rocket spans 36–64 % of the width" is `content.x` to `content.x + content.w`. No size word
  ("fills", "small", "large") without a measured number.
- **Type size** is measured for the main line of each kind of text (the title or headline, interface, chat or
  typed text, poster or card titles, the wordmark), the film's first main title always, not every string: crop the line
  with a margin on every side and check `clipped`. `content.lines` gives each line in the box, its `h` running to
  the baseline with descenders (g, p, y) left out: that `h` is the line's size in % of the frame. On capitals it is
  the cap height; on a mixed-case line whose box takes in ascenders (b, d, h, l), call it "ascender to baseline". A
  box over several lines (its note says so) is no line's size. Glow and blur inflate the height: on glowing type,
  crop a single clean capital, measure it twice, and give the smaller of the two readings.
- **Colour of one element:** its hex is the `dominant` of a `look` crop that holds mostly that element (for type,
  a crop inside a heavy stroke) on the cited frame. The film's `palette` describes the overall ground and mood,
  never one element.
- **Small text:** quote it from a `look` crop on it. Keep every spelling exactly as on screen, unusual ones too
  ("Let's goo!").

## 4. Write the draft

Write `draft.json` at the `draft` path with only `breakdown`, `acts` and `model` (your own model id), in the task
file's format. Describe only what the cited still shows: write each claim with its still open, not from memory of
it. Aim for posts.design's standard:

- **Hook:** what the first one or two seconds show with the sound off, and why a viewer keeps watching.
- **Timed beats:** a beat is a scene-level unit of purpose, usually one to three per scene and rarely more than
  about twice the scene count. Each has its purpose and its shot (framing, subject, motion); moments inside a beat
  (a line landing, a zoom, a flash) go in its `shot`.
  - Beats start on scene changes. A content change (a stat clearing, a whip to a new subject) within about 1 s
    before or after a scene change still starts its beat on the scene change; describe the lead-in in the
    neighbouring beat's `shot`.
  - A beat starts elsewhere only for a clear new purpose inside a long scene, and then on the time of a still you
    cite.
  - A beat may run across a scene change when the film's action carries across it.
  - A still exactly on the edge between two beats belongs to the beat that starts there; the beat ending there may
    cite it too, for its on-screen text's last state only. A beat may also cite the nearest still before its start,
    as the still at a of a "between a and b s" claim.
  - **Cover every change:** every `changing` stretch and every visible change of state (a title's colour flashing,
    a wireframe becoming a render, a ring shrinking) is described in some beat's `shot`, cited at stills before
    and after it.
- **Scene changes:** describe each one by the `kind` the task file's Scenes table gives it (cut, dissolve,
  crossfade, whip, push, pull, slide, scale, change), citing its mid-change still and drawing on its `evidence`; the
  kinds are all the table's, never your own. "Cut" is the word only where the table says cut. A dissolve or
  crossfade gives its `from`–`to` seconds and the pictures it leaves and lands on. A `scale` change is part of the
  frame growing or shrinking while the rest holds, or two windows swapping by scale: say which part grows or
  shrinks, never a zoom of the whole picture. The mid-change still sits on the frame the `evidence` names (the
  plain ground of a dissolve, the double image of a crossfade); the change runs before the scene's start (`to`), so
  that still sits in the previous scene's last beat: describe the change there.
  - A change of kind `change`, or any kind with `confidence` under 0.6, is **uncertain**: describe what the
    mid-change still shows, and say "uncertain" in that sentence or add an `uncertainty` entry naming its time.
  - When the mid-change still of a sure kind looks unlike it, keep the measured kind, say what the still shows
    beside it, and add the mismatch to `uncertainty`.
- **Camera:** camera moves come only from the task file's Camera table, never from stills, and the table names a
  pan, tilt, push-in, pull-out or drift only when the whole frame moves.
  - `layer`: part of the frame moves under a part that holds (cards rising under a fixed headline, a thread
    scrolling in a still phone). Describe what moves and what holds, as its `note` says; never call it a camera
    move.
  - `unclear`: claim no camera move there; describe what changes.
  - Before quoting a push-in or pull-out, measure its subject with `look` at the move's two ends. If the subject's
    size doesn't change, keep the move out of the draft and name it, with its times, in `uncertainty`.
- **When things happen:** every time named in a sentence ("cards at 0, 10.5 and 21 s") is a time whose cited still
  shows what the sentence says happens there. An onset is "between a and b s", with a still at a that shows the
  thing absent and one at b that shows it; write "by b s" only when b is the first still of the scene that shows
  it, citing a still within 0.5 s before it. Something fading in is timed at the first still where it is fully
  there. Never date it at the first still you happened to have: open the stills before it. `validate` fails an
  onset ("from", "appears at", "arrives at", "complete at", "by") whose field cites no still of its scene before
  it while one exists, and warns on a "by" with no cited still in the 0.5 s before it. A state that begins at its
  scene's start needs no earlier still.
- **Exact on-screen text:** every main text on screen (headlines, prompts, card titles, notification lines) goes
  in its beat's `onScreenText`, letter for letter, with its case, punctuation and spelling. Cite each text at the
  first still where it can be read; when that is after the beat starts, the `shot` says when it lands. Quote each
  line complete, from the still where it is complete.
  - **Changing text:** for each `changing` stretch with text in it, quote the text's last legible state, from the
    latest `frames` still that shows it: open the dense `--step` stills before the scene change, not just the
    stretch's first stills. A line that never completes is quoted as far as it gets and marked "(never completes)":
    `Everyone deserv (never completes)`.
  - Small text a cited still shows is read with a `look` crop and quoted, never parked as "not transcribed",
    "left out", "omitted" or "texture"; only text the crop can't read either goes in `uncertainty`, called
    illegible and naming the crop's still. When the spelling stays unsure (a
    space you can't settle), quote the best reading and add an `uncertainty` entry for it.
- **Type:** family style (serif, sans, mono, script), weight, case, colour, position, and the measured height in %
  of the frame of the main line of each kind of text the film shows, the first main title included (see Measure
  with `look`), each in a sentence naming its kind ("In the phone, the chat bubble 'Hey' is 2.1 %"); lines sharing
  a style may share one size when you say so ("all four title cards 5.4 %").
- **Colour:** `colourAndGround` names the grounds and accents you see and how they change across the film. The
  overall ground and mood take their hex values from the measured `palette`; any single element's hex comes from
  `look` on it.
- **End card:** `present: true` when the film closes on a held brand sign-off: a wordmark, a lockup of logo and
  line, or a held emblem or logo alone, even without words. The description says which, what it holds and lacks
  ("logo only, no line or link"), and when it lands. `present: false` when the film ends with no held sign-off,
  a wordmark seen only while the camera still moves included; the description says what the last shot shows.
  The task file's End card section names the last held picture (its span and a still): a held emblem or logo there
  is `present: true` even when black follows it, and `validate` fails `present: false` against it unless the
  description names that span and says it is not a sign-off.
- **Borrow ideas:** concrete, timed and numeric ("hold the plain-ground title 2.4 s before the first scene change",
  not "use bold type"), and describing only what their cited stills show: every count and mechanism in them
  ("three cards", "grows into") is one the stills prove; a mark that fades through the ground doesn't "grow into"
  the next. The checker judges them too.
- **Acts:** with two or more title cards in the task file's Title cards table, an act starts at each, at its
  listed start, so no act swallows a card (with more than four cards, each act starts at one); `validate` fails
  otherwise. An act's title fits its card. With none or one, give 2 to 4 acts, each starting at a scene change where
  the film's purpose changes; a single card need not start one. A single act suits only a film under about 10 s.
- **Uncertainty:** every unseen stretch you didn't look at, every uncertain scene change with its time, every
  push or pull `look` didn't bear out, text you couldn't read or spell for sure, and anything you inferred rather
  than saw.

The honesty rules:

- **Cite frames for every claim.** Each `at` lists the frames that show the claim, each time once. What no frame
  shows is not a claim: look closer, or put it in `uncertainty`.
- **Sound comes only from the measured `sound` section.** You may refer to what it measured (loudness, hits,
  silences, tempo, scene changes on hits). Never describe music, a voice-over or effects from what the pictures
  show.
- **Never quote speech**, or guess it from lips. Captions burned into the picture are on-screen text: quote them as
  text, without saying anyone speaks them.
- **Credit the original post, for posts.design films only.** Wherever you share the breakdown or quote from it,
  name the brand, the author and the post's link (`retake-video get <film>` gives them); the report names them for
  you. A local video file has no brand, author or post to name: leave credit out, and don't list it as an
  uncertainty.

## 5. Blind re-check, then validate

You wrote the claims, so you see what you expect in your own stills. A separate checker, who sees only the claims
and the stills, catches that.

1. **Write the claims list:** `retake-video claims <film>` writes `claims.md` next to the draft: one numbered
   claim per sentence of every field, word for word, under a heading for its part of the draft with the stills its
   `at` cites. So write each sentence as one checkable statement, and cite every still it needs: the checker judges
   a sentence only by its field's `at` (the summary by the structure's), the picture before a change included. For
   every time in its `unresolved` list, fetch a still (`frames` or `look`) or cite another, and run `claims` again
   until `unresolved` is empty.
2. **Run the checker.** Start one helper agent on your own model (see [Helpers' model](#helpers-model)) with the
   brief below and, under it, either the contents of `claims.md` or its full path (a one-minute film's runs to
   about 10k tokens), and nothing else: not the draft, not your notes. If you can't start helpers, be the checker
   yourself in a fresh step: put the draft aside, reread only `claims.md` and the brief, and open every still it
   lists.
3. **Act on every answer.** Rewrite each claim answered contradicted or not visible to what the still shows, cite
   a still that does show it, or move it to `uncertainty`. A rejected on-screen text is corrected and stays in
   `onScreenText` (an unsure spelling: see Exact on-screen text). Run `claims --changed`, give the checker only
   its `changedClaims` file (numbered as in `claims.md`, with every still its claims need), then run
   `claims --sent`. Repeat until every claim left is confirmed. `--changed` lists every claim new, reworded or
   citing other stills since the list last marked sent (the first `claims` run marks itself), so two runs before
   `--sent` lose nothing.
4. Run `retake-video validate <film>`. On exit 1 it lists every problem with its place in the draft
   (`breakdown.beats[2].at[1]`). Fix every one in `draft.json`, then run `validate` again. Fix the cause: a time
   that isn't a frame you were shown becomes the listed frame that shows the claim, or a still you fetch with
   `frames`. Repeat until it exits 0 with `valid: true`; it then writes the checked breakdown.
   For an onset dated at the first still you cited while an earlier still of the scene exists, open that still; a
   beat may cite the nearest still before its start to write "between a and X s".
5. Read its `warnings`. They don't fail the draft, but act on each by its rule in section 4 (beats, type sizes,
   uncertain scene changes, changing text, a "by X s" with no still just before X, text parked as not
   transcribed or left out, a size word such as "fills the left half" with no measured %), then validate again.

### The checker's brief

```text
You are checking claims about a film against stills from it. You have not seen the film or the draft the claims
come from, and you won't: judge each claim only by the stills listed with it.

The claims are below, or in the claims.md file whose path is given below: open it. For every claim, open every still
listed under its heading and look at the image (paths are relative to the film folder named at the top; "the same
stills as above" means the previous heading's, and a heading that points to other headings' stills means theirs).
Then answer with one line per claim, in the list's order:

<number>: confirmed
<number>: contradicted - <what the still shows instead, and which still>
<number>: not visible - <which part of the claim no listed still shows>

- Confirmed means every part of the claim shows in its stills. A claim with several parts is contradicted or not
  visible when any one part is.
- Text must match letter for letter: case, punctuation and spelling, unusual spellings included.
- Sizes, extents and positions must match what the image shows; on an image with a 10 % grid, read them off the
  grid.
- A colour must be the colour the element shows; a hex value must name that colour.
- A claim that something appears at a time must show it on that time's still, and not on any earlier still listed
  with the claim. "Between a and b s" must show it absent on the still at a and present on the still at b; "by a
  s" must show it on the still at a.
- A quote marked "(never completes)" must match the fullest state its stills show, with no listed still showing
  more of it.
- Counts and mechanisms (how many, "grows into", "slides in") must be what the stills show, in the summary and the
  ideas to borrow too.
- A beat's purpose or an act's title is confirmed when its stills fit it, and contradicted when they plainly don't.
- What the stills don't settle is not visible, never confirmed.
- The "Measured, don't check" section is context from measurements, not claims: don't answer it. A scene change's
  kind and time in a claim ("a cut at 2.000 s") are confirmed when they match that section; judge the pictures on
  either side by the stills.

Open only the claims file and the stills it lists, run no commands, and change nothing. Answer only with the lines.

Claims:
```

## 6. Review (only with `--review`)

When your person asks for a review (`--review`, "check it", "double-check the claims"), do this after `validate`
passes. It goes beyond the blind re-check, which settles what the stills show: reopen every frame each `at` cites
and judge what needs judgement too: the purposes, why the hook holds, the structure, the borrow ideas. Fix what is
wrong, move what no frame supports to `uncertainty`, and run `validate` again until it passes. Tell your person
what you changed.

## 7. Report

Run `retake-video report <film>`. It writes `report.md` in the film's folder and prints its path. Give your person
that path and a few lines: the hook, the number of beats, the end card, and the main uncertainty. For a
posts.design film, name the brand, the author and the post's link.

## Helper agents

For a film over 60 s, or with more than 60 sampled-plus-fetched stills to read (a film just over the line that you
can read comfortably yourself may stay with you):

1. Finish step 2 yourself first. Helpers run no `retake-video` commands: two `frames` or `look` runs at once can
   drop each other's stills from the record of frames you may cite.
2. Split the scenes into consecutive groups of about 30 s or 20 to 30 stills each. Start one helper agent per
   group, all at once, each on your own model (see [Helpers' model](#helpers-model)).
3. Brief each helper with: the task file's path, this skill file's path (to read sections 3 and 4), its scenes and
   their time range, and its stills, each with its seconds and path: the sampled frames in its range and the
   `frames` stills inside its unseen and changing stretches. Repeat the edge rule in the brief: a still on a shared
   edge belongs to the beat that starts there; the beat ending there cites it only for its text's last state. The helper opens every one of its stills
   and returns, as text, beats covering exactly its time range, and its notes on type, colour, on-screen text,
   borrow ideas and uncertainty, each with its `at`. It writes no files. For each size, position, element colour
   and small text it names the still and the region to measure; you measure them with `look` when you write the
   draft. If it needs a closer look at a stretch, it says which; run `frames` there and send it the new stills.
4. You write the one `draft.json`: join the helpers' beats end to end, and write the summary, structure, hook,
   type, colour, end card and acts across the whole film. Open the stills you cite for the hook and the end card
   yourself. Then carry on from step 5: the blind re-check, `validate`, the review if asked, and `report`.

### Helpers' model

Every helper, the checker included, runs on your own model, passed explicitly when you start it: `model: "sonnet"`
when you are Sonnet 5.5, `model: "opus"` when you are Opus 5.5. Never leave it to the default, so a run of one model
stays that model.
