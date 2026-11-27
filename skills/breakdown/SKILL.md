---
name: breakdown
description: Break down a launch film the way posts.design does - the hook, timed beats, exact on-screen text, type, colour, end card and ideas to borrow, every claim tied to a frame, checked by retake-video and written up as a report. Works on a posts.design link or a video file. Use when someone wants to break down, analyse or study a launch film, product video or posts.design post, or when `retake-video breakdown` returns needs-writing.
argument-hint: "<film> [--review]"
---

# Breakdown

You write a launch film's direction breakdown from its frames. `retake-video`, a command-line tool on your
person's machine, measures everything that can be measured (scenes, sampled frames, unseen and changing stretches,
sound, colour) and checks your draft in code; you do the looking and the judging. The task file it writes holds the
draft's format and the rules `validate` enforces. This skill holds the order of work and the standard to write to.

`<film>` below is a posts.design link or slug, or a video file's path. Every `retake-video` command prints JSON on
stdout. On exit 1, read the `error` there and the line on stderr, fix what it says, and run the command again. Run
`retake-video` commands one after another, never two at once.

## 1. Prepare

1. `retake-video breakdown <film>`. If the command isn't found, tell your person to install it
   (`go install github.com/hoangvu12/retake-video@latest`) and stop; if ffmpeg is missing, `retake-video doctor`
   gives the install command.
   - `state: ready`: a checked breakdown already exists. Go to step 7.
   - `state: needs-writing`: the film is prepared. The output gives the `task` file, the `draft` path, the sampled
     `frames`, the `unseen` and `changing` stretches, the `scenes`, the measured `palette` and the `next` steps.
2. Read the whole task file. Its format and rules are what `validate` checks. Its Measured facts give the stills'
   pixel size and the source's.

No posts.design login is needed. If a command says the login expired, tell your person they can run
`retake-video login --cookie` in their own terminal, which reads the cookie from their clipboard; never ask for
the cookie in the chat.

## 2. Look closer first

Before you write anything, and before any helper starts, run `retake-video frames <film> <scene>` on these scenes,
one after another:

- every scene with an `unseen` stretch: no sampled frame falls inside it;
- every scene with a `changing` stretch: between two sampled frames the picture keeps changing locally (text
  typing on, a line arriving, a state that lasts a few frames), so the sampled frames may show it half done;
- the first scene (the hook) and the last scene (the end card).

The task file's step 2 lists the exact commands. Each `frames` run writes stills a quarter second apart and prints
every still's `seconds` and `path`. Those stills join the frames you may cite, and you cite a still by its seconds.

## 3. Look

1. Open every frame in the task file's Frames table, one image at a time, and note what each shows: the picture,
   every word on screen, where the type sits and how tall it is, the colours.
2. Open the `frames` stills that fall inside the unseen and changing stretches, and those of the hook and the end
   card. You needn't open every fetched still elsewhere.
3. For a move that stills can't show, `retake-video clip <film> <scene>` writes a silent MP4 at `path`. Its frames
   are not citable: cite the still where the move shows.

You read stills; you never watch the film. Say so if asked, and never claim to have watched it.

If the film runs over 60 s, or the sampled frames plus the stills you must open from step 3.2 come to more than 60,
split the reading across helper agents now (see [Helper agents](#helper-agents)). A short film with many scenes
stays with you.

## 4. Write the draft

Write `draft.json` at the `draft` path with only `breakdown`, `acts` and `model` (your own model id), in the task
file's format. Describe only what the cited still shows: write each claim with its still open, not from memory of
it. Aim for posts.design's standard:

- **Hook:** what the first one or two seconds show with the sound off, and why a viewer keeps watching.
- **Timed beats:** a beat is a scene-level unit of purpose, usually one to three per scene and rarely more than
  about twice the scene count. Each has its purpose and its shot (framing, subject, motion); moments inside a beat
  (a line landing, a zoom, a flash) go in its `shot`. Put each beat edge on a scene change or on the time of a still
  you cite, never on a guess between two stills. A beat may cross a scene edge the CLI measured when the film's
  action carries across it. A still exactly on the edge between two beats belongs to the beat that starts there.
- **Exact on-screen text:** letter for letter, with its case and punctuation, every line in the beat. Quote each
  line complete, from the still where it is complete: for typed text, that is a `frames` still in the changing
  stretch. Quote a partial line only when the film never completes it, and say that it stays partial. Text you
  can't read goes in `uncertainty`, never a guess.
- **Type:** family style (serif, sans, mono, script), weight, case, colour, position, and size as cap height over
  the still's height, measured on the still you cite. Read the still's height from the task file: in a 960×540
  still a capital 54 px tall is 10 %; in a 960×960 still, 96 px is 10 %. Give each type role its size.
- **Colour:** ground `colourAndGround` in the measured `palette`: name the grounds and accents you see in the
  stills, give their hex values from the palette rather than by eye, and say how they change across the film.
- **End card:** `present: true` when the film closes on a held brand sign-off (a wordmark, a logo alone, or a
  lockup of logo and line); the description says which, what it holds and lacks ("logo only, no line or link"), and
  when it lands. `present: false` when the film ends mid-action with no held sign-off; the description says what
  the last shot shows.
- **Borrow ideas:** concrete, timed and numeric ("hold the plain-ground title 2.4 s before the first cut", not "use
  bold type").
- **Uncertainty:** every unseen stretch you didn't look at, text you couldn't read, and anything you inferred
  rather than saw.

The honesty rules:

- **Cite frames for every claim.** Each `at` lists the frames that show the claim, each time once. What no frame
  shows is not a claim: look closer, or put it in `uncertainty`.
- **Sound comes only from the measured `sound` section.** You may refer to what it measured (loudness, hits,
  silences, tempo, cuts on hits). Never describe music, a voice-over or effects from what the pictures show.
- **Never quote speech**, or guess it from lips. Captions burned into the picture are on-screen text: quote them as
  text, without saying anyone speaks them.
- **Credit the original post, for posts.design films only.** Wherever you share the breakdown or quote from it,
  name the brand, the author and the post's link (`retake-video get <film>` gives them); the report names them for
  you. A local video file has no brand, author or post to name: leave credit out, and don't list it as an
  uncertainty.

## 5. Verify, then validate

1. **Verify (always).** Go through the draft. For every claim about text, position, size or colour, reopen the
   still each of its `at` times names and check the claim against that still: the text letter for letter, where it
   sits, its cap height on the still, the colour. Fix what is wrong, cite the still that does show it, or move it
   to `uncertainty`. You do this yourself, even when helpers wrote parts of the draft.
2. Run `retake-video validate <film>`. On exit 1 it lists every problem with its place in the draft
   (`breakdown.beats[2].at[1]`). Fix every one in `draft.json`, then run `validate` again. Fix the cause: a time
   that isn't a frame you were shown becomes the listed frame that shows the claim, or a still you fetch with
   `frames`. Repeat until it exits 0 with `valid: true`; it then writes the checked breakdown.
3. Read its `warnings`. They don't fail the draft, but act on them: too many beats for the scene count means merging
   beats that serve one purpose and moving their moments into `shot`. Then validate again.

## 6. Review (only with `--review`)

When your person asks for a review (`--review`, "check it", "double-check the claims"), do this after `validate`
passes. It goes further than the verify step: go through every claim, not only text, position, size and colour,
and reopen every frame its `at` cites: what is where, what moves, the purpose, the hook, the borrow ideas. Fix what
is wrong, move what no frame supports to `uncertainty`, and run `validate` again until it passes. Tell your person
what you changed.

## 7. Report

Run `retake-video report <film>`. It writes `report.md` in the film's folder and prints its path. Give your person
that path and a few lines: the hook, the number of beats, the end card, and the main uncertainty. For a
posts.design film, name the brand, the author and the post's link.

## Helper agents

For a film over 60 s, or with more than 60 sampled-plus-fetched stills to read:

1. Finish step 2 yourself first. Helpers run no `retake-video` commands: two `frames` runs at once can drop each
   other's stills from the record of frames you may cite.
2. Split the scenes into consecutive groups of about 30 s or 20 to 30 stills each. Start one helper agent per
   group, all at once, each on your own model: pass your model explicitly rather than leaving the default, so a
   test of one model stays that model.
3. Brief each helper with: the task file's path, this skill file's path (to read sections 3 and 4), its scenes and
   their time range, and its stills, each with its seconds and path: the sampled frames in its range and the
   `frames` stills inside its unseen and changing stretches. It opens every one of them and returns, as text,
   beats covering exactly its time range, and its notes on type, colour, on-screen text, borrow ideas and
   uncertainty, each with its `at`. It writes no files. If it needs a closer look at a scene, it says which; run
   `frames` there and send it the new stills.
4. You write the one `draft.json`: join the helpers' beats end to end, and write the summary, structure, hook,
   type, colour, end card and acts across the whole film. Open the stills you cite for the hook and the end card
   yourself. Then carry on from step 5: you verify, run `validate`, the review if asked, and `report`.
