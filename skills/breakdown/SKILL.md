---
name: breakdown
description: Break down a launch film the way posts.design does - the hook, timed beats, exact on-screen text, type, colour, end card and ideas to borrow, every claim tied to a frame, checked by retake-video and written up as a report. Works on a posts.design link or a video file. Use when someone wants to break down, analyse or study a launch film, product video or posts.design post, or when `retake-video breakdown` returns needs-writing.
argument-hint: "<film> [--review]"
---

# Breakdown

You write a launch film's direction breakdown from its frames. `retake-video`, a command-line tool on your
person's machine, measures everything that can be measured (scenes, sampled frames, unseen stretches, sound) and
checks your draft in code; you do the looking and the judging. The task file it writes holds the draft's format and
the rules `validate` enforces. This skill holds the order of work and the standard to write to.

`<film>` below is a posts.design link or slug, or a video file's path. Every `retake-video` command prints JSON on
stdout. On exit 1, read the `error` there and the line on stderr, fix what it says, and run the command again. Run
`retake-video` commands one after another, never two at once.

## 1. Prepare

1. `retake-video breakdown <film>`. If the command isn't found, tell your person to install it
   (`go install github.com/hoangvu12/retake-video@latest`) and stop; if ffmpeg is missing, `retake-video doctor`
   gives the install command.
   - `state: ready`: a checked breakdown already exists. Go to step 6.
   - `state: needs-writing`: the film is prepared. The output gives the `task` file, the `draft` path, the sampled
     `frames`, the `unseen` stretches and the `scenes`.
2. Read the whole task file. Its format and rules are what `validate` checks.
3. If the film has more than 5 scenes or runs over 60 s, split the work across helper agents (see
   [Long films](#long-films-helper-agents)) and follow that section from here.

No posts.design login is needed. If a command says the login expired, tell your person they can run
`retake-video login --cookie` in their own terminal, which reads the cookie from their clipboard; never ask for
the cookie in the chat.

## 2. Look

1. Open every frame in the task file's Frames table, one image at a time, and note what each shows: the picture,
   every word on screen, where the type sits and how tall it is, the colours. This step is done when every listed
   file has been opened.
2. Look closer with `retake-video frames <film> <scene>`, which writes stills a quarter second apart and adds them
   to the frames you may cite. Run it for every scene with an unseen stretch (titles on plain grounds and end-card
   lines are what sampling tends to miss), and for any scene where something changes between two sampled frames
   (a line appears, a screen swaps, a move lands). Open every still it writes.
3. For a move that stills can't show, `retake-video clip <film> <scene>` writes a silent MP4 at `path`. Its frames
   are not citable: cite the `frames` still where the move shows.

You read stills; you never watch the film. Say so if asked, and never claim to have watched it.

## 3. Write the draft

Write `draft.json` at the `draft` path with only `breakdown`, `acts` and `model` (your own model id), in the task
file's format. Aim for posts.design's standard:

- **Hook:** what the first one or two seconds show with the sound off, and why a viewer keeps watching.
- **Timed beats:** one beat per change in what the film says or shows, each with its purpose and the shot (framing,
  subject, motion). A scene often holds several beats.
- **Exact on-screen text:** letter for letter, with its case and punctuation, every line in the beat. Text you
  can't read goes in `uncertainty`, never a guess.
- **Type:** family style (serif, sans, mono, script), weight, case, colour, position, and size as cap height over
  frame height, measured on a still: a capital 54 px tall in a 540 px still is 10%. Give each type role its size.
- **Colour:** the grounds and accents as hex estimates, and how they change across the film.
- **End card:** what the last frames hold (logo, line, link) and when it lands.
- **Borrow ideas:** concrete, timed and numeric ("hold the plain-ground title 2.4 s before the first cut", not "use
  bold type").
- **Uncertainty:** every unseen stretch you didn't look at, text you couldn't read, and anything you inferred
  rather than saw.

The honesty rules:

- **Cite frames for every claim.** Each `at` lists the frames that show the claim. What no frame shows is not a
  claim: look closer, or put it in `uncertainty`.
- **Sound comes only from the measured `sound` section.** You may refer to what it measured (loudness, hits,
  silences, tempo, cuts on hits). Never describe music, a voice-over or effects from what the pictures show.
- **Never quote speech**, or guess it from lips. Captions burned into the picture are on-screen text: quote them as
  text, without saying anyone speaks them.
- **Credit the original post.** For a posts.design film, wherever you share the breakdown or quote from it, name
  the brand, the author and the post's link (`retake-video get <film>` gives them). The report names them for you.

## 4. Validate

Run `retake-video validate <film>`. On exit 1 it lists every problem with its place in the draft
(`breakdown.beats[2].at[1]`). Fix every one in `draft.json`, then run `validate` again. Fix the cause: a time that
isn't a frame you were shown becomes the listed frame that shows the claim, or a still you fetch with `frames`.
Repeat until it exits 0 with `valid: true`; it then writes the checked breakdown.

## 5. Review (only with `--review`)

When your person asks for a review (`--review`, "check it", "double-check the claims"), do this after `validate`
passes. Go through the draft claim by claim: reopen every frame its `at` cites and check the claim against it: the
text letter for letter, the sizes, the colours, what is where, what moves. Fix what is wrong, move what no frame
supports to `uncertainty`, and run `validate` again until it passes. Tell your person what you changed.

## 6. Report

Run `retake-video report <film>`. It writes `report.md` in the film's folder and prints its path. Give your person
that path and a few lines: the hook, the number of beats, the end card, and the main uncertainty. For a
posts.design film, name the brand, the author and the post's link.

## Long films: helper agents

For a film with more than 5 scenes or over 60 s:

1. Run `retake-video frames <film> <scene>` yourself, one scene after another, for every scene with an unseen
   stretch, before any helper starts. Helpers run no `retake-video` commands: two `frames` runs at once can drop
   each other's stills from the record of frames you may cite.
2. Split the scenes into consecutive groups of about 3 to 5 scenes or 30 s. Start one helper agent per group, all
   at once, each on your own model: pass your model explicitly rather than leaving the default, so a test of one
   model stays that model.
3. Brief each helper with: the task file's path, this skill file's path (to read sections 2 and 3), its scenes and
   their time range, and its frame files (sampled and fetched). It opens every one of them and returns, as text,
   beats covering exactly its time range, and its notes on type, colour, on-screen text, borrow ideas and
   uncertainty, each with its `at`. It writes no files. If it needs a closer look at a scene, it says which; run
   `frames` there and send it the new stills.
4. You write the one `draft.json`: join the helpers' beats end to end, and write the summary, structure, hook,
   type, colour, end card and acts across the whole film. Open the frames you cite for the hook and the end card
   yourself. Then carry on from step 4: you run `validate`, the review if asked, and `report`.
