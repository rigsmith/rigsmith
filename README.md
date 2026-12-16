# rigsmith

A Go monorepo housing a family of convention-first, zero-runtime-dependency CLI
tools and the shared engine they're built on:

One Go module — `github.com/rigsmith/rigsmith` — with the binaries under `cmd/`
and the shared engine under `core/`:

| Path | Binary | What it is |
|---|---|---|
| [`core/`](core/) | — | `github.com/rigsmith/rigsmith/core` — the shared engine: semver, changeset parsing, the release planner (cascade + grouping), the plugin contract, the built-in ecosystem adapters (.NET, Node, Go, Rust), and `pathmap` (cross-OS path resolution). No external dependencies. |
| [`cmd/rig/`](cmd/rig/) | `rig` | The convention-first dev launcher (run/build/test/format across .NET, Node, Go, Rust), plus parallel worktrees and **stackspaces** (`rig stack`) — your app and the repos you have forked, fused into one history. Keep one seed repo as the manifest home for local setup and CI; initial adoption of an existing seed requires matching root files. If they differ, set up from that seed in a fresh directory and reconcile; see [Stackspaces](site/rig/stack.md). Successor to the .NET/Node [`rig`](https://github.com/JohnCampionJr/rig). |
| [`cmd/changerig/`](cmd/changerig/) | `changerig` | The lean changeset tool: the lifecycle (init → add → status → version) isolated from release orchestration. Its `commands` package (under `internal/changerig`) is reused by shiprig. Aliased `changeset`. |
| [`cmd/shiprig/`](cmd/shiprig/) | `shiprig` | The release front door: everything changeRig does, plus publish/tag/pre orchestration. Successor to [net-changesets](../net-changesets). |
| [`cmd/clauderig/`](cmd/clauderig/) | `clauderig` | Sync your Claude Code setup (config, skills, session history) across machines via a private git repo, with cross-OS path correction, complete staged-text secret scanning, Git byte preservation, and transcript chunking (on for new configurations). Restore checks that recreated memory links resolve inside the selected folder and skips links pointing outside it. See [docs/CLAUDERIG-DESIGN.md](docs/CLAUDERIG-DESIGN.md). |
| [`cmd/codexrig/`](cmd/codexrig/) | `codexrig` | The same idea for the Codex CLI: sync `config.toml`, `AGENTS.md`, skills, prompts and rules across machines via a private git repo, with cross-OS path correction (including the absolute paths Codex writes as TOML table KEYS), TOML-aware field-level redaction, and several Codex logins side by side, each in its own `CODEX_HOME`. Session rollouts are opt-in and are never rewritten. See [docs/CODEXRIG-DESIGN.md](docs/CODEXRIG-DESIGN.md). |
| [`cmd/brewrig/`](cmd/brewrig/) | `brewrig` | Keep several machines on the same Homebrew software — and the same versions of it. Each machine publishes what it deliberately installed (`installed_on_request`, not the dependency closure) to a private git repo; the union is installed everywhere. It never uninstalls to make machines match: the one exception is a package you deliberately removed elsewhere, offered one prompt at a time. darwin/linux only — Homebrew has no Windows. See [docs/BREWRIG-DESIGN.md](docs/BREWRIG-DESIGN.md). |

`codexrig global trust` and `codexrig project trust` approve only exact current
codexrig commands in the requested scope. Both show every approved, refused, or left-alone
command, also with `--json`; outdated commands require reinstalling, and foreign
hooks require review in Codex itself.
Global trust approves only sync hooks; project trust approves only the guard.
After upgrading, `codexrig doctor` checks hooks Codex lists from the current
working directory, including inline or nested legacy approvals; it does not
scan approvals in other repositories. Unrelated hooks have no trust warning; missing sync hooks
still warn and offer installation.

`rig stack pull -n` previews cursor and upstream movement without changing the stackspace. Setup operations (`init`, `add`, `rm`, `setup`) and offline seed directory exports refuse dry-run; seed publication previews without cloning or pushing; `wire` and `doctor --fix` report without writing. `ci`, `ci-guard`, and `deps` (including `--publish`) refuse dry-run; `home` is read-only.

`rig stack ci --topic <name>` tests all recorded topic PR heads together; see [stack CI](https://rigsmith.dev/rig/stack#testing-a-complete-topic).

`rig stack edge pack lib --number 42` reconstructs a committed stack manifest
and fork trackBranch, then renames, versions, packs and verifies carried .NET fixes
under your publishing ids. `--seed` selects a manifest home; `--here` always
marks output unpublishable. `rig stack edge status [member]` reports carried fixes,
freshness and retirement evidence; `rig stack released` previews switching back
to public ids. Packing writes artifacts and provenance, never pushes a feed.
`rig stack edge ci --seed acme/stackspace@main --member lib --number 42 --report edge.json`
builds and tests without credentials; a fresh `--number 42 --publish edge.json` job re-verifies
packages and pushes with the key named by `edge.pushKeySecret`. Both jobs require
the same trusted `--number`. Put the key in the `edge-publish` environment’s
secrets, with deployment limited to the default branch. Tip
publishing requires `--allow-tip-publish`. Third-party dependencies and assembly
names use the build report’s evaluation claims.
See [Edge builds](site/rig/stack.md#edge-builds).

`rig stack edge init lib` checks setup, runs a temporary unpublishable pack,
writes `.github/workflows/stack-edge.yml` at the stackspace root, commits only
that file and publishes the configured manifest home. Every write, commit and
outward setup action requires terminal confirmation; there is no `--yes`.
It creates or updates default-branch-only `edge-publish` in the publishing repo
and sets its missing environment secret from stdin or `--push-auth`, never
overwriting it. Repository-secret copies are reported for you to delete.
`rig stack doctor --edge` checks the same facts without repairing them; `-n`
skips packing and prints setup plans. Commit other root edits before seed
publication, and select a reviewed rig release in the generated workflow.

On .NET, `rig stack wire` emits source signals for swapped siblings and their
transitive PackageReference closure, propagated through evaluated ProjectReferences,
keeping unreachable siblings absent.
See [source signals](site/rig/stack.md#source-signals-from-the-net-overlay) for static package-condition
and preview limitations. SDK changes that erase reference candidates fail with
`RIGSTACK001` instead of silently dropping guarded code or tests.

These binaries are single, statically-linked Go executables — the north-star
property: no .NET runtime, no Node, installable via `curl | sh` / Homebrew /
winget / Scoop on any machine John roams onto. Every release builds the tools
for macOS, Linux, and Windows, on x86-64 and Arm64 alike — except `brewrig`,
which is macOS and Linux only because Homebrew does not run on Windows.

Scheduled upstream checks: `rig stack canary` tests tips and reports cursor PRs
or failure issues through separate build and publish jobs. See the
[stack guide](https://rigsmith.dev/rig/stack).

### Adopting an upstream PR

`rig stack edge adopt lib https://github.com/acme/Lib/pull/412` brings someone
else's PR into `stack-pr-adopt-lib-412`, rooted on the member's import commit, with
its change merged onto the cursor. The PR must target the member's tracked upstream
branch; another base is refused before fetching. Conflicts and different existing topic
content refuse; identical content is a no-op. `--dry-run` creates no branch,
and member names complete. Merge the topic into the integration line, add the
exact `adopted` entry printed by the command, then run
`rig stack propose lib --track-only`. Adopt never writes the manifest or pushes.
`edge status` and `edge ci --report` warn in text and JSON when the PR head moves;
CI records `adoptedMoved: [{pr, pinned, head, warning}]`. Builds retain pinned
content and release/retirement verdicts are unchanged. See
[adopting a PR](site/rig/stack.md#adopt-someone-elses-pr).

## Status

**At parity — ported 2026-06-11/12.** The shared engine, both CLIs, and the
release orchestrator are built and tested at functional parity with the two
.NET source projects (see [docs/FEATURE-PARITY.md](docs/FEATURE-PARITY.md) for
the feature audit and [test-parity.md](test-parity.md) for per-suite test
coverage). Behavior is pinned by a cross-implementation golden corpus
(`core/testdata/parity/`, 22 scenarios verified against live Node @changesets
and the live C# binary). [claude-questions.md](claude-questions.md) records
the decisions made along the way.

### What works today

`changerig add` and `shiprig add` write explicit YAML bumps. Conventional
types and scopes use [Changesets metadata](site/changerig/lifecycle.md#type-and-scope)
supported by `@changesets/parse` 1.1.0 and later. Existing files still work.

```sh
# in any polyglot monorepo (.NET / Node / Go / Rust):
changerig init                              # create .changeset/
changerig add -t feat -p my/pkg -m "…"      # write a changeset (interactive without flags)
changerig status --verbose                  # show the pending release plan
changerig status --since main               # only what this branch adds (its changesets and commits)
changerig version                           # bump versions + write CHANGELOG.md, with dependency cascade
changerig version --changelog --since main  # preview this branch's changelog entries; writes nothing
changerig version --ignore pkg              # leave a package out of this run (as changeset version --ignore)
changerig version --only pkg                # version only this release group; the rest wait for a later run
changerig version --yes --release-as pkg=2.0.0   # release a package at an exact version (CI)
changerig version --yes --release-as pkg=0.1.0   # first release of an unpublished version on disk (changelog, no bump)
changerig ui                                # interactive bubbletea menu
shiprig packages list --json                # read-only release package inventory
shiprig publish                             # registries + tags (idempotent, confirm-gated on a TTY)
shiprig release                             # the configurable step pipeline (.changeset/release.jsonc)

rig info                                    # what rig discovered
rig secrets / rig secrets ci NAME...        # the Doppler project + configs .rig.json names; a CI job's pinned fetch steps
rig build / test / run / format             # the right native command for the detected ecosystem
rig verify [--stale-only]                   # build+test+run, then prove the artifacts were built together
rig coverage --min 80 / kill / doctor / cd  # the dev-loop verbs (see cli/README.md for all)
rig copy ../snapshot [--git]                 # detached copy of the tree (skips node_modules/.git; --git keeps history)
rig worktree new feat/x                     # sibling checkout for working on a branch alongside

# your app and its forked libraries fused into one history, each still leaving as itself (private repos: just `gh auth login`):
rig stack setup                             # a fresh clone of a stackspace: engine, members, overlay
rig stack init                              # scaffold rig.stack.jsonc; run again to import
rig stack status / pull [repo]              # what upstream did, where each topic's PR is, and taking it
rig stack propose some-lib read-timeout        # ALL of some-lib's changes → stack/read-timeout, PR-ready
rig stack propose some-lib read-timeout --from read-timeout   # one topic, rooted on the import and merged into this integration line
rig stack propose some-lib --track-only        # refresh trackBranch after pull; no proposal or PR
rig stack push my-app                       # → your own repo, fast-forwarded, history intact
rig stack pack some-lib                     # its packages, built here where siblings resolve from source
rig stack propose some-lib read-timeout --dry-run   # what would go to your fork, touching nothing
rig stack push my-app --dry-run             # what would go — target, branch, commits — touching no remote
```

Changerig and shiprig discovery exclude packages under any repository-relative
`testdata` path segment; names such as `mytestdata` remain eligible. `paths` and
per-ecosystem `sourcePath` still narrow discovery, and ignored packages remain
visible in `shiprig packages list --json`.

Owned-member push compares content with upstream, so squash/rebase merges already
containing the work leave nothing to push. New commits remain separate on a safe
upstream base; ambiguous history is refused. Push verifies fast-forward ancestry locally
and never forces an update. `--dry-run` uses the same delivery plan.

For GitHub Actions, use `rigsmith/stack-action@fcae919e5eb7036b81b94ad2b5977d5a77648128 # v1.0.0`
(full SHA recommended; `@v1` is the moving major tag).

`rig stack ci` requires exactly one of `--seed acme/rigstack-app@main` or
`--manifest stack/rig.stack.jsonc` and builds a member checkout with sibling sources in a temporary
stackspace. Its action verifies release downloads and reports trusted history
cache reuse and commit/filter provenance; `cache-history: 'false'` disables
bundle reuse. See [stack CI](site/rig/stack.md#testing-a-member-pr-in-its-stackspace) for the read-only,
no-secret fork PR setup and cache trust limits.

`rig stack deps` checks topic PR dependencies against upstream merge states and
manifest cursors; `rig stack status` shows the same chain. See the
[stack dependency guide](site/rig/stack.md#stack-topic-dependencies) for recording
edges, publishing statuses, and enabling scheduled refresh.

For .NET stackspaces, `rig stack released app lib --package Acme.Lib` checks
published NuGet commit ancestry and previews a return to packages. `--apply`
edits a clean tree after confirmation. See [the stack guide](site/rig/stack.md).

With `publishPrefix` or `publishesAs`, select the original public `--package` id.
Released renames the consumer's republished reference and bumps its version,
using that referenced id for guard and pin checks. It refuses plans that would
leave other republished ids of the sibling behind.

Transitive package migrations verify a published delivery dependency with
`--via-package`/`--via-version`. Use `rig stack status --releases` to opt into
release discovery; ordinary status performs no additional registry checks.

Scheduled NuGet release migration uses `rig stack released --report` and a
separate `--publish` job to open or update a reviewed back-to-packages PR on the
member. The publisher reloads a trusted `--seed`, re-verifies ancestry/delivery
and derives edits from current default-branch blobs without running repo code.
Copy `examples/github-workflows/stack-released.yml`; repeat trusted package,
feed, version and warning selections in both jobs. npm and deeper transitive
chains remain unsupported. See [the stack guide](site/rig/stack.md#scheduled-return-to-packages) for permissions and review limits.

The release engine — changeset parsing, the dependency **cascade** (a dependent
is patch-bumped when its dependency releases), **linked/fixed/lockstep**
grouping, version bumping, and changelog rendering — is a faithful port of
net-changesets and is exercised end-to-end by `changerig version` across all four
ecosystems (`examples/demo` is a ready-made polyglot repo to try it on).

**Changelog generators are pluggable**: the built-in renderer dogfoods the same
JSON contract external plugins speak; `examples/plugins/changeset-changelog-changelogen`
is a Node reference plugin producing changelogen-style output. Set
`"changelog": "<plugin>"` in config to swap it in.

See [Stackspaces](site/rig/stack.md) for early `RigStackAvailable_<id>` availability properties, source build signals, member imports, evaluation timing, and the observed CI warning guard (`rig stack ci-guard <project>`).

## Design

- [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) — module layout, the shared-core boundary, how `rig` and `shiprig` relate.
- [docs/PLUGIN-PROTOCOL.md](docs/PLUGIN-PROTOCOL.md) — the one extension mechanism (subprocess + versioned JSON) for both ecosystem adapters and changelog generators, and why built-ins dogfood it.
- [docs/FEATURE-PARITY.md](docs/FEATURE-PARITY.md) — exhaustive feature-by-feature parity audit of rigsmith against net-changesets and rig (.NET + Node).
- [docs/GITHUB-ACTIONS.md](docs/GITHUB-ACTIONS.md) — the two composite Actions: `release` (the version-PR/publish loop) and `require-changeset` (the per-PR gate — comment + block, no hosted bot). **Built** (`.github/actions/`). For releasing, [rigsmith/shiprig-action](https://github.com/rigsmith/shiprig-action) is the recommended successor, and what rigsmith itself uses.
- [docs/BEST-PRACTICES.md](docs/BEST-PRACTICES.md) — a field guide in three parts: the engineering patterns this codebase embodies, how to contribute (worktree/PR discipline, commits, releases), and how to get the most out of the tools.

## Building

```sh
go build ./...          # single module (github.com/rigsmith/rigsmith)
go test ./...           # core has full unit tests
go build -o bin/shiprig ./cmd/shiprig
go build -o bin/rig ./cmd/rig
```

### Installing the stable binaries from source

To build the real, named binaries (`rig`, `clauderig`, `shiprig`, `changerig`)
from the working tree and put them on your PATH — so the tools resolve each
other the same way a released install does:

```sh
rig source-install      # or: go run ./scripts/source-install
```

This installs to `${RIGSMITH_INSTALL:-$HOME/.local}/bin` (the same prefix as the
`curl | sh` release installer). Tools are discovered from `cmd/`, so a new
`cmd/<tool>` installs automatically. Use this when you want stable binaries; use
`<tool>-dev` (below) when you want them to recompile on every run. On Windows,
the installer requests administrator access only when the chosen destination is
protected.

### Running a dev build alongside the installed binaries

To dogfood the tools from source without disturbing a globally installed
`rig`/`shiprig`/etc., install `<tool>-dev` launchers — they run the working tree
via `go run` and coexist with the stable binaries:

```sh
rig dev-install         # or: rig run dev-install, or: go run ./scripts/dev-install
```

This writes `rig-dev`, `shiprig-dev`, `clauderig-dev`, … to `~/.local/bin` (sh
wrappers on macOS/Linux, `.cmd` on Windows). Each recompiles the current source
on every run, so edits take effect with no reinstall. The launchers are
discovered from `cmd/`, so a new `cmd/<tool>` gets one automatically. On
Windows, the installer requests administrator access only when the chosen
launcher directory is protected.

`rig dev-install` works because rig surfaces helper `main` packages committed
under `scripts/` (e.g. `dev-install`, `source-install`) as bare `rig <name>`
verbs — the Go counterpart to how it exposes a Node repo's `package.json`
scripts. (In a multi-module workspace it also surfaces `scripts/`- or `cmd/`-located
mains listed in `go.work`.) These verbs are exact-match only (excluded from
prefix-matching) and never shadow a built-in.

## Credits

Two projects worked out how to run several Claude accounts from one machine
before rigsmith did. `clauderig account` and `clauderig desktop` are independent
Go implementations, but the ideas — and several of the hard-won details — are
theirs:

- **[claude-swap](https://github.com/realiti4/claude-swap)** by
  [realiti4](https://github.com/realiti4) (MIT) — the multi-account model for the
  Claude Code CLI, and its safety mechanisms: process detection before a swap,
  `security -i` writes that keep secrets out of argv, and the round-trip backup
  of the displaced credential. Later work of theirs we adopted deliberately, and
  credit inline at the code: cooperating with Claude Code's own OAuth refresh
  locks (their PR #167), refusing to capture from inside an isolated session
  profile (#190, #205), and writing *through* a symlinked `~/.claude.json`
  rather than over it (#201). `docs/CLAUDE-SWAP-REVIEW.md` is our full review of
  that project — what we took, what clauderig already covered, and what we
  chose not to build.
- **[guise](https://github.com/siddhjagani/guise)** by
  [siddhjagani](https://github.com/siddhjagani) — the per-profile model behind
  `clauderig desktop`: rather than move a Claude Desktop session between
  accounts, give each account its own permanent `--user-data-dir` and launch the
  app against it. Including the macOS launch mechanism (`open -n -a Claude.app
  --args --user-data-dir=…`), which detaches the app from the calling terminal.
  clauderig adds Windows support and the integration with its account store; the
  reasoning is in `docs/CLAUDERIG-DESKTOP-PROFILES.md`.

Independently: the release engine is a faithful port of **net-changesets**, which
is itself a .NET port of [changesets](https://github.com/changesets/changesets).


Claude hook writes preserve unrelated handlers, including commands that merely mention
`clauderig`. Ownership requires the exact event, matcher and installer-shaped command;
only explicitly known historical plans are migrated or removed. Unknown lookalikes
are reported with their command and left untouched. Project/local install, uninstall
and doctor fixes refuse settings symlinks escaping the resolved repository or targeting
global settings; symlinked checkout paths remain supported. Malformed hook structures
are refused, JSON numbers retain their precision, and diagnostic controls are escaped.
