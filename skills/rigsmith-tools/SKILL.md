---
name: rigsmith-tools
description: >
  Use the rigsmith CLI family — rig (convention-first dev launcher: build/test/run/
  format/lint/typecheck/coverage/kill/worktree across .NET, Node, Go, Rust),
  changerig (changesets), shiprig (releases/publish), clauderig (sync Claude Code
  config across machines + worktree/PR guard), codexrig (Codex CLI config sync +
  several logins side by side), and brewrig (Homebrew packages and versions across machines). Invoke whenever the work involves
  building/testing/running/formatting a project, managing changesets or changelogs,
  cutting or publishing a release, setting up npm/crates.io/NuGet trusted publishing (OIDC, NUGET_USER) or a release workflow, creating worktrees/branches, syncing Claude Code or Codex CLI
  setup, reviewing scoped Codex hook trust, switching or running a different Codex login, keeping two Macs' Homebrew
  packages or versions in sync, finding or reopening a past Claude Code or Codex session, or working across several
  forked repos fused into one history (`rig stack`), publishing a manifest home, safely refreshing trackBranch after a pull, preparing and publishing edge builds through separate credential-free build and trusted publish jobs under republished NuGet ids, and checking edge retirement, switching consumers from republished/edge package ids back to the original public ids,
  adopting upstream PRs as import-rooted edge topics, setting up edge publishing with interactive confirmation and checking its shared facts with doctor --edge,
  setting up a seed locally or in CI, reading a member's .rig-stack pointer, stack CI warning guards, speculative topic PR testing, topic PR dependencies, scheduled NuGet release migration PRs,
  or .NET source signals (STACK_*, RigStackSource_*, RigStackAvailable_*, RIGSTACK001),
  or secrets in Doppler (running tests or releases that need secrets, `doppler run`, a GitHub Actions secrets fetch, DOPPLER_TOKEN, a publish key or signing credential),
  or signing and notarizing a Velopack macOS app (Developer ID cert, notary profile or API key, entitlements, signing without the login keychain),
  or updating the rigsmith tools themselves or checking whether they are current (`self-update`, `self-update --check`) —
  even if the user names a raw
  tool (go/dotnet/npm/cargo) instead of rig.
allowed-tools: Bash(rig:*), Bash(rig-dev:*), Bash(changerig:*), Bash(changeset:*), Bash(shiprig:*), Bash(shiprig-dev:*), Bash(clauderig:*), Bash(clauderig-dev:*), Bash(command -v:*), Bash(which:*)
---

# rigsmith tools

A family of convention-first, zero-runtime-dependency CLIs (single static Go
binaries). The same verb works in any ecosystem — each tool detects the repo and
runs the right native command, sharing one project-detection engine.

| Tool | Role | Reach for it when |
|------|------|-------------------|
| `rig` | dev launcher | building, testing, running, formatting, worktrees, branches |
| `changerig` (alias `changeset`) | changesets | recording a user-facing change, bumping versions, writing CHANGELOG |
| `shiprig` | releases | publishing to registries, tagging, the release pipeline |
| `clauderig` | Claude Code config sync + guard | syncing `~/.claude` across machines, worktree/PR discipline |
| `codexrig` | Codex CLI config sync + accounts | syncing `~/.codex` across machines, running or switching Codex logins |
| `brewrig` | Homebrew sync across machines | keeping two Macs on the same packages/versions, "what's installed on my other Mac" |

**First, confirm they're installed:** `command -v rig`. If missing, install from a
rigsmith checkout with `rig source-install` (stable binaries) or `rig dev-install`
(recompile-on-run `*-dev` launchers), or `curl -fsSL https://rigsmith.sh | sh`.
If a stable binary is absent but a `*-dev` one exists, use that (`rig-dev`, etc.).

## Why these over running the native tool by hand

Reaching for `rig build` instead of `go build ./...` / `dotnet build` / `npm run
build` is not just a shortcut:

- **One verb, every repo.** No remembering which ecosystem you're in or its flags.
  The same `rig test` / `rig coverage --min 80` works in .NET, Node, Go, and Rust.
- **Shared, correct detection.** Root anchoring (`.rig.json` > solution/workspace
  manifest > git root), `exclude` globs, and `defaultProject` are resolved once and
  shared by every verb — a hand-typed command skips all of that.
- **Env layering done right.** `.env`/`.env.local` < ambient < `.rig.json env` <
  command, applied consistently. Hard to reproduce by hand.
- **Things that are genuinely fiddly by hand:** coverage gates with in-process
  cobertura→HTML for .NET (`rig coverage --open`), killing dev processes by
  port/pattern (`rig kill`), and the version-cascade + changelog rendering that
  `changerig version` owns (see below). Don't reimplement these inline.

When unsure how a repo builds, run `rig info` first — it prints the discovered
root, primary ecosystem, `.rig.json`, per-ecosystem dev commands, and packages.

## rig — the inner dev loop

```sh
rig info                      # what rig discovered — run first when unsure
rig build | test | run | format | lint | typecheck
rig coverage --min 80 --open  # tests behind a coverage gate, open the report
rig watch test                # re-run a verb on change (also: rig w t, prefix-match rig cove)
rig kill --port 5173          # kill dev processes by project / pattern / port
rig add <pkg> | remove | outdated | upgrade   # package management, native per ecosystem
rig install | ci | clean | rebuild            # restore / clean / rebuild
rig doctor                    # environment checklist (SDK pins via global.json)
rig cd <fuzzy>                # print a project dir (pair with a shell wrapper)
rig -n build                  # --dry-run: print the command, don't run it
rig -q build                  # --quiet: hide the `→ command` echo
```

Worktree & branch management (used by the PR-discipline workflow below):

```sh
rig worktree new <branch>     # sibling checkout + new VS Code window (alias: rig wt)
rig worktree list | open | rm | prune
rig branch list | rm | prune  # local branches (alias: rig br; --gone for gone-upstream)
rig prune                     # one sweep: reap merged worktrees, then their branches (alias: tidy)
```

`rig` needs **zero config**. An optional `.rig.json` (JSONC, repo root) supplies
only what can't be inferred — read `rig config path` / `rig config get <key>`, and
write with `rig config set` (comment-preserving).

### Secrets (Doppler)

A repo that keeps its secrets in Doppler says so once in `.rig.json`:

```jsonc
"doppler": { "project": "foxcraft", "dev": "dev", "ci": "ci", "release": "release" }
```

Then `rig build | test | run | rebuild | verify | watch | coverage | publish` and
every custom command or package script run under `doppler run -p <project> -c <dev>`
— the `→` echo shows it, `-n` prints the wrapped line. Format, lint, installs and
housekeeping are never wrapped.

- **Never bypass it to "make the test run".** If rig refuses because the doppler
  CLI is missing or signed out, tell the user to run `doppler login` (the error
  says so). `--no-doppler` exists for a run that genuinely needs no secrets; using
  it to get past a refusal turns a loud failure into tests that skip and pass.
- Never call `doppler` yourself without `-p` and `-c`: a bare `doppler run` only
  works after `doppler setup` in that exact folder, and every git worktree is a new
  folder.
- `rig secrets` shows the project, each context's config and whether the CLI is
  signed in; `rig info` has the same section.
- **CI:** `rig secrets ci NAME...` prints the job steps — a token check, the fetch
  (`dopplerhq/secrets-fetch-action` pinned by commit, no `inject-env-vars`), and a
  guard that fails the job when the token reads the wrong config or any NAME is
  empty. Each step that needs a secret then takes only that one:
  `env: NAME: ${{ steps.doppler.outputs.NAME }}`. Never put secrets in a job-level
  `env:`, and regenerate the steps rather than editing them. In CI rig wraps
  nothing. Generated agentic workflows (`gh aw`, `*.lock.yml`) are left alone.
- Never print, echo or log a secret's value — not to check it is set, not in a
  dry run. Check presence (`[ -n "$NAME" ]`), never content.

### Before inventing a custom verb — check what already exists

Custom verbs live under `commands:` in `.rig.json`, but reach for one **only after**
ruling out everything built in. A custom name that collides with a built-in verb is
silently ignored anyway, so duplicating one is wasted effort. In order:

1. **Built-in verbs** — `build test run format lint typecheck coverage kill add
   remove outdated upgrade install ci clean rebuild global dlx publish doctor cd
   watch worktree branch prune init config info ui`. One of these usually fits.
2. **Surfaced scripts** — in a Node repo every `package.json` script is already a
   `rig <script>` verb; in a Go workspace, `go.work` mains under `scripts/`/`cmd/`
   surface as bare `rig <name>` verbs. Check `rig info` before adding anything.
3. **Other rig tools** — versioning/release belongs to `changerig`/`shiprig`, not a
   custom `rig` command; Claude-config/worktree chores belong to `clauderig`.

Only when none of the above covers the task, add it:

```jsonc
// .rig.json
{ "commands": {
    "deploy": "./deploy.sh",                    // shell string
    "bench": ["go", "test", "-bench", "."],     // argv
    "open":  { "os": { "macos": "open .", "windows": "explorer ." } }
} }
```

Custom commands honor `--dry-run`, forward extra args, and take `env`/`cwd`/
`description`.

## rig stack — several forked repos in one history

### Scheduled cursor updates

For edge setup, use `rig stack edge init [member]` and check it with
`rig stack doctor --edge`. Both read the same ordered facts. Init performs a
temporary real pack with number 0, writes the root workflow from the embedded
template, commits only that path, then publishes the configured manifest home.
It creates a missing explicit `publishFrom` repo, never the home. Every write,
commit, publish, environment change and fork-workflow disable confirms on a
terminal; there is no `--yes` or non-TTY bypass. The `edge-publish` environment
must permit only the publishing repo's default branch. The push key is an
environment secret, supplied through stdin or `--push-auth`, never argv; init
sets only missing secrets, retries only 5xx up to three times and verifies fresh
metadata. Report repository-secret copies for the user to delete; never delete
them yourself. Commit other root edits before seed publication, and select a
reviewed rig release in the generated workflow. `-n` prints plans and skips the
temporary pack and all repairs. Init prints manifest edits and consumer
`nuget.config` mapping; it never writes inside a member.

Use `rig stack canary --seed acme/rigstack-app@main --report canary.json`
in a read-only job, then `rig stack canary --seed acme/rigstack-app@main
--publish canary.json` on a fresh trusted runner with `contents: write`,
`pull-requests: write`, and `issues: write` on the manifest home repository.
Never give upstream build code the write token.
The composite CI action remains unchanged; scheduling and the security boundary
belong to the calling workflow. See `examples/github-workflows/stack-canary.yml`
and the scheduled canary section of `docs/STACK-DESIGN.md` for batch, member,
attribution and preview policies.

For carried .NET fixes needed before upstream releases, use `rig stack edge
pack <member>` with a committed manifest containing `edge.<member>`, the member's
PR `fork`, `trackBranch`, and `publishPrefix` / `publishesAs`. It reconstructs the
committed manifest (or explicit `--manifest` / `--seed`) and fork trackBranch in a
temporary tree, then renames, versions, packs and verifies. Other members stay at
recorded cursors. Refresh trackBranch after pull with `propose --track-only` from
the integration line. `--upstream-tip` merges onto current upstream; a conflict
prints inconclusive and the pull/resolve/track-only remedy, then skips packing
and clears stale top-level package files, writing `edge-pack.json` with
`status: "inconclusive"`,
both commits and remedy. With `-n`, it only prints the outcome and leaves existing
output untouched. Both success and conflict cleanup preserve unrelated files and
all subdirectories. Successful pack reports have `status: "packed"`.
`--number` defaults to unpublishable 0; pass a run number explicitly.
`--here` always marks output unpublishable and refuses reconstruction flags.
`-n` reports the static id/version plan without building or changing output;
`-o` selects output (default `dist/`). `edge-pack.json` includes per-member provenance and pack
verification expectations; RepositoryCommit is the track commit built.
Cross-member package dependencies are refused. Pack never pushes a feed.
Use `edge status [member]` (`--json` available) for carried PR release evidence,
unproposed content, freshness, newest edge version and retirement. Private feeds
needing credentials report can't check. Use `rig stack released` to preview
returning consumers to public ids; it refuses a single-package plan that leaves
another republished id of that member, so migrate those together manually.
For CI, use `rig stack edge ci --seed acme/stackspace@main --member lib
--number 42 --report edge.json -o edge-out` in a job with no credentials. It
reconstructs, wires, runs `--build` / `--test` (default `rig build` / `rig test`),
and packs. Upload the report and packages. On a fresh runner without caches or
project execution, use `--number 42 --publish report/edge.json -o report/edge-out` with the
same seed/member and required trusted `--number`. Use the CI run number in both
jobs; a report claiming another number is refused. Configure `edge-publish` with
a deployment-branch rule limited to the default branch. Store the key as an
environment secret, never a repository secret, and remove any repository copy.
Only that command receives the environment variable named by
`edge.pushKeySecret`. It re-proves ids, version, feed, size, member dependencies
and fork ancestry. Packed ids must be a non-empty subset of the publisher’s
text-only allowed ids; SDK-implied test projects can be omitted. Its own NuGet
sibling-id list is authoritative, even with non-.NET siblings. It re-verifies
packages/hashes and checks feed monotonicity before
HTTP push. Third-party dependency versions and assembly-name expectations remain
build-job evaluation claims; do not claim that the publisher independently proves
them. Inconclusive reports exit 0 and must skip publishing. Tip reports require
`--allow-tip-publish`; the workflow ships with this off. Copy
`examples/github-workflows/stack-edge.yml` and select a reviewed rig release.
See `site/rig/stack.md#edge-builds` for limits.

A **stack workspace** fuses upstream repos you maintain forks of into one git
history, each under its own directory (`pty-core/`, `term-core/`, …). A change
spans them in one commit and the build compiles against source; each project
still leaves as an ordinary PR to its own upstream. `rig.stack.jsonc` at the
workspace root names the repos.

```sh
rig stack setup [seed]                  # explicit seed opts into a manifest home; no arg preserves config
rig stack seed [dir]                    # export root files, or retry configured home publication with no dir
rig stack seed --publish acme/rigstack-app@main   # opt in and publish root-only commits
rig stack ci --seed acme/rigstack-app@main --member app # isolated committed-checkout CI
rig stack ci --manifest rig.stack.jsonc --member app # alternative committed manifest
rig stack ci-guard app/App.csproj       # observed .NET build warning policy
rig stack released <member> <sibling> --package <id>  # verify release; preview switching republished ids back to public ids
rig stack deps [--publish]              # check topic dependencies; optionally post statuses
rig stack deps --seed acme/rigstack-app@main [--publish] # read proposals from seed
rig stack home [pointer-file]           # read a member's .rig-stack reference
rig stack status                       # each repo's cursor vs its upstream tip
rig stack pull [repo]                  # take upstream's new commits (all repos by default)
rig stack send <repo> <new-branch>     # ALL that repo's changes → a branch on the fork
rig stack propose <repo> <b> --from <topic>  # ...or one topic branch (needs trackBranch)
rig stack init                         # scaffold the manifest; run again to import
rig stack edge pack <member> --number 42 # reconstruct trackBranch; rename, version, pack, verify
rig stack edge status [member]        # read carried fixes, freshness and retirement evidence
rig stack edge init [member]          # confirm each setup action; no non-TTY bypass
rig stack doctor --edge               # read-only setup facts; -n skips temporary pack
rig stack edge ci --seed acme/stack@main --member lib --number 42 --report edge.json # no credentials
rig stack edge ci --seed acme/stack@main --member lib --number 42 --publish edge.json # fresh trusted runner
rig stack pack <repo>                  # build that member's packages HERE (overlay in effect)
rig stack doctor --fix                 # install the josh engine if missing
```

A manifest home is a small seed repo holding the manifest, README and root
overlays. Use the same seed reference for local setup and CI: owner/repo@ref
means GitHub, while URLs and existing local paths are also accepted. For local
publication use a bare repo or a branch that is not checked out. Do not combine
a seed directory with --publish. Private seed access needs Git credentials
(a workflow-configured token in CI).

Pull publishes committed root updates even when no member moved; propose
publishes after recording its branch, or defers if the manifest was already
dirty. Publication uses an independent clone, never fused objects. If the seed
moved, reconcile separately; if access or publication fails, local work is kept.
A post-pull publication failure returns non-zero and explicitly says the local
pull succeeded. Retry with rig stack seed once the problem is fixed.

**You are usually working inside one.** Detect it: a `rig.stack.jsonc` at the
git top level, or directories that match its `repos` keys. If so:

- **Commit across projects freely.** That is the point — one commit may touch
  `pty-core/` and `term-control/` together. Do not split it "so each repo gets
  its own commit"; `send` does that split for you, correctly.
- **Never `dotnet pack` / `npm pack` a member by hand, and never from a checkout
  of a proposed branch.** Cross-member references resolve through the build
  overlay, which only exists here; a bare checkout's restore fails, sometimes
  with no message at all. Use `rig stack pack <repo>`.
- **Never `git push` from the workspace.** Let rig manage the seed home; it
  holds several rewritten upstream histories fused together. Work leaves through
  `rig stack propose` (a fork you contribute to) or `rig stack push` (a repo of
  your own, marked `owned`) — never through git directly.
- **Keep the worktree clean** before `init` and `pull` — they refuse a dirty tree
  anywhere, because an import stages everything and would swallow stray edits.
  `propose` is narrower: it refuses only uncommitted changes **under the member
  being proposed**, since those are the ones that would silently not be in what
  you send. Unrelated edits elsewhere do not block it.
- **Relay what `propose` says about pins.** It ends by naming any package the
  member gets from a sibling in the stackspace rather than from a feed. Those
  are the pins a plain checkout of the proposed branch cannot restore — so if
  someone is about to build or pack that branch outside the stackspace, that
  note is the answer to the failure they are about to hit. Do not treat it as
  an error: it is the normal shape of a stackspace proposal.

### CI and source-aware code

Use `ci` to build/test a committed member checkout against sibling sources in a
temporary stackspace; keep plain-clone CI too. Exactly one of `--seed` or
`--manifest` is required: seed accepts owner/repo@ref, URL, scp or a local path;
manifest reads a committed checkout file. CI never adopts or publishes a home
and never infers the seed from a member's `.rig-stack` pointer. Seed hosts obey
`--allowed-hosts`; private seeds use configured Git credentials and can be
unavailable to fork PRs. Summary/provenance records the sanitized seed and commit.
`stack deps --seed <ref>` reads proposal records from the same source; it is
exclusive with explicit `--manifest` and uses the same host allowlist.
For CI, `--member` selects the prefix (otherwise origin matching), `--build`
and `--test` run bash commands from it. `--upstream-tip` opts out of recorded
cursors; `--cache-history=false` disables trusted history reuse. Exit codes are
10 setup, 11 wire, 12 build, 13 test.

`--topic <name>` (action input `topic`) tests every open proposal PR head in
that manifest topic together. Missing, closed, untrusted or known conflicting
PRs fail setup. Head repositories must match declared fork/upstream repositories.
Use read-only `pull_request` jobs without secrets: code from every participating
PR runs. Name the job `stack topic`; the check covers only its triggering PR,
so run it in each member and rerun after sibling heads move. Topic mode disables
shared caches in the action and cannot combine with upstream-tip. See the
[stack guide](https://rigsmith.dev/rig/stack#testing-a-complete-topic) for trust,
cursor and provenance semantics. No merge train is installed.
The scrubbing guarantee applies to `rig stack ci --topic` and its Git, seed,
init, wire, guard, build and test subprocesses. The action skips its later
`rig stack deps --publish` step for topic runs so it cannot reintroduce a token
on that runner after untrusted code executes. Non-topic dependency reporting
still receives `GITHUB_TOKEN`; run any required topic dependency publication
in a separate fresh trusted metadata-only job.
Topic mode also needs `pull-requests: read` alongside `contents: read` to
read private PR metadata in the job's own repository. A job's `GITHUB_TOKEN`
does not gain access to private sibling repositories from these permissions.
Private sibling PRs need separately authorized metadata access; without it,
lookups are unavailable ("could not check") and topic setup fails rather than
testing a reduced set. Do not expose a broader token to PR build commands.
Topic CI removes token environment variables before children run and refuses
persisted checkout HTTP extraheaders; set `persist-credentials: false`. Use a
reviewed immutable seed (`--seed acme/stack-policy@<full-commit-sha>`, action
input `seed`) for an independently trusted proposal set. Topic tokens are scrubbed
before seed cloning too; use a public seed or separately prefetched local seed
for private policy, with preparation credentials removed before the build.

Use `ci-guard <project.csproj>` for an observed .NET build: the member's own new
warnings fail except declared stack-only warnings or existing tolerances;
sibling warnings remain visible and non-fatal unless `--strict`. Unattributed
NU/MSB infrastructure warnings fail closed. `ci --guard-project` replaces only
the build step; the separate test command has its own build policy. Guard the
test project and use `dotnet test <project> --no-build` with matching outputs.

Use `deps` to check committed topic `dependsOn` edges after proposals, merges or
cursor updates. `--publish` posts statuses only to PR head SHAs in
`GITHUB_REPOSITORY` (a member upstream). Pending/unavailable dependencies are
reported without failing the command; denied writes warn. It installs no sweep.

For .NET source-only APIs, use compile-time `#if STACK_ACME_CORE`: this assembly
includes that sibling's source directly or transitively. `RigStackSource_*`
properties exist only in targets after `RigStackSourceSignals`.
`RigStackAvailable_*` is early and stack-wide, suitable for project-file
conditions; it must never guard source-only APIs. `-p:UseStackSources=false`
disables swaps and all these signals. `RIGSTACK001` is a hard failure when SDK
reference preparation loses candidates: update rig or use a compatible SDK;
do not suppress it and silently omit guarded code/tests. See
[source signals](https://rigsmith.dev/rig/stack#source-signals-from-the-net-overlay)
for naming, conditional-reference limits and incremental/no-build behavior.

The published composite `rigsmith/stack-action@fcae919e5eb7036b81b94ad2b5977d5a77648128 # v1.0.0`
(full SHA recommended; `@v1` moves) accepts `seed` or `manifest` (exactly one), `member`,
`rig-version`, `rig-sha256`, `allowed-hosts`, `build`, `test`, `guard-project`,
`strict`, `dependencies`, `topic`, `upstream-tip`, `cache-history`, and `cache-packages`.
Seed-mode history/package keys include a hash of the seed reference and the
run ID/attempt and job ID/matrix index so partial restores can save updated bundles; both caches remain
disabled for fork PRs. Dependency reporting accepts the seed too.
Pin rig and reviewed action SHAs. Use ordinary `pull_request`, read-only contents,
and checkout `persist-credentials: false`; never execute PR code under
`pull_request_target`. Optional status publication needs `statuses: write`.
See [action inputs and cache policy](https://github.com/rigsmith/stack-action)
and [CI guidance](https://github.com/rigsmith/rigsmith/blob/main/docs/GITHUB-ACTIONS.md).

Dry runs: `ci`, `ci-guard`, `deps` (even without `--publish`), setup writers and
offline seed exports refuse `-n`; `home` is read-only. Seed publication previews
without cloning/pushing, retaining local safety checks. See the
[dry-run contract](https://rigsmith.dev/rig/verbs) before previewing other verbs.

### Adopting someone else's upstream PR

Use `rig stack edge adopt lib https://github.com/acme/Lib/pull/412` for a foreign
PR. It validates the upstream and requires the member's tracked upstream branch
as the PR base before fetching. It reads GitHub, fetches only the PR head from its
head repository, and merges its change onto the member's cursor tree. The topic
`stack-pr-adopt-lib-412` has the member's import commit as its only parent, preserving
the import's root and sibling trees. The member name prevents collisions across
upstreams with equal PR numbers; characters Git refs forbid are escaped.
Keep cursor history available locally.
Conflicts refuse: the PR needs rebasing onto the cursor or importing by hand as
a topic. An existing identical topic is a no-op; different content refuses
overwrite. Preserve or rename the old topic before adopting an updated PR.
`--dry-run` writes no branch; member names complete.

Relay the printed next steps: merge the topic into the integration line, add the
exact printed `{ "pr": ..., "commit": "<full SHA>" }` to `edge.lib.adopted`, then
run `rig stack propose lib --track-only`. Adopt never writes the hand-authored
manifest, merges, proposes or pushes. If a head moves past its pin, `edge status`
warns per item in text and JSON, and `edge ci --report` prints the same warnings
and records `adoptedMoved: [{pr, pinned, head, warning}]`. Neither blocks a build
or publish; that decision belongs to the user. Re-run adopt to update the topic, merge it, and
update the pin. The warning changes no release state or retirement verdict;
builds keep using pinned content. Do not replace adoption with a build-time PR
merge list.

### Four different things called "branch"

Read this before touching a manifest or writing a `propose` command. They are
unrelated to each other, and they live in three different repositories:

| | What it is | Where it lives |
|---|---|---|
| `upstreamBranch` | the branch of **upstream** a directory follows — what `pull` takes, what `propose` roots on | the manifest, per repo, default `main` |
| `<new-branch>` | a branch **you create on your fork** for one change — the pull request | the `propose` argument, named per change |
| `branchPrefix` | what `propose` prepends to that argument, default `stack/` | the manifest, workspace-wide or per repo |
| `--from <topic>` | a branch **of the stackspace itself**, holding one in-flight fix | your local stackspace; `stack-pr-<name>` by convention |
| `trackBranch` | a branch **of your fork** holding everything the prefix carries, so a rebuild is not short | the manifest, per repo; rig writes it when `--from` or `--track-only` is used |

A manifest never names the branch `propose` creates, because that is a property
of the change rather than of the project. (`branch` is the old name for
`upstreamBranch` and is still read.)

The two prefixes are deliberately different spellings: `stack/` is a pull
request **on your fork**, `stack-pr-` is work in progress **here**.

### Sending work upstream

```sh
rig stack send pty-core read-timeout -m "Fix the read timeout"
# → pushes stack/read-timeout: one commit on your fork, rooted on upstream's
#   tip, containing only that project's files at their real un-prefixed paths.
#   Open the PR from the fork.
```

**It sends the whole prefix, not the change you have in mind.** The branch carries
everything the stackspace holds for that project — including a fix already waiting in
another pull request, whose changes would then show up in this one too. Fine while one
thing is in flight, wrong as soon as two are.

Keep each in-flight fix on its own **topic branch of the stackspace**, rooted on the
commit that imported that member; `main` merges them and stays the fused line you build
and test. Then propose one at a time:

```sh
git switch -c stack-pr-reader-wedge <the import commit>   # recommended naming
# ...fix, commit...
git switch main && git merge stack-pr-reader-wedge
rig stack propose term-core reader-wedge --from reader-wedge
```

A topic rooted on the import holds upstream plus its own change and nothing else, so
its tree is what upstream should see — no patch to replay, nothing to fail to apply as
histories intertwine. A topic branched off another unmerged fix contains it too, and
`propose` reports the commits it is sending so you see that. `stack-pr-<name>`
is a convention, not a rule: an exact branch name always wins, the conventional one is
the fallback.

`--from` requires `trackBranch` in the manifest, and keeps that branch current with the
whole divergence — a topic is only part of it, and `init` rebuilds from it, so without
that a rebuild (CI included) would silently build without the fixes you left out.
Before `propose --from`, check out the integration line containing the topic: the
topic must be an ancestor of HEAD, and dry runs refuse too. After a pull, use
`rig stack propose <member> --track-only` to refresh just trackBranch without
re-proposing a stale topic. It requires trackBranch, a clean prefix, a cursor equal
to upstream tip, and every recorded topic still present locally to be an ancestor
of HEAD. It ignores deleted topics, records only the integration ref, opens no PR,
and changes no proposal records. An exact tree and single-parent match on the fork
is a no-op. It supports `--dry-run` and cannot combine with `--from`.
`rig stack status` says when `propose` would send a prefix's whole divergence, and lists the
`stack-pr-*` topics in flight.

Pass the **short name** — `read-timeout`, not `stack/read-timeout`. `send`
prepends `branchPrefix` (default `stack/`) so these branches stay apart from the
user's own work on the same fork — it identifies them, it does not reserve them. A name that already carries the prefix is left
alone, so re-sending with the full branch name still works. The output line
names the branch that was actually created; use that when opening the PR.

A workspace commit touching three projects becomes three `send` calls, one per
project. Sending twice to the same branch **updates** it, so review feedback is
a commit plus a re-send.

`send` **refuses when upstream has moved** past the recorded cursor: rooting a
stale tree on a newer tip would produce a PR that silently reverts whatever
landed in between. When you see that, `rig stack pull <repo>` and send again —
do not work around it.

Full guide: <https://rigsmith.dev/rig/stack>.

### Return to packages

For returning .NET stack members to packages, preview with
`rig stack released <member> <sibling> --package Lib [--version 2.0.0]`.
Require repository commit ancestry proof; missing evidence is not a release.
`--apply` requires a clean tree and interactive confirmation; `-n` previews.
Local preview and apply create no commit, push or PR. Explicitly attribute
StackOnlyWarning IDs with `--warning`; review all refused rewrites and build
with UseStackSources=false.

When a consumer references a sibling's republished id, `publishPrefix` or
`publishesAs` selects its original public id; explicit `publishesAs` wins. The
plan renames `Include`/`Update` back from `You.Lib` to `Lib` alongside the version
bump, removes the guard named from the republished id (`STACK_YOU_LIB`), and runs
pin proof on that republished id. The XML editor supports `Update`, but pin
preflight still refuses `Update` pins. Migration is all-or-nothing per sibling:
if another republished id from that sibling would remain, it refuses and names
what would be left behind; migrate those ids together manually.

Release reads and edits share one file scope: `.csproj`, `.props`, `.targets`
and `.cs`. In Git worktrees, only tracked or non-ignored untracked files count
(`git ls-files --cached --others --exclude-standard`). Projects under `packages/`
are included; gitignored caches are not. `bin`, `obj`, `.git`, `.vs` and
`node_modules` are always skipped. Candidate file and directory symlinks are
refused. Snapshots without Git use a filesystem walk with the same file types
and directory exclusions.

For a transitive stack sibling, use --via-package/--via-version to verify a
published direct package delivers the verified sibling minimum in all nuspec
framework groups. Publish the sibling, then migrate/publish its consumer, then
the application. A failed delivery proof must leave guards in place. Use
`rig stack status --releases` to opt into discovery; default status skips it.

## changerig — changesets (the changelog source of truth)

When a change is user-facing, record it **in the same PR**:

```sh
changerig add -p <pkg> --bump <patch|minor|major> -m "<summary>"   # interactive with no flags
changerig status --verbose       # the pending release plan
changerig version                # bump manifests + write CHANGELOG.md, cascading to dependents
changerig ui                     # interactive menu
```

**Why not hand-edit versions/changelogs:** `version` runs the shared engine —
it parses changeset files, **cascades** bumps to dependents (a dependent gets a
patch bump when its dependency releases), applies linked/fixed/lockstep grouping,
stamps every ecosystem's manifest, and renders `CHANGELOG.md`. Editing version
numbers or changelog entries by hand drifts from this and silently misses
dependents. Let `version` own them.

Use `changerig add -p <pkg> -t fix --scope <tool> -m "<summary>"` for typed
entries. It writes the configured bump now and puts type and scope under
`_` (requires `@changesets/parse` 1.1.0 or newer).

For older parsers, use an untyped command such as
`changerig add -p my/pkg --bump patch --scope - -m "Fix the preview crash"`.
Omit `-t` and any conventional prefix in the summary. `--scope -` disables
scope inference so the file contains no `_` metadata. Keep existing legacy
files intact. Never write bare package lines or `auto` into new files.

Two release behaviors follow @changesets v3.
`version` with no pending changesets **exits 1** (check `status` first in a
script), and a `"private": true` package is **treated as ignored** — never
versioned, and a changeset mixing it with a public one fails — unless the config
sets `"privatePackages": { "version": true }`. An app that is private only to
stay off npm but still releases (an Electron app) needs that key.

## shiprig — releases

Everything `changerig` does, plus publish/tag/pre orchestration. Releasing is
usually CI's job; locally:

```sh
shiprig status | version         # preview / apply the release plan
shiprig publish                  # registries + tags — idempotent, confirm-gated on a TTY (--yes for CI)
shiprig release                  # the configurable step pipeline (.changeset/release.jsonc)
```

Pipeline order: `version → commit → publish → tag → push → release → artifacts`.

**Publishing credentials from Doppler.** With `"release": "<config>"` in the
`.rig.json` `doppler` block, `doppler:NAME` is a secret reference anywhere shiprig
takes one — a publish `auth`, a signing `env` entry, a release var's `secret`. A
var may keep its old keychain lookup beside it as the fallback for a repo that has
not moved yet:

```jsonc
"key": { "secret": "doppler:FEEDZ_API_KEY",
         "os": { "macos": ["security", "find-generic-password", "-s", "feedz-push-jcamp", "-w"] },
         "lazy": true }
```

The keychain runs only when there is no release config. Once there is, a missing
secret fails the release. shiprig prints where each credential came from
(`vars.key ← Doppler owlwatch/release (FEEDZ_API_KEY)`), never the value. In CI a
`doppler:NAME` reference reads `NAME` from the step's environment, which the
generated fetch step supplies.

**Publishing to registries.** Prefer OIDC trusted publishing in CI: no stored
token, and shiprig uses it whenever the job has an OIDC context (GitHub's
`id-token: write`) and no `auth` ref is set (`oidc: "off"` in the ecosystem
block forces a token). Register the workflow once per registry — npm:
`npm trust github <pkg> --file <workflow>.yml --repo <owner>/<repo>
--allow-publish` (npm 11.5.1+); crates.io: crate → Settings → Trusted
Publishing; NuGet.org: account → Trusted Publishing, a policy that must name
the repository and the workflow FILE that publishes. NuGet's exchange is keyed
to the policy creator's username: `dotnet.user` (a name or `env:NAME`), else
the `NUGET_USER` env var. So the shortest NuGet workflow is just:

```yaml
permissions: { contents: write, id-token: write }
steps:
  - uses: actions/checkout@v4
  - uses: actions/setup-dotnet@v4
  - run: shiprig publish --yes
    env: { NUGET_USER: "${{ secrets.NUGET_USER }}" }   # no NuGet/login step, no dotnet.auth
```

With no `dotnet.packageSource` NuGet pushes go to
`https://api.nuget.org/v3/index.json`. Only projects that pack are released:
`<IsPackable>false</IsPackable>` (in the csproj or an inherited
`Directory.Build.props`) keeps a project out, and so does a test project
referencing `Microsoft.NET.Test.Sdk` that doesn't set it. Before a real
release, check with `shiprig publish-plan` (what would ship, and what the
registry already has) or `shiprig publish --dry-run`, which prints the exact
`dotnet nuget push` per package with any source password masked. Full matrix:
`docs/PUBLISH-AUTH-GUIDE.md`.

**Velopack macOS signing (velopack.json `macos`).** Signing happens inside `vpk
pack` at build time, not in the `sign` step. `signIdentity` and `notaryProfile`
name a cert and a `notarytool` profile; `entitlements` is a repo-root-relative
`.entitlements` plist (`--signEntitlements`; without it vpk's permissive default
applies) and needs `signIdentity`. To sign where the login keychain has neither
(CI, a fresh Mac), put the credentials in the velopack signing env instead — no
`.env` file, just names mapped to secret references:

```jsonc
"velopack": { "signing": { "enabled": true, "env": {
  "MACOS_SIGN_P12": "doppler:APPLE_DEVELOPER_ID_CERT_P12",          // base64 .p12
  "MACOS_SIGN_PASSWORD": "doppler:APPLE_DEVELOPER_ID_CERT_PASSWORD",
  "MACOS_NOTARY_KEY": "doppler:APPLE_ASC_PRIVATE_KEY",              // .p8, PEM or base64
  "MACOS_NOTARY_KEY_ID": "doppler:APPLE_ASC_KEY_ID",
  "MACOS_NOTARY_ISSUER_ID": "doppler:APPLE_ASC_ISSUER_ID" } } }
```

shiprig then builds a throwaway keychain, passes it to vpk and the DMG steps with
`--keychain`, and deletes it afterwards; `notaryProfile` must still be set (it
names the profile stored there). The cert and the notary key travel together: a
notary key without the cert, or the cert with `notaryProfile` but no notary key,
is an error (vpk reads both from the one keychain). To
check a signed build without publishing: `shiprig release --only build`, then
`spctl -a -vv -t install <dmg>` should say `source=Notarized Developer ID`.

In a `rig stack` stackspace, `shiprig` stamps no member manifest (the versions go
to `.changeset/versions.json` and `${version.<pkg>}`), and `tag`/`push`/`release`
are skipped automatically — do not add `order` omissions or `--no-git-tag` for
that. `shiprig version --no-stamp` computes and records without writing manifests
anywhere; a MinVer project shows as "no version in the tree" until a release
records one.

> **Do not run `publish` / `release` unless explicitly asked** — they push tags and
> hit live registries. `publish` is idempotent and confirm-gated, but treat it as
> outward-facing: confirm first.

**Resuming a failed release:** use the step it names (`Resume with: shiprig
release --from <step>`), never a later one — a `--from` past it is refused,
because the steps in between never ran (`publish` ships what `build` made).
Don't reach for `--force` to get past that. And never judge a release by a
piped exit code: `shiprig release … | tail` always "exits 0" (that was #419);
use `set -o pipefail` or no pipe.

## Setting up a repo that has no changeset/versioning config yet

If `.changeset/` is absent (no `changerig`/`shiprig` setup), **ask the user which
changelog style they want before running `init`** — it sets `versioning.source` in
config and is awkward to switch later:

- **Changesets (default).** Each PR adds an intent file via `changerig add`; the
  changelog is built from those files. Explicit, reviewable, decoupled from commit
  messages. → leave `versioning.source` unset (or `"changesets"`).
- **Conventional commits.** Changesets are synthesized from `feat:`/`fix:`/… commits
  since the last release; no per-PR file. → set `versioning.source: "commits"`
  (and optionally `versioning.scopes` to map a commit scope to a package).
- **Both.** Union of on-disk changesets and commit-derived ones. → `"both"`.

Then `changerig init` (or `shiprig init`) scaffolds `.changeset/`. Don't assume —
the choice changes the whole contribution flow.

## clauderig — sync Claude Code setup + the worktree guard

Syncs `~/.claude` (config, skills, session history) to a **private** git repo with
cross-OS path correction and secret stripping, and restores it on any machine.


New configs default to chunking on; omitted keys in existing configs mean auto
(follow the repo). For existing backups, upgrade all participating clients before running
`clauderig config set chunkTranscripts true` and `clauderig sync`. The next sync
migrates existing backups; restore reconstructs native JSONL. Set false and sync
to convert back (very large native blobs may exceed host limits), or set auto to
follow the repo. Complete staged-text secret scanning is always on. Set
`redactTranscripts true` to scrub supported signatures from staged conversations —
transcripts, tool results and memory notes — first;
never edit live transcripts to work around a publication refusal.

```sh
clauderig init                   # wizard: private repo, machine name, hooks (SessionStart/Stop/SessionEnd)
clauderig sync                   # snapshot → redact secrets → rewrite paths → commit → push
clauderig restore                # pull → rewrite paths for this OS → merge (keeps local secrets)
clauderig status | doctor        # state / health-check (doctor --fix repairs)
clauderig guide install          # install the CLAUDE.md blocks (worktree discipline + rigsmith-tools)
clauderig mcp list | add <name> <cmd...>   # manage MCP servers (mirrors `claude mcp`)
clauderig desktop list | open <name> | prune [<name>] [--vm|--all] [--dry-run] [--yes]   # Desktop profiles per account; prune reclaims caches / the Cowork VM image / its whole bundle — no name means every profile, and --vm/--all need --yes off a terminal
```

**Why not copy `~/.claude` by hand:** clauderig re-derives project-directory slugs
and path values for the target OS, strips secret-bearing fields before commit (with
a tripwire that fails loudly if one slips), and refuses any remote `gh` can't confirm
is private. A manual copy leaks secrets and breaks paths across machines.

**Relationship to this skill:** `clauderig guide` maintains a *brief, always-on*
"rigsmith tools" block in `CLAUDE.md`. This skill is the *deeper, on-demand*
reference — they complement each other; keep them consistent if you edit one.

### Finding a past session, and reopening it

`~/.claude` holds this machine's Claude Code transcripts. Use clauderig to
list or search local transcripts and the synced backup:

```sh
clauderig recent                 # newest first (24h; --since 7d, --cwd <text>, --account <alias>)
clauderig recent -l              # full ids, plus resume commands per session
clauderig search "<text>"        # by content, in local and synced sessions
clauderig desktop main           # open or bring forward the plain Claude Desktop
clauderig desktop open -i        # pick a recent local session, open it in Claude Desktop
clauderig desktop open <profile> --session <id-or-text>
```

**Never date sessions by mtime.** Restores and copies can reset it, making
"most recent chat" mean "most recently copied". `recent` reads the newest
timestamped record inside each transcript, then sidecar metadata, then the
ledger, and uses transcript mtime only as an approximate last resort when none
has a usable timestamp. Don't hand-roll an `ls -t` over `~/.claude/projects`.

**`desktop open --session` does not import anything itself.** It hands Claude
Desktop a `claude://resume?session=<uuid>` deep link and the app's own handler
reads the transcript — so the transcript has to be in `~/.claude/projects` on this
machine. A session living only in the synced repo must be `clauderig restore`d
here first. With another Desktop instance open (including the plain app or an
unmanaged profile), the command **refuses**: a deep link is routed by scheme
rather than to a window, so the OS would pick which account receives the session.
Quit the others, or pass `--anyway` when any recipient is acceptable.

### Worktree & PR discipline (the `clauderig guard` hook)

In a repo with the guard installed (`clauderig project install`), a PreToolUse hook
enforces:

- **Never use EnterWorktree/ExitWorktree, never `cd` out of the repo root** — both
  move the session's working directory and scramble Claude Code chat history (keyed
  to the folder path). Use absolute paths, `git -C <dir> …`, or a subshell
  `(cd <dir> && …)` instead.
- **Never give a subagent `isolation: "worktree"`, and never `git worktree add`
  under `.claude/worktrees`** — both are denied. Those checkouts are invisible to
  `rig worktree list` and nothing reaps them. Use `rig worktree new <branch>`. A
  subagent without isolation is unaffected, and removing an existing hidden
  worktree is allowed. `clauderig doctor` reports any it finds.
- **Don't write code on `main`/`master`.** Run `rig worktree new <branch>` first — it
  makes a sibling checkout opened in a new VS Code window for review; this window
  stays put. Edit by absolute path, `git -C <worktree> …`, then push and open a PR.
- **Docs/root config may go on the base branch** — `*.md`, `docs/`, `.github/`, and
  top-level config (`*.toml`/`*.yml`/`*.json`, `LICENSE`, `.gitignore`).
- **Override** only when you must change code on base: `export CLAUDERIG_ALLOW_MAIN=1`
  or `touch .claude/allow-main`.

## codexrig — sync Codex CLI setup + several Codex logins

clauderig's sibling for the Codex CLI. Syncs the allowed setup under `~/.codex`
(config.toml, AGENTS.md, skills, prompts, rules) to a
**private** git repo with cross-OS path correction and secret stripping, and
runs several Codex logins side by side.

```sh
codexrig init                    # wizard: optional private repo, hooks, sessions; machine name automatic or --name
codexrig global trust            # required after installing global hooks — see below
codexrig sync                    # capture → redact → rewrite config paths → commit → push
codexrig restore                 # pull → resolve config paths for this machine → merge (keeps local secrets)
codexrig status                  # state, including whether sessions are backed up
codexrig doctor --fix            # health-check and repair supported issues
codexrig recent -l               # recent sessions, with resume commands
codexrig search "<text>"         # find a session by its contents
codexrig mcp list                # which MCP servers survive a restore, and what each needs
```

**Hooks need trusting, and the failure is silent.** Codex will not run a hook
until its hash is recorded in `config.toml`, and it says nothing when it declines.
After any `codexrig global install` or `codexrig project install`, run the matching
`trust`. When Codex's app server is available, `codexrig doctor` checks trust
for user hooks and installed project hooks. For untrusted project hooks it warns
and points to `codexrig project trust`, without offering a fix. A clean doctor
run without the app server is not proof that hooks are trusted.

Trust is scoped to the installer's full plan: global approves only the two sync
hooks; project approves only the guard with the current `guard.Matcher()` tool
matcher. Cross-scope commands, changed matchers, unknown fields (including
`commandWindows`), and execution-field overrides are lookalikes, not ours.
Project trust/install/uninstall refuse symlinks escaping the resolved repo or targeting
global hooks. A marker never authorizes trust. Exact matches need no prompt.

After an upgrade, run `codexrig doctor`: a previously approved lookalike can be
STILL TRUSTED and keep running. Doctor covers only the current working directory's Codex listing, not every
repository. Trusted inline/nested/other-scope lookalikes in that listing fail
doctor; trust exits
non-zero and prints exact manual revocation steps. Stop Codex, remove the
reported `trusted_hash` entry, review/remove the hook, restart and rerun doctor.
Managed approval needs its administrator. Do not suggest an override or a revoke
verb; neither exists. Safe reinstall preserves unrelated handlers and only
repairs recognized current/legacy commands. Arbitrary lookalikes need manual
review; no-op fixes are suppressed. Unrelated hooks have no trust row, but a
machine missing sync hooks still warns and offers installation.

Human hook metadata is terminal-escaped; JSON preserves original strings and
uses arrays, never null lists. All in-scope refusals/lookalikes/existing unsafe
approvals cause non-zero exit; unrelated-only/empty scopes succeed. Reports
include later hooks after write failures. Disabled and unlisted hooks must not
be described as running. File snapshots must agree with the listing and remain
unchanged before writes; command/key/CurrentHash always use one listing, without
a refreshed hash. Codex's incomplete hashing and non-atomic write API remain an
upstream boundary, not a reason to loosen raw-field validation. Unknown future
listing metadata means update codexrig, without revocation advice. Listing
warnings are always surfaced. Invalid project scopes are refused before any
hook classification. Repairs preserve sibling indices where possible and
report unavoidable trust-key moves for review/re-approval.

**Sessions are opt-in.** Enable them during `init` (or with `init --sessions`),
or run `codexrig config set syncSessions true`. Do not tell someone their Codex
history is safe without checking `codexrig status`, which reports the mode.
Cross-machine resume remains unproven; session backup is not a portability promise.

### Several Codex logins

```sh
codexrig account add             # track the login you are signed in as
codexrig account list            # what is tracked, which is live (--json for scripts)
codexrig account run work        # start Codex as that login, in its own CODEX_HOME
codexrig account switch personal # change which login a plain `codex` uses
codexrig account prepare work    # ready that login's CODEX_HOME and print it without launching
```

`run` and `prepare` leave the machine-wide login alone; `switch` changes it and
refuses while Codex is running by default. Use `prepare` when launching `codex`
yourself, and stop if preparation fails:

```sh
codex_home=$(codexrig account prepare work) && CODEX_HOME="$codex_home" codex
```

**Never** copy `auth.json` between machines or accounts by hand — it is the whole
login, it is never synced, and each machine runs `codex login` for itself.

### What codexrig will not do

- It does not translate working directories inside session rollouts. Live rollouts
  are untouched; `redactTranscripts` can scrub secrets from staged copies, and
  `chunkRollouts` can store them as parts. When a directory moved, use
  `codex resume --cd <dir>`.
- It does not add or remove MCP servers — `codex mcp` does that. `codexrig mcp`
  only reports which ones will survive a restore.
- `docs/CODEXRIG-PARITY.md` in the rigsmith repo lists what is built and what is
  not; check it before promising a feature.

## brewrig — keep several machines on the same Homebrew software

darwin/linux only (Homebrew has no Windows).

```sh
brewrig init                  # wizard: name this machine, pick a private repo, first snapshot
brewrig status                # missing here / outdated here / version skew between machines
brewrig apply                 # install what's missing (-n to preview, -y to skip the install prompt)
brewrig sync                  # publish this machine's inventory
brewrig update                # brew update + upgrade, then publish the new versions
brewrig skip <pkg>            # this machine deliberately doesn't want it (--cask for a cask)
brewrig doctor --fix          # health-check; --fix re-clones a broken local clone
```

**It is not a shared Brewfile, and suggesting one is a regression.** Each machine
publishes its own `machines/<name>.json` to a private repo; the union is derived. A
single merged inventory is last-writer-wins and cannot distinguish "not installed
there yet" from "deliberately removed there".

**Read `status` as three separate problems with different fixes:**
`missing` → `apply`; `outdated` → `update`; `skew` (machines on different
versions of the same package) → `update` on whichever is behind. Status also
shows removals proposed from other machines and packages skipped here. Outdated
uses locally fetched Homebrew metadata; `update` refreshes it first. Do not claim
machines match because their package lists match — check skew. For auto-updating
casks, `update --greedy` also upgrades those casks (and may restart apps).

**It never uninstalls just to make machines match.** The sole removal case is a
package deliberately uninstalled elsewhere, offered one prompt at a time and
never in a non-interactive run, even with `-y`. Do not expect `brewrig apply`
piped to a log to remove anything, and never reach for `brew bundle --cleanup`
to "finish the job".

**Only formulae marked `installed_on_request`, plus installed casks, are
published**, never the formula dependency closure and never `brew leaves`
(which drops a tool the moment something else depends on it). A package listed
as `already here as a dependency` is an adoption, not a download.

Config is `~/.brewrig/config.json`; `BREWRIG_HOME` overrides the directory. Do
not fake `$HOME` to test it — Homebrew's own output changes when HOME does, and
it can silently stop reporting third-party tap formulae.

## Quick reference: which tool

- "build / test / run / format it", "what is this repo" → **rig**
- "record this change", "bump the version", "update the changelog" → **changerig**
- "publish", "cut a release", "tag" → **shiprig**
- "sync my Claude setup", "make a worktree", "set up the guard" → **clauderig** / `rig worktree`
- "what was I working on", "find that chat", "reopen it in Desktop" → **clauderig** (`recent` / `search` / `desktop open`)
- "sync my Codex setup", "run or switch Codex logins", "find or resume that Codex session" → **codexrig** (`recent -l` / `search` / `account`)
- "sync Homebrew packages or versions", "what's installed on my other Mac" → **brewrig**
- "update the rigsmith tools", "are they current?" → `self-update` (any tool; it updates the whole family to one release, `--check` only reports). Never run it unasked: it replaces the user's installed binaries

When driving `rig stack push`, use `--dry-run` to inspect the same plan a real
push uses. Squash/rebase merges with identical member content need no push.
New commits remain individual; IDs can change when reparented after a squash.
If rig cannot find a safe tree boundary, pull and reconcile or propose the diff
for review. Never bypass the ancestry refusal or force the upstream branch.
Removing/re-adding a member does not reset unsent work and needs no reset flag.


Claude hook writes preserve unrelated handlers, including commands that merely mention
`clauderig`. Ownership requires the exact event, matcher and installer-shaped command;
only explicitly known historical plans are migrated or removed. Unknown lookalikes
are reported with their command and left untouched. Project/local install, uninstall
and doctor fixes refuse settings symlinks escaping the resolved repository or targeting
global settings; symlinked checkout paths remain supported. Malformed hook structures
are refused, JSON numbers retain their precision, and diagnostic controls are escaped.

For scheduled NuGet return-to-packages PRs, use
`examples/github-workflows/stack-released.yml`, matching the canary's direct rig
invocation and fresh report/publish runners. `stack released --report <file>` is
read-only and exits 0 for `not yet`. Add a trusted `--seed` for publishable reports.
`stack released --publish <file> --seed acme/rigstack-app@main --package Acme.Lib`
reloads member default branches and independently proves ancestry, delivery and
exact edits before proposing a PR. Repeat all trusted feed/version/via/warning
flags and preferably member/sibling positionals in both jobs; never derive them
from artifact data. Do not execute checkout code or reuse build credentials or
caches in the privileged job. Contents/PR write applies to the member repository;
cross-repository workflows need a publish-only token. Re-runs reuse the same PR;
a member already migrated is a no-op. Local `--apply` remains interactive and
confirm-first. Human review and package-mode checks are required. Evidence is
currently fake services and bare repos; hosted real-release validation, npm and
deeper transitive delivery remain undone.
