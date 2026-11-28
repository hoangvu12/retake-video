---
name: launch-video-direction
description: Direct a launch video beat by beat from real launch videos on posts.design or video files - the hook, each beat with what is on screen and its timing, type, colour and the end card. Use when someone is planning, scripting or storyboarding a launch video, product film, demo video, teaser or announcement video, or wants to know how a launch video on posts.design is directed.
argument-hint: "<your product and a length>"
---

# Launch video direction

Adapted from posts.design's launch-video-direction skill (https://github.com/posts-design/mcp/tree/main/skills/launch-video-direction), MIT License, Copyright (c) 2026 posts.design. Changed to run on the retake-video command-line tool. The full notice is in `LICENSE` beside this file.

You plan your person's launch video from real launch videos that fit their product. `retake-video`, a command-line
tool on their machine, searches posts.design's library and breaks a film down locally; every reference carries its
source. Your person can also hand you video files as references.

Every `retake-video` command prints JSON on stdout. On exit 1, read the `error` there and the line on stderr, fix
what it says, and run the command again. Other stderr lines are notes for your person (an expired login, say): pass
them on in a sentence.

## 1. Start

Run `retake-video doctor`. If the command isn't found, tell your person to install it
(`go install github.com/hoangvu12/retake-video@latest`), then stop: don't answer from memory. If `ok` is false, a
check names a missing program with its `install` command: offer to run it. The `node` and `hyperframes` checks don't
matter here. No posts.design login is needed: signed out, a search gives its first page, which is enough here. If
your person wants longer lists, they copy their posts.design cookie and run `retake-video login --cookie`, which reads
it from the clipboard; never ask for the cookie in the chat.

You need the product (what it is, who it's for), the target length, and what they can film: the product's UI, a person
on camera, or neither. If something is missing, ask in one message; if they'd rather you go ahead, say in one line what
you assumed.

## 2. Find references

If the person's brand is in the library, its own earlier launch videos come first: `retake-video search --brand <brand>
--video` (the brand becomes a search word, so keep only items whose `brand` is theirs; none means it isn't in the
library). When you know the brand's slug on posts.design, `retake-video gallery brand <slug> --video` lists its page
instead. Then search for films that fit with `retake-video search <words> --video`, and up to two more phrasings as
separate searches, one after another; keep the five best across them. Each item has a `title`, `brand`, `url` and
`durationSeconds`, and a search gives its `total` and how the site read the words (`interpretation`). A weak match
doesn't count: when the library has nothing close to part of the plan (say, a founder talking to camera), say so
rather than borrowing from a weak match.

Read the breakdown of the two or three closest with `retake-video breakdown <link>`: timed beats, hook, type, colour
and the end card, each tied to a still, with the film's `url` and `sourceUrl`. If `breakdown` returns needs-writing,
follow the `breakdown` skill to write and validate it, then run `breakdown` again. Writing one takes a while: when
several are needed, hand each film to a helper agent on your own model and read their checked breakdowns. The
closest reference, the one the plan follows most, needs its checked breakdown (`state: ready`): its beats and type
are what the plan copies. The others may get a lighter read from `scenes` and `frames` stills (scenes, hook, beats,
type and end card); say in the plan which references had a checked breakdown and which only a read. To see one
move up close, `retake-video scenes <link>` lists the scenes and `retake-video frames <link> <scene>` writes one scene
as stills (`frames[].path`, a quarter second apart); look closer only at a move you will borrow.

For a reference you only want to glance at, `retake-video get <link>` gives its caption, author, dates and source,
and `retake-video frames <link> 1` shows its first seconds as stills. If your tools can show images, look at them; if they can't,
say you haven't seen them.

## 3. The plan

Write the hook, the caption and the script first, then the beats:

- **Beat by beat, with timings:** what is on screen, any on-screen text, and what each beat is for (hook, proof,
  feature, call to action). The first second earns the second second. When the person's length is shorter than the
  reference you follow, keep its beat order, compress it, and say so in the plan.
- **Type, colour and background,** and **the end card:** the product name, the one line and where to go.
- **Borrowed moments:** for each idea taken from a reference, its time range and what changes ("0.0-1.6 s, the dashboard
  instead of the phone").

Keep it original rather than a copy of one reference. Check that the hook lands in the first two
seconds with the sound off, that the moment they'd keep if the film were half as long comes early and gets the most
time, that every word and interface detail it depends on reads at phone feed size, and that the end card names the
product, the line and where to go. Say which checks pass in the plan and which the person can only check after
posting. Use their real product,
footage or UI in the plan, never a drawn stand-in, and list any fact you assumed about the product for them to confirm.

Cite every reference with its posts.design link and its original source (a file reference by its name).

## Notes

- Run `retake-video` commands one after another, not all at once.
- Breakdowns describe sampled stills and name the stretches they never saw (`unseen`): never claim to have watched a
  video, and don't describe an unseen stretch.
