---
sidebar:
  order: 8
---

# Screenshots and files

In a [`rux serve`](serve.md) thread, Claude can't show you its screen, so it has two commands to show you things.

## Screenshots and files

Claude in a guest is told (via `--append-system-prompt`) that you can't see its screen, and has two
commands for showing you things. Both upload over the runner listener with the thread's token, and
files are stored in `~/.rux/threads/ID/assets/` and shown inline in the thread:

- `rux screenshot URL [--mobile] [--height N] [--caption TEXT]`: headless Chromium (installed with
  `sudo apt-get` on first use), then shared.
- `rux share FILE... [--caption TEXT]`: any file up to 25 MB. Images and videos show inline, and
  anything else (PDFs too) is a download. Shared files are served sandboxed, so one opened directly
  (an SVG, say) can't run script.

Each shared file gets a name of its own (`NNN-name`), so two shares never replace each other. A
thread's shared files (shares, screenshots, attachments and reported results) may take 1 GB
together, and all threads' 20 GB; `rux serve --files-per-thread` and `--files-total` change that.
A file over either is refused, and the error says which limit and how full it is.

Images Claude opens with its Read tool also show up in the thread.

## Attaching files to a message

You can attach any file to a message: an image, code, a log, a PDF, a CSV, a zip. In the web app use the
clip (the `+` on a phone, where the picker offers Files as well as Photos), paste or drop. In the TUI and
`rux agent`, type `/attach PATH…`, or paste or drop the file on the terminal, which pastes its path.
Before you send, the composer lists what's attached. The web app shows a thumbnail for an image and a chip
with type, name and size for anything else, each with ×. The TUI shows one `▤` line per file, `/detach N`
removes one and `/detach` (or `ctrl+c` on an empty prompt) removes them all. In the conversation, the sent
message shows images inline and other files as chips. A chip opens the authority's copy, kept with the
thread's shared files in `~/.rux/threads/ID/assets/`. The TUI lists the files under the message.

The agent gets every file saved in its guest, under the runner's state directory as
`attachments/MESSAGE-ID/NAME`. The message ends with a note giving each file's path, name, type and size,
so the agent can read the files with its own tools. Names are sanitised: the directory part is dropped,
characters outside `A-Za-z0-9._-` become `-`, and a second file with the same name gets `-2`. What else
the agent gets depends on its engine:

| Engine | Images (PNG, JPEG, GIF, WebP up to 5 MB) | PDFs | Anything else |
| --- | --- | --- | --- |
| Claude Code | inline, as image blocks | inline as document blocks up to 10 MB; larger ones by path only | by path only |
| Codex, the rux harness | by path only | by path only | by path only |

At most 20 MB per message goes inline. Anything past that, and any file whose bytes don't match its
image type, goes by path only.

Limits, checked in the apps first and again by `POST /api/threads/{id}/messages`: **10 files per
message, 25 MB per file, 50 MB per message**. A request body over that answers 413. The body is
`{"text", "files": [{"name", "mime", "data"}]}`, with `data` as base64. `mime` is optional: the
authority falls back to the extension, then to sniffing the bytes. The older `images` field is still
taken, the same as `files`. The web app scales big images down to about 2000 px before sending, as it did
before. The TUI sends files as they are.
