---
sidebar:
  order: 9
---

# Pull request cards

A GitHub pull request link in a conversation (`https://github.com/OWNER/REPO/pull/N`, or any page of it such as `/files`) is drawn as a card, in the web app and in the TUI (the authority TUI and `rux agent`):

- the repo and `#number`, and the state: **open** (green), **draft** (grey), **merged** (violet) or **closed** (red);
- the title, the author, `base ← head`, `+additions −deletions` and the files changed;
- the head commit's CI checks: passing ✓, failing ✗ and pending ◌ counts and how many were skipped (skipped and neutral, as GitHub counts them), with the failing checks' names;
- the review state (approved, changes requested, review required: GitHub's review decision, or, where the branch doesn't require reviews, the reviewers' latest approvals and change requests) and, while open, whether it merges cleanly or has conflicts;
- when it was last updated.

Tapping the card opens the PR on GitHub. On a phone it's compact (one line of title, no "open on GitHub" label; the whole card is the link). In the TUI it's a bordered block whose last line is the PR's URL, which terminals make clickable.

Cards come from links in your messages and the agents' replies (bare or `[text](url)`, each PR once, up to six per message), and from up to two PRs a `Bash` command printed (`gh pr create`). Issues, commits and the PR list aren't cards, and trailing punctuation isn't part of a link.

An agent can show one deliberately with the [rux ui](rich-ui.md) `PullRequest` component: `{"type": "PullRequest", "props": {"repo": "owner/repo", "number": 38}}` (or `{"url": "https://github.com/owner/repo/pull/38"}`; props written beside `type` work too).

## Where the data comes from

The authority asks GitHub's GraphQL API, one request per PR (state, branches, size, the head commit's check rollup, the review decision and mergeability together), with the GitHub credential it already uses for the repo picker and the guests' git credential helper: `rix credential github` (see [GitHub access](../rix/github-access.md)). The token never leaves the authority: the browser and the TUI only see the summary.

- **Caching**: a PR is kept for 45 seconds; an open one whose mergeability GitHub hasn't worked out yet (it does so after the first ask) for 5, and the card asks once more. A card coming back into view, or the web app coming back to the front (and every minute for the cards on screen), asks again with `refresh=1`, which takes anything older than 10 seconds. Concurrent asks for one PR share a fetch. The TUI asks again for a card drawn a minute after it last did.
- **Rate limit**: when GitHub says fewer than 100 GraphQL points are left (or a secondary limit's `Retry-After`), the authority stops asking until the reset: cards keep what they showed, and new ones are plain with "GitHub's rate limit is used up until HH:MM".
- **Without access**: with no credential (`rix auth github`), `rux serve --github=false`, a PR the credential can't see (private, deleted, SSO), or GitHub unreachable, the card is plain: `repo #number`, why, and the link. A card that had data keeps it when a later fetch fails.

A [friend](sharing.md) watching a shared thread gets cards only for PRs that thread links, or of the thread's own repo; anything else is plain, so a friend can't read the owner's other private repos through the authority.

## API

`GET /api/github/pr?repo=OWNER/REPO&number=N` (or `url=https://github.com/OWNER/REPO/pull/N`; `refresh=1`; for a friend, `thread=ID`) returns a `PullRequest` (`internal/rux/authapi/pr.go`):

```json
{"repo": "rex-agents/r-x", "number": 38, "url": "https://github.com/rex-agents/r-x/pull/38",
 "state": "open", "title": "…", "author": "octo", "base": "main", "head": "feat/pr-widget",
 "additions": 120, "deletions": 7, "files": 5,
 "checks": {"passing": 12, "failing": 2, "pending": 1, "skipped": 1, "failed": ["lint", "test (macos)"]},
 "review": "review_required", "mergeable": "mergeable",
 "updated": "2026-11-30T10:00:00Z", "fetched": "2026-11-30T22:01:00Z"}
```

`state` is `open`, `draft`, `merged` or `closed`, and empty for a plain card, which has `error` instead. `review` is `approved`, `changes_requested`, `review_required` or empty; `mergeable` is `mergeable`, `conflicts` or `unknown` (GitHub is still working it out), and empty once merged or closed. `checks` is absent when the head commit has none. A bad `repo`/`number`/`url` is a 400; everything else is a 200.

Zero counts (`additions`, `deletions`, `files`, `skipped`) are left out. `go test ./internal/rux -run RealGitHub` asks the real GitHub about rex-agents/r-x's own PRs when `RUX_GITHUB_TOKEN_FILE` names a file holding a token (with `RUX_PR_SHOTS=DIR`, it saves screenshots of their cards); without it those tests skip.
