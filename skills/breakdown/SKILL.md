---
name: breakdown
description: Break down a launch film the way posts.design does - the hook, timed beats, exact on-screen text, type, colour, end card and ideas to borrow, every claim tied to a frame, checked by retake-video and written up as a report. Works on a posts.design link or a video file. Use when someone wants to break down, analyse or study a launch film, product video or posts.design post, or when `retake-video breakdown` returns needs-writing.
argument-hint: "<film> [--review]"
---

# Breakdown

You write a launch film's direction breakdown from its frames. `retake-video`, a command-line tool on your
person's machine, measures everything that can be measured (scenes and the kind of each scene change, camera
motion, sampled frames, unseen and changing stretches, sound, colour, and the size, place and colour of anything
you point `look` at), lists your draft's claims for checking and checks your draft in code; you do the looking and
the judging. The task file it writes holds the draft's format and the rules `validate` enforces. This skill holds
the order of work and the standard to write to.

`<film>` below is a posts.design link or slug, or a video file's path; in Git Bash, quote a Windows path or write it
with forward slashes. Every `retake-video` command prints pure JSON on stdout, with full paths, and progress notes on
stderr: read the JSON yourself, without python or jq, which may not be installed. On exit 1, read the `error` and the
line on stderr, fix what it says, and run the command again. Run `retake-video` commands one after another, never two
at once. `breakdown` and `frames --closer` can take several minutes on a long or large film: run them in the
background and wait for them to finish before the next command. Write any scratch file of your own (an index dump) inside the
film's work folder (the folder task.md is in), never in the shared work folder above it.

## 1. Prepare

1. `retake-video breakdown <film>`. If the command isn't found, tell your person to install it
   (`go install github.com/hoangvu12/retake-video@latest`) and stop; if ffmpeg is missing, `retake-video doctor`
   gives the install command.
   - `state: ready`: a checked breakdown already exists. Go to step 7.
   - `state: needs-writing`: the film is prepared. The output gives the `task` file and the `draft` path.
2. Read the whole task file. Its format and rules are what `validate` checks, and it lists every sampled frame,
   each scene change with its kind and mid-change still, the camera moves, the title cards and the end-card
   candidate.

No posts.design login is needed. If a command says the login expired, tell your person they can run
`retake-video login --cookie` in their own terminal, which reads the cookie from their clipboard; never ask for
the cookie in the chat.

## 2. Look closer first

Before you write anything, and before any helper starts, run `retake-video frames <film> --closer` once, in the
background, and wait for it. It makes every `frames` run the task file's step 2 lists: stills between the sampled
frames over whole scenes, dense runs before scene changes that cut off changing text, and every frame of the last
0.5 s before each scene change, where short states fall between stills. Each run comes back with its contact sheets
(`sheets`: 25 stills each with their seconds printed, not citable) for reading many stills at a glance.

Then run `retake-video frames <film> --index` once. It lists every still you may cite (sampled or fetched) with its
seconds, scene and path: take paths from it, not from each run's output. Cite every still by its seconds exactly as
printed, never rounded.

## 3. Look

1. Open every frame in the task file's Frames table, one image at a time, and note what each shows: the picture,
   every word on screen, where things sit, the colours.
2. Read the contact sheets, and open the stills inside the unseen and changing stretches, the dense ones, those of
   the hook and the end card, and the stills on both sides of anything you will time. You needn't open every other
   one.
3. For a move that stills can't show, `retake-video clip <film> <scene>` writes a silent MP4 at `path`. Its frames
   are not citable: cite the still where the move shows.

You read stills; you never watch the film. Say so if asked, and never claim to have watched it.

If the film runs over about 90 s, split the reading across helper agents now (see [Helper agents](#helper-agents)).
A shorter film stays with you, however many scenes and stills it has: splitting costs more time than it saves.

### Measure with `look`

Stills are scaled down, and the eye misjudges size and place on them. **Measure, don't guess.**
`retake-video look <film> <seconds> [--crop x,y,w,h] [--grid] [--ground '#rrggbb']` writes the frame at `<seconds>`
at full resolution, or a crop of it (`--crop` in % of the frame: left, top, width, height), and prints the
frame's exact `seconds` (citable as printed), the image's `path` (open it to see what you measured), the `content`
box around what stands out from the ground in % of the frame, with `clipped` edges to widen, and hex colours. The
task file's Measuring with look section explains each field. Run `look` on the seconds of a still you cite.

- **Size, extent and position:** a claim that something spans, sits above centre, moved down or is N % tall gives
  the numbers from `look` on the cited frame ("the rocket spans 36–64 % of the width" is `content.x` to
  `content.x + content.w`). Without a measured %, use a softer word ("a close shot of the phone", "a large
  headline"), never "fills", "covers" or "takes up half".
- **Type size:** one measured height for the largest line of each kind of text the film shows: title or headline;
  interface, chat or typed text; poster or card title; wordmark or logo text. The largest, not the first you meet
  (a poster's big title, not a small card title), and the film's first main title always; never every string. Crop
  the line with a margin on every side and check `clipped`; when a clipped box's note suggests `--ground '#hex'`, run
  `look` again with it, then widen the crop. `content.lines` gives each line in the box, its `h` running to the
  baseline with descenders (g, p, y) left out: that `h` is the line's size in % of the frame (when the note says
  the box spans N lines, take the line's own `lines[i].h`). On capitals it is the cap height; on a mixed-case line
  whose box takes in ascenders (b, d, h, l), call it "ascender to baseline". On glowing or blurred type, crop a
  single clean capital, measure it twice, and give the smaller of the two readings.
- **Colour of one element:** its hex is the `dominant` of a `look` crop that holds mostly that element (for type,
  a crop inside a heavy stroke) on the cited frame. The film's `palette` describes the overall ground and mood,
  never one element.
- **Small text:** read it from a `look` crop on it.

## 4. Write the draft

Write `draft.json` at the `draft` path with only `breakdown`, `acts` and `model` (your own model id), in the task
file's format. Describe only what the cited still shows: write each claim with its still open, not from memory of
it. Name a thing by what the still shows (an orange wireframe, a white render, a grey shape), never as an object
you guess it to be. Aim for posts.design's standard:

- **Hook:** the opening seconds up to the first change of purpose (cards starting to rise, a line starting to
  type): what they show with the sound off, and why a viewer keeps watching. It is never a whole scene, unless the
  first scene is short (about 3 s or less): then the hook may be that whole scene. The first beat is that opening
  only: when it would run over 3 s, end it at the first arrival, move or changing stretch after its first 1.5 s
  that starts something new, and start the next beat there.
- **Timed beats:** a beat is a scene-level unit of purpose, usually one to three per scene and rarely more than
  about twice the scene count. Each has its purpose and its shot (framing, subject, motion); moments inside a beat
  (a line landing, a zoom, a flash) go in its `shot`.
  - Beats start on scene changes. A content change within about 1 s of a scene change still starts its beat on the
    scene change; describe the lead-in in the neighbouring beat's `shot`.
  - A beat starts elsewhere only for a clear new purpose inside a long scene, and then on the time of a still you
    cite. A beat may run across a scene change when the film's action carries across it.
  - A still exactly on the edge between two beats belongs to the beat that starts there; the beat ending there may
    cite it too, for its on-screen text's last state only. A beat may also cite a still before its start, as the
    still at a of a "between a and b s" claim: any from the last still before the start that is sampled or cited
    elsewhere in the draft, up to the start.
  - **Cover every change:** every `changing` stretch and every visible change of state (a title's colour
    flashing, a wireframe becoming a render, a ring shrinking) is described in some beat's `shot`, cited at stills
    before and after it; at a swap, open the stills on both sides. That includes states lasting one frame or a few
    (a black frame, corner brackets flashing on): the every-frame stills before each scene change show them.
  - **Arrivals:** for each row of the task file's Arrivals table, the beat it falls in cites a still just after it
    and says what arrived (its text quoted, read with the row's crop). If that still shows no real change (some
    arrivals are faint shifts), cite it anyway and say so in one short `uncertainty` line naming the time. A row
    marked leaving is mostly something going: describe what goes, never as an arrival.
- **Scene changes:** describe each one by the `kind` the task file's Scenes table gives it, citing its mid-change
  still and drawing on its `evidence`; never a kind of your own, and "cut" only where the table says cut. A
  dissolve or crossfade gives its `from`–`to` seconds and the pictures it leaves and lands on. A `scale` change is
  part of the frame growing or shrinking while the rest holds, or two windows swapping by scale: say which part,
  never a zoom of the whole picture. The change runs before the scene's start, so describe it in the previous
  scene's last beat.
  - A change of kind `change`, or any kind with `confidence` under 0.6, is **uncertain**: describe what the
    mid-change still shows, and say "uncertain" in that sentence or add an `uncertainty` entry naming its time.
  - When the mid-change still of a sure kind looks unlike it, keep the measured kind, say what the still shows
    beside it, and add the mismatch to `uncertainty`.
- **Camera:** camera moves come from the task file's Camera and Scenes tables, never from stills alone.
  - **Measured moves** (a push-in or pull-out row, a row whose note says "as the scene table measures", or a
    `push`, `pull`, `slide` or `scale` scene change): describe them as measured. Quote a push or pull's factor
    ("pushes in 2.83×"); when the note gives the fastest-growing part, add that the subject grows more than that.
    You needn't size it with `look`.
  - **Any other `layer`, pan or tilt row:** check it before you state it. Run `look` at the row's `from` and at its
    `to` with the same crops: one around a thing that should move, whose box shifts the way and about as far as the row says, and
    for a layer one around the part that should hold, whose box stays within about 0.5 %. If either end doesn't
    bear it out, leave the row out of the draft; never state a layer, pan or tilt from the table alone. For a pan or
    tilt, where nothing holds, one crop is enough: the same crop at both ends, around a thing with clear edges,
    whose box shifts the row's way by about its amount (in % of the side the amount names). A layer is
    no camera move: describe what moves and what holds. A layer whose note says a part moves up, down, left or
    right is a move of that part: write that it moves that way, at its size.
  - `unclear`: claim no camera move there; describe what changes.
- **When things happen:** every time named in a sentence ("cards at 0, 10.5 and 21 s") is a time whose cited still
  shows what the sentence says happens there. An onset is "between a and b s": before you write it, open both
  stills; the still at a must not show the change yet, and the one at b must show it. Write "by b s" only when b is
  the first still of the scene that shows it, citing a still within 0.5 s before it. Something fading in is timed at the first still where it is fully
  there. Never date it at the first still you happened to have: open the stills before it. A state that begins at
  its scene's start needs no earlier still.
  - **Typing on** usually adds a few letters at a time: write "types on", not "word by word", unless stills show
    whole words arriving. A centred line grows from left of centre as it types: call it "centred once complete".
- **On-screen text: quote every legible text.** Each beat's `onScreenText` quotes all the legible text its stills
  show, not a selection: headlines, card texts, sidebar and list items, names, body and recap lines, counters and
  countdown digits. Letter for letter, with its case, punctuation and spelling ("Let's goo!"); read small text
  with a `look` crop. Text is left out only when that crop shows it illegible, blurred or cut off, and then an
  `uncertainty` entry says so and names the crop's still. Never write that text was not quoted or read, or is
  texture or too small.
  - Cite each text at the first still where it can be read; when that is after the beat starts, the `shot` says
    when it lands. Quote each line complete, from the still where it is complete.
  - **Changing text:** for each `changing` stretch with text in it, quote the text's last state from
    the last still where it still reads: at a cut, the last still of its scene (the dense stills before the cut);
    through a dissolve or fade, text may keep changing into it, so open the stills
    from the change's start to its end and take the last where the text still reads. Read it from a `look` crop on
    that still, cited with the claim. A line that never completes is quoted as far as that still shows and marked "(never completes)":
    `Everyone deserv (never completes)`. Any half-typed or running state (a word part, a count) comes from a `look`
    crop on its still.
  - **Paragraphs and long lines:** quote them from one full-resolution `look` crop holding the whole text, word for
    word, and cite that crop's still.
  - When a spelling stays unsure (a space you can't settle), quote the best reading and add an `uncertainty` entry.
- **Type:** family style (serif, sans, mono, script), weight, case, colour, position, and the measured height of
  the largest line of each kind of text (see Measure with `look`), each in a sentence naming its kind ("In the
  phone, the chat bubble 'Hey' is 2.1 %"). Lines sharing a style may share one size when you say so ("all four title cards
  5.4 %").
- **Colour:** `colourAndGround` names the grounds and accents you see and how they change across the film. The
  overall ground and mood take their hex values from the measured `palette`; any single element's hex comes from
  `look` on it.
- **End card:** `present: true` when the film closes on a held brand sign-off: a wordmark, a lockup of logo and
  line, or a held emblem or logo alone, even without words. The description says which, what it holds and lacks
  ("logo only, no line or link"), and when it lands. `present: false` when the film ends with no held sign-off,
  a wordmark seen only while the camera still moves included; the description says what the last shot shows.
  - The task file's End card section gives the candidate: where the picture stops changing, a still, and any
    scale-in before it. A logo that grows and then holds is described as growing (with those times, its factor and
    the measured box sizes the section gives at both ends) and then holding from the candidate's start, citing the
    still at that start (fetch it with the command the section gives when no sampled still falls in the hold).
  - A held emblem or logo there is `present: true` even when black follows it; `validate` fails `present: false`
    against it unless the description names its span and says it is not a sign-off.
- **Borrow ideas:** what to copy and roughly how long it takes, concrete and numeric ("hold the plain-ground title
  about 2.4 s", "hold the finished line about 1 s", not "use bold type"). Never a time in this film ("complete at
  56.000 s"): the film's times belong to the beats, and `validate` warns on one. Describe only what their cited
  stills show: every count and mechanism in them ("three cards", "grows into") is one the stills prove; a mark
  that fades through the ground doesn't "grow into" the next. The checker judges them too.
- **Acts:** with two or more title cards in the task file's Title cards table, an act starts at each, at its
  listed start, so no act swallows a card (with more than four cards, each act starts at one); `validate` fails
  otherwise. An act's title fits its card. With none or one, give 2 to 4 acts, each starting at a scene change where
  the film's purpose changes. A single act suits only a film under about 10 s.
- **Uncertainty:** every unseen stretch you didn't look at, every uncertain scene change with its time, every
  camera row you left out after `look` didn't bear it out, text you couldn't read or spell for sure, and anything
  you inferred rather than saw.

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
   claim per sentence of every field, word for word, with the stills its `at` cites. So write each sentence as one
   checkable statement, and cite every still it needs: the checker judges a sentence only by its field's `at` (the
   summary by the structure's), the picture before a change included. For every time in its `unresolved` list,
   fetch a still (`frames` or `look`) or cite another, and run `claims` again until `unresolved` is empty.
2. **Run the checker, then mark the list sent.** Start one helper agent in the background on your own model (see
   [Helpers' model](#helpers-model)) with the brief below and, under it, the full path of `claims.md` (or its
   contents), and nothing else: not the draft, not your notes. At once, before its answer and before any edit, run
   `retake-video claims <film> --sent`: it marks exactly the list last written as sent. Every list needs it, this
   first one too; until then `claims` prints `needsSent`. If you can't start helpers, be the checker yourself in a
   fresh step (run `--sent` first): put the draft aside, reread only the claims file and the brief, and open every
   still it lists.
3. **Act on every answer.**
   - Contradicted or not visible: when the answer differs from what you read, re-open that still yourself before
     you change the draft; checkers misread too. Then rewrite the claim to what the still shows, cite a still that
     does show it, or move it to `uncertainty`. A rejected on-screen text is corrected and stays in `onScreenText`.
   - "Between a and b s": if the still at a already shows the thing, or the one at b doesn't show it complete,
     re-date it.
   - `unquoted:` quote each text it lists in that beat's `onScreenText` (read with a `look` crop when small), or
     add an `uncertainty` entry naming the text and the crop's still that shows it illegible, blurred or cut off.
     `claims` lists that entry as covered, and the checker stops listing its text.
4. **Check what you changed:** `retake-video claims <film> --changed` writes `claims-changed.md` (its
   `changedClaims` path): only the claims new or changed since the last list marked sent, numbered as in
   `claims.md`, with their stills and each changed beat's text already quoted. Hand `claims-changed.md` over, not
   `claims.md` (rewritten in full, for reference only), and run `--sent` as in 2. `--sent` names any claim edited
   after the list was written (`changedSince`); the next `--changed` lists it. A claim you fixed only by citing
   more stills counts as unchanged unless it names their time: bring it back with `--also` and its number in the
   list the checker answered (`retake-video claims <film> --changed --also 12,40`).

   Repeat 3 and 4 until the checker confirms every claim it gets. Make no edit after your last `claims --sent`:
   `validate` warns at `claims` when you do; then run `--changed` and re-check again.
5. Run `retake-video validate <film>`. On exit 1 it lists every problem with its place in the draft
   (`breakdown.beats[2].at[1]`). Fix the cause in `draft.json`: a time that isn't a frame you were shown becomes
   the listed frame that shows the claim, or a still you fetch with `frames`; an onset dated at the first still you
   cited gets the earlier still of its scene opened and cited, or becomes "between a and X s". Run `validate` again
   until it exits 0 with `valid: true`; it then writes the checked breakdown.
6. Clear each of its `warnings` as it says, by the rule in section 4 it points to, then validate again. A warning
   asks for a quote, a still or a measurement, not a long explanation.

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
  grid. A measured number (a % size, height or position) comes from the look crop listed with the claim: confirm
  that the crop shows that text or thing and that the number is plausible for it. Don't measure it yourself, and
  never answer not visible only because you can't measure it by eye.
- A colour must be the colour the element shows; a hex value must name that colour.
- A claim that something appears at a time must show it on that time's still, and not on any earlier still listed
  with the claim. "Between a and b s" must show it absent on the still at a and present on the still at b; "by a
  s" must show it on the still at a.
- Under a claim, "at <seconds> s:" lines list again the stills of each time it names; the claim still stands on
  every still under its heading. Under a "between a and b s" claim, whatever the verdict, end its line with what
  each end shows: "<number>: confirmed - at a: <what the still at a shows>; at b: <what the still at b shows>",
  any text in them quoted letter for letter as it stands there (half typed included).
- A still marked "full frame for crop ..." is the whole frame of a time cited by that crop: it counts as cited.
- A quote marked "(never completes)" must match the fullest state the stills its "unfinished:" line lists show,
  on the last where the text still reads; say what each shows. With no such line, it must match the fullest state
  its stills show.
- Under a "long quote:" line, compare the quote word by word against the look crops it names (newest first), and
  give every word missing, added or different.
- Where a line under a claim asks "also answer <number>: unquoted: ...", and only there (it follows a beat's last
  on-screen text, never a type, colour or end-card claim), answer one more line, "<number>: unquoted: <text>
  (<still>); ...", with every legible text the beat's stills show (headlines, labels, list items, names, counters,
  body lines) that none of that beat's on-screen claims quotes, letter for letter, or "<number>: unquoted: none". A
  beat's "Already quoted in this beat, don't check" line counts as quoted: don't check it. In a still marked
  "inside the <change> from a to b s" (a dissolve, crossfade or other scene change), where pictures blend or move,
  list text as unquoted only when it reads plainly and the beat doesn't already quote it. A still marked
  "before this beat, for dating" shows the picture before the beat starts: list no text from it. Text an entry
  under "Covered by the uncertainty section" names is accounted for: don't list it.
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

For a film over about 90 s:

1. Finish step 2 yourself first. Helpers run no `retake-video` commands: two `frames` or `look` runs at once can
   drop each other's stills from the record of frames you may cite.
2. Split the scenes into consecutive groups of about 30 s or 20 to 30 stills each. Start one helper agent per
   group, all at once, each on your own model (see [Helpers' model](#helpers-model)).
3. Brief each helper with: the task file's path, this skill file's path (to read sections 3 and 4), its scenes and
   their time range, and its stills from the `--index` list, each with its seconds and path. Repeat the edge rule:
   a still on a shared edge belongs to the beat that starts there; the beat ending there cites it only for its
   text's last state. The helper opens every one of its stills and returns, as text, beats covering exactly its
   time range, and its notes on type, colour, on-screen text, borrow ideas and uncertainty, each with its `at`. It
   writes no files. For each size, position, element colour and small text it names the still and the region to
   measure; you measure them with `look`. If it needs a closer look at a stretch, it says which; run `frames`
   there and send it the new stills.
4. **Re-open before you cite.** Helpers misdate arrivals and misread lines. Before citing any time or text a helper
   gives, open the stills behind it yourself (for an onset, the still before it too) and correct it to what they
   show.
5. You write the one `draft.json`: join the helpers' beats end to end, and write the summary, structure, hook,
   type, colour, end card and acts across the whole film. Open the stills you cite for the hook and the end card
   yourself. Then carry on from step 5: the blind re-check, `validate`, the review if asked, and `report`.

### Helpers' model

Every helper, the checker included, runs on your own model, passed explicitly when you start it: `model: "sonnet"`
when you are Sonnet 5.5, `model: "opus"` when you are Opus 5.5. Never leave it to the default, so a run of one model
stays that model.
