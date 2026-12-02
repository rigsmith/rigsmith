# The release pipeline

`shiprig release` runs a configurable step pipeline defined in
`.changeset/release.jsonc` — the orchestration layer on top of `version`,
`tag`, and `publish`. It's the Go port of net-changesets' release orchestrator.

```sh
shiprig release
shiprig release --dry-run        # preview the interpolated plan; nothing ships
shiprig release --dry-build      # build artifacts locally, publish nothing
shiprig release --local          # run the whole pipeline, but skip every network step
shiprig release --only build,publish   # run just these steps
shiprig release --channels osx-arm64   # build one target channel, not the whole matrix
shiprig release --from commit    # resume at the step a failed release stopped at
shiprig release --yes            # approve every confirm gate (CI)
```

### Resuming a release

When a release stops partway (a step fails, or a confirm gate is declined),
shiprig prints `Resume with: shiprig release --from <step>` and records that
step in the git directory, outside the work tree. A resume has to start there
or earlier: every later step never ran, and later steps can depend on them.
`publish` ships what `build` produced, so resuming "from publish" after a
failure at `commit` would publish packages that were never built.

So a `--from` past the recorded step is refused, naming the steps it would
skip; `--force` skips them anyway. A run that completes clears the record. Any
`--from` run also prints the steps it skips (`--from publish skips: commit,
build`). Runs narrowed with `--only`/`--skip` never clear the record, and
`--local`, `--rehearse` and `--dry-build` neither read nor write it.

## Built-in steps

With no `order` configured, the pipeline runs these steps in order. Any step can
be reordered, disabled, replaced, or have custom steps slotted between them.

| Step | What it does |
|------|--------------|
| `version` | Bump versions + write `CHANGELOG.md` (the shared engine) |
| `commit` | Commit the version/changelog changes (message via `message`) |
| `build` | Build release artifacts — runs early as a packaging preflight so a broken build fails before anything ships |
| `sign` | Code-sign built artifacts in place (desktop ecosystems) |
| `publish` | Push to the native registries (idempotent, registry-aware; a pnpm workspace is packed with pnpm, see [below](#publishing-a-pnpm-workspace)) |
| `tag` | Create the git tags for the released versions |
| `push` | Push commits + tags to the remote |
| `release` | Create the forge (GitHub/GitLab/Gitea) release + upload assets (idempotent) |
| `issues` | Comment on / close issues referenced by released commits (GitHub today) |

`version`, `commit`, `publish`, `tag`, and `push` are command-based (they shell
out to `tool`, default `shiprig`); `build`, `sign`, `release`, and `issues` are
native handlers.

In a [stackspace](/rig/stack) — several upstream repos fused into one history —
the plan looks different without any configuration: `tag`, `push` and `release`
are skipped, because a fused history is never tagged, pushed or released, and
`version` stamps nothing into a member's manifest. See
[Releasing from a stackspace](#releasing-from-a-stackspace).

## `.changeset/release.jsonc`

The pipeline file is JSONC (comments + trailing commas welcome). Top-level keys:

```jsonc
{
  "tool": "shiprig",        // command backing the built-in steps (e.g. "npx changeset")
  "shell": "portable",      // "portable" (default, in-process, cross-OS) or "system"
  "order": ["version", "build", "publish", "tag", "push", "release"],
  "vars": { /* … */ },      // reusable / captured / computed values
  "hooks": { /* … */ },     // before / after / onError around the whole run
  "steps": { /* … */ },     // per-step overrides keyed by step name
}
```

### Per-step configuration

Each entry under `steps` overrides one step:

| Key | Meaning |
|-----|---------|
| `enabled` | `true` / `false` / omit (use default) |
| `if` | A Tengo expression gating the step at runtime — falsy skips it (with a reason) |
| `ecosystems` | Restrict the step to these ecosystems (`node`, `dotnet`, `go`, `rust`, `tauri`, `electron`, `velopack`); skipped if the release has none of them |
| `name` | Display name shown in the plan + output |
| `run` | Custom command(s) — a shell string, an argv array, or a mix |
| `script` | A [Tengo script](#tengo-scripting) action (instead of `run`) |
| `args` | Extra args appended to a built-in step's command (e.g. `["--otp", "${vars.otp}"]`) |
| `message` | Commit message for the `commit` step (default `chore: release`) |
| `paths` | Scope the `commit` step to these paths (`git add -- <paths>`) instead of `git add -A` — keeps unrelated working-tree changes out of the release commit |
| `confirm` | `true` (default prompt), a custom prompt string, or `false` (no gate) |
| `dryRun` | Per-step dry-run behavior: `true` executes in dry-run, `false` hides it, or a command/array to run instead |
| `before` / `after` | Command(s) to run around the step's action |
| `forge` / `forgeURL` | Forge selection for the `release` step ([see below](#forge-releases)) |

A step name that isn't a built-in becomes a **custom step** — add it to `order`
and give it a `run` or `script`.

## Variables

`${...}` placeholders interpolate into commands, hooks, and other vars. Two
families:

**Built-in release variables** (populated from the release plan):

| Variable | Value |
|----------|-------|
| `${version}` / `${tag}` / `${changelog}` | Single-package shortcuts. `${version}` is the **new** (bumped) version for this release |
| `${lastVersion}` / `${nextVersion}` | The pre-bump version, and an explicit alias of `${version}` (for steps that reference both) |
| `${version.<key>}` / `${lastVersion.<key>}` / `${tag.<key>}` / `${changelog.<key>}` | Per-package, keyed by short package address |
| `${versions}` / `${lastVersions}` | Comma-separated `name@version` lists — the new versions, and the previous ones |
| `${tags}` | Array of tags |
| `${releaseUrl.<key>}` / `${releaseUrls}` | Forge release URLs (filled by the `release` step) |
| `${issues}` | Resolved issue numbers from released commits |
| `${env.NAME}` | The merged environment ([see `.env`](#environment-env)) |

`${version}` is the **bumped** version, computed from the pending changesets at
plan time — so it's correct in `--dry-run` and in every step, with no need to
read the new number back out of a manifest. `${lastVersion}` carries the version
the release is moving off (handy for a `v${lastVersion}...v${version}` compare
URL). These also appear on the script `ctx` (`ctx.version`, `ctx.lastVersion`,
`ctx.nextVersion`).

**User-defined `vars`** come in four forms:

```jsonc
"vars": {
  "basePath": "dist/pkg",                 // literal: reusable config, not masked
  "build": "${env.AVALLOY_BUILD}",        // literal: ${env.NAME} expands here too
  "otp": { "command": "op item get npm --otp", "lazy": true },  // captured: stdout, masked, lazy
  "key": {                                // captured, per OS: the same keys a .rig.json command takes
    "os": { "macos": "security find-generic-password -s feedz -w", "linux": "secret-tool lookup service feedz" },
    "command": "cat .feedz-key",          // fallback for an OS not listed (optional)
    "lazy": true
  },
  "token": { "secret": "op://Release/feedz/credential", "lazy": true },  // secret ref, masked
  "channel": { "script": "ctx.version ? 'next' : 'latest'" },   // computed: Tengo expr
  "ver": { "script": "ctx.env.BUILD ? '0.12.' + ctx.env.BUILD : fail('set BUILD')" },  // or refuse
}
```

- **Literal** — a bare string or `{ "value": "…" }`. No side effects, not masked
  (it's config, not a secret) — ideal for paths reused across steps.
  `${env.NAME}` inside it expands from the release environment, exactly as it
  does in a step's command, so a value never reaches the shell unexpanded.
  Commands run from the repository root, so a relative path in a literal is
  relative to that root — for the shell. A tool that resolves paths its own
  way sees something else: NuGet resolves `-p:RestoreSources` and
  `-p:RestoreAdditionalProjectSources` against the *project file*, so
  `-p:RestoreAdditionalProjectSources=${vars.out}` points under the project's
  own directory and fails with NU1301 the first time restore actually opens
  the source. Hand such a tool an absolute path — `$PWD/${vars.out}` — the
  portable shell sets `PWD` to the repository root.
- **Captured** — `{ "command": "…" }`. The command's trimmed stdout becomes the
  value and is **masked** from logs. Add `"lazy": true` to defer it until first
  use (fresh, time-limited secrets like an OTP). A capture that differs by
  machine takes `"os": { "macos": …, "windows": …, "linux": … }` instead — the
  release picks the entry for the OS it runs on, with `command` (when also
  set) as the fallback for one not listed; an OS with neither fails the var,
  naming both. That keeps the portable shell portable: no `sh -c 'if …'` to
  branch by hand. `${env.NAME}` expands inside the capture command too —
  argv list or shell string, `command` or an `os` entry — from the release
  environment, so `["security", "find-generic-password", "-a", "${env.USER}", "-w"]`
  looks up the user rather than the placeholder. And an env var a capture
  command names that the release environment does not set fails the release
  up front, before any hook or step runs — for every captured var the release
  will resolve: the eager ones, and the lazy ones a step in the plan (or a
  hook) refers to — so a masked credential lookup cannot fail late, after the
  build, over a placeholder. A lazy var nothing in the plan references is
  left alone, as it always was; an optional credential behind a disabled
  step stays optional.
- **Secret** — `{ "secret": "op://…" | "env:NAME" | "cmd:…" | "doppler:NAME" }`: the same
  references the [publish `auth` config](#publish-authentication) takes,
  read against the release — `env:NAME` from the [layered environment](#environment-env)
  (so a key that lives only in `.env.local` is found), `cmd:…` through the
  portable shell in the repository with that environment, `op://…` via the
  1Password CLI — and masked. A reference that resolves to nothing fails the
  var rather than handing a step an empty value. `lazy` applies as for a
  captured value. Prefer this for a credential; it is what a credential is for.
  A `doppler:NAME` secret may keep the capture it replaced — see
  [Publishing credentials from Doppler](#publishing-credentials-from-doppler).
- **Computed** — `{ "script": "<tengo-expr>" }` evaluated over the script
  context. Not masked. `fail(msg)` is in scope, so a value that cannot be
  computed — an environment variable that must be set, say — refuses with a
  message of its own instead of leaving a step to trip over an empty value; the
  dry run reports it up front.

## Tengo scripting

A step's action (or a computed var, or an `if` gate) can be a
[Tengo](https://github.com/d5/tengo) script instead of a shell command — a small
embedded language that runs identically on every OS. Steps gate on `if`:

```jsonc
"steps": {
  "publish": { "if": "ctx.version" },     // skip when there's nothing to publish
  "notify": {
    "script": "sh(`echo released ` + ctx.tag); log('done')"
  }
}
```

Available modules/globals: `text`, `fmt`, `math`, `times`, `rand`, `json`,
`base64`, `hex`. Side-effecting helpers, in a step's `script`: `sh(cmd)`,
`cp(...)`, `mv(...)`, `rm(...)`, `mkdir(...)`, `log(msg)`, `fail(msg)`. An
expression — a computed var, an `if` gate — has no side effects and so gets
none of those except `fail(msg)`, which only ever aborts with the message.

The script context `ctx` exposes `dryRun`, `env`, `packages`, `versions`,
`tags`, `issues`, and — for single-package releases — the scalars `ctx.version`,
`ctx.tag`, `ctx.changelog`.

## Cross-platform shell & file ops

`"shell": "portable"` (the default) runs shell-string commands through an
in-process interpreter, so `release.jsonc` behaves the same on Linux, macOS, and
Windows. `"shell": "system"` uses the OS shell instead. Either way, argv-array
commands run directly. The portable shell ships cross-platform builtins —
`cp` (`-r`/`-R`), `mv`, `rm` (`-r`/`-f`), `mkdir` (`-p`) — also reachable from
Tengo as `cp(...)` / `mv(...)` / `rm(...)` / `mkdir(...)`.

## Tag naming

By default the `tag` step names a tag per package:

- **Single-app repo** (exactly one package, non-Go) → `vX.Y.Z` — there's no
  sibling name to disambiguate, so the bare `v` form is used.
- **Multi-package repo** → `<name>@<version>` (the @changesets convention).
- **Go modules** → the module-path form `dir/vX.Y.Z` (or `vX.Y.Z` at the root),
  required for `go get`.

Override it for any repo with `tagTemplate` in the **changeset config** — honored
consistently by the `tag`, `publish`, and forge `release` steps and the `${tag}`
variable, so the release always attaches to the tag that was pushed:

```jsonc
// .changeset/config.json (or .changeset/shiprig.jsonc)
{
  "tagTemplate": "v${version}"          // or "${name}@${version}", etc.
}
```

Placeholders: `${version}` and `${name}`.

### Which packages a tag covers

A template can put several packages on one tag (`v${version}` in a lockstep
repo), and a custom one can make a tag's name say nothing about its package.
Read the packages from shiprig, not from the tag's name:
`shiprig tag --json` prints, on stdout, every tag the run made (or with
`--dry-run`, would make) and every one already there, each with the packages
it covers. The text report goes to stderr.

```sh
shiprig tag --dry-run --json
```

```json
{
  "dryRun": true,
  "tags": [
    {
      "tag": "v1.0.0",
      "action": "would-create",
      "packages": [
        { "name": "@acme/core", "version": "1.0.0", "ecosystem": "node" },
        { "name": "@acme/web", "version": "1.0.0", "ecosystem": "node" }
      ]
    },
    {
      "tag": "v0.9.0",
      "action": "exists",
      "packages": [{ "name": "@acme/cli", "version": "0.9.0", "ecosystem": "node" }]
    }
  ]
}
```

`action` is `created`, `would-create` (`--dry-run`) or `exists` (already
there, skipped), the same words `forge-release --json` uses. A `forgeRelease`
combined tag is listed too, with `"combined": true`. Usually it is a tag no
package has, so it is also `"releaseOnly": true` and lists the packages its
release covers, each of which has a tag of its own: skip it when working out
which packages a run tags. When the combined tag is the packages' own tag (a
lockstep repo with `v${version}` for both), that one entry is marked
`"combined": true` and lists its packages like any other. Combined tags are
reported only without tag events: with `--output` or `$CHANGESETS_OUTPUT`
set, `tag` neither makes nor lists a separate combined tag (nor marks any
entry `combined`), and
`shiprig forge-release` creates and pushes it instead. Ignored packages,
and private ones unless `privatePackages.tag`, are never tagged, so they are
never listed. In a stackspace `tags` is empty and `message` says why. A
failure exits non-zero and still prints the JSON, with `message` saying what
failed and the tags known by then: those made, and those already present.

With tag events (`--output` or `$CHANGESETS_OUTPUT`), a tag several packages
share gets one `git-tag` event per package, the same tag on each, so a reader
that maps events to packages by `packageName` finds every package released.

## Forge releases

The `release` step creates a release on your forge and uploads built assets.
Forge selection lives on that step:

```jsonc
"steps": {
  "release": {
    "forge": "auto",       // auto (detect from origin) | github | gitlab | gitea | none
    "forgeURL": ""         // base URL for self-hosted GitLab/Gitea
  }
}
```

`auto` detects GitHub.com → `github`, GitLab.com → `gitlab`, others need an
explicit value. `none` (or `--git-only`) degrades to tags only — the `issues`
step and forge URLs are skipped. Release creation and asset upload are
idempotent.

### One release per version

By default the `release` step makes one release per released package, on that
package's own tag (`@acme/web@1.2.0`), titled after that tag (a single-package
repo's release on `v1.2.0` is titled `v1.2.0`), with its `CHANGELOG.md` entry as
the notes. A monorepo whose packages always release together can ask for **one**
release instead, with `forgeRelease` in the **changeset config**, where CI that
reads only `.changeset/config.json` sees it too:

```jsonc
// .changeset/config.json
{
  "fixed": [["@acme/web", "@acme/theme"]],   // keeps them on one version
  "forgeRelease": {
    "mode": "combined",          // per-package (default) | combined
    "name": "Acme ${version}",   // the release title; default: the tag
    "tag": "v${version}"         // the release's git tag; default "v${version}"
  }
}
```

In combined mode the release covers every package released at the release
commit (those whose own tag points at `HEAD`):

- **Tag.** The `tag` template, created as an annotated tag at the release commit
  beside the per-package tags, which stay exactly as they are. `shiprig tag`
  (the `tag` step) makes it, so `push --follow-tags` carries it with the rest,
  and `shiprig publish` makes and pushes it with its own tags. The `release`
  step and `shiprig forge-release` make and push it themselves if it's still
  missing, before creating the release. A combined tag that already exists on
  another commit belongs to an earlier release and is refused rather than
  reused, so a template without `${version}` (`"tag": "release"`) works for
  one release only.
- **Templates.** `${version}` is the only placeholder; any other `${…}`, or a
  tag git would refuse (`"Acme ${version}"`, with its space), is an error
  before anything is published.
- **Name.** The `name` template; without one, the rendered tag.
- **Latest.** On GitHub the release is created with `--latest`. GitLab and
  Gitea have no such flag (they treat the newest release as latest), so nothing
  is passed there.
- **Prerelease.** If any released version is a prerelease (`2.0.0-next.1`), the
  release is one (`--prerelease` on GitHub and Gitea; GitLab has no
  prerelease), and it is not marked latest, which GitHub refuses for a
  prerelease.
- **Notes.** Each released package's changelog entry under a `## <name>@<version>`
  heading, in package-name order (the display name where one is set, compared
  byte by byte; the same order per-package releases are made in).
- **Assets.** Every released package's attachable build outputs go on the one
  release, uploaded once each; with `gh` a file of the same name replaces the
  earlier one.
- **Idempotent.** An existing release with that tag is skipped (its assets are
  still re-attached), so a re-run is safe.

`${version}` is the one version every released package shares. If the `name`
or `tag` template uses it and the released packages are on different
versions, shiprig stops before anything irreversible, naming each package and
version: `shiprig release` checks the plan before the pipeline starts, and
`shiprig publish` checks the packages it will tag before touching a registry.
A changesets `fixed` group is how a monorepo guarantees one shared version.
Templates without `${version}` take any mix, though such a tag can be used
only once (see **Tag** above).

### `shiprig forge-release`

The `release` step on its own, for CI that publishes with `shiprig publish` and
then makes the forge releases itself. It releases the packages whose own tag
points at `HEAD` (the ones that publish just tagged), under the configured
`forgeRelease` mode, skips releases that already exist, and attaches no build
assets:

```sh
shiprig publish --yes
shiprig forge-release --json          # --dry-run to preview, with the notes
```

The forge comes from the `release` step's `forge`/`forgeURL` when a release
config exists, else `auto`; `--forge github|gitlab|gitea|none` overrides it.
With `--json`, stdout carries one object and progress goes to stderr:

```json
{
  "mode": "combined",
  "dryRun": false,
  "releases": [
    {
      "tag": "v1.2.0",
      "name": "Acme 1.2.0",
      "packages": ["@acme/theme", "@acme/web"],
      "action": "created",
      "url": "https://github.com/acme/web/releases/tag/v1.2.0",
      "latest": true,
      "prerelease": false
    }
  ]
}
```

`action` is `created`, `exists` (already there, skipped) or `would-create`
(`--dry-run`). `url` is filled where the forge CLI can print it (GitHub).
Nothing tagged at `HEAD` is not an error: `releases` is empty and `message`
says so. A failure exits non-zero with the JSON's `message` saying what failed.
With tag events (`--output` or `$CHANGESETS_OUTPUT`), or `--no-push`, publish
leaves its tags local. Push them before `forge-release` (the caller's own push
of the reported tags, or `git push --follow-tags`): `forge-release` pushes only
the combined tag, which it makes itself since it is no package's event, and a
per-package release on a tag the forge can't see makes the forge create that
tag at its default branch, which may not be the release commit.

## Publish authentication

Per-ecosystem auth and OIDC trusted publishing are configured under each
ecosystem block in `.changeset/config.json` — keyed by **ecosystem id**, which
for npm packages is `node`. An unrecognized key is not an error: the block is
simply never read, so a `"npm"` block configures nothing at all.

```jsonc
// .changeset/config.json
"node":   { "auth": "op://CI/npm/token" },          // 1Password secret reference
"cargo":  { "auth": "env:CARGO_REGISTRY_TOKEN" },   // an environment variable
"dotnet": { "auth": "cmd:op item get nuget --fields apikey", "oidc": "auto" }
```

- **`auth`** takes a secret reference: `op://vault/item/field` (1Password, via
  `op read`), `env:NAME`, `cmd:…` (a command's stdout), or `doppler:NAME` (see
  below). Resolved secrets are masked from logs.
- **`oidc`** is `"auto"` (use OIDC trusted publishing when a CI OIDC context is
  present) or `"off"` (force a token). Supported for npm, crates.io, and
  NuGet.org.
- **`user`** (dotnet) is the nuget.org account NuGet's OIDC exchange is keyed
  to, and the account name sent to a private feed that asks for credentials.
  Like `auth`, it takes `env:NAME`, so a workflow can pass it from a secret; a
  publish over OIDC fails, naming the variable, when it is unset or empty.
  When `user` isn't set at all, the OIDC exchange reads the `NUGET_USER`
  environment variable instead (see the walkthrough below).
- **`packageSource`** (dotnet) is where packages are pushed: a URL or a
  NuGet.config source name. Unset, it is nuget.org's
  `https://api.nuget.org/v3/index.json`.
- **`provenance`** (node) is `"auto"` (default: attest whenever the run is in
  GitHub Actions with an id-token, `id-token: write`), `"always"` (attest or
  fail) or `"off"`. Whenever it doesn't attest, shiprig passes
  `--provenance=false`, overriding an `.npmrc`'s `provenance=true`. npm
  attests only a package published with `access` `public` or one the registry
  already holds as public (shiprig asks it), and only from a public GitHub
  repository: `auto` skips any other, and `always` fails before the upload. It doesn't depend on `auth` or `oidc`: a token publish —
  every new package's first — attests as well. See the
  [publish-auth guide](https://github.com/rigsmith/rigsmith/blob/main/docs/PUBLISH-AUTH-GUIDE.md#npm-provenance).
- **`publishDirs`** are repo-relative globs naming package directories a build
  generates rather than sources anyone checked in — npm binary wrappers built
  from release artifacts, say. They are published, never versioned, and a glob
  matching nothing is not an error, since the directories exist only after the
  build that writes them. Honored by `node`.

Precedence per registry: an explicit `auth` ref wins; otherwise OIDC when a CI
context is present and not turned off; otherwise the ambient environment. See the
[publish-auth guide](https://github.com/rigsmith/rigsmith/blob/main/docs/PUBLISH-AUTH-GUIDE.md)
for the full matrix.

### NuGet.org trusted publishing

1. On nuget.org, under your account's Trusted Publishing, add a policy naming
   the GitHub repository (owner and name) and the workflow file that
   publishes, such as `release.yml`. A push from any other repository or file
   is refused.
2. Store the policy creator's nuget.org username as a repository secret,
   `NUGET_USER`.
3. In that workflow, grant the id-token write permission and pass the secret:

```yaml
permissions:
  contents: write
  id-token: write
steps:
  - uses: actions/checkout@v4
  - uses: actions/setup-dotnet@v4
  - run: shiprig publish --yes
    env:
      GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
      NUGET_USER: ${{ secrets.NUGET_USER }}
```

No config entry, `dotnet.auth`, `NUGET_API_KEY` or NuGet login step is
needed. Only projects that pack are released: an effective `IsPackable` of
false (in the project or an inherited `Directory.Build.props`), or a test
project referencing `Microsoft.NET.Test.Sdk` without setting it, keeps one
out. Before the first real release, check with `shiprig publish-plan` or
`shiprig publish --dry-run`, which prints the exact `dotnet nuget push` each
package would run, with any password in the source URL masked.

## Publishing a pnpm workspace {#publishing-a-pnpm-workspace}

npm publishes pnpm's `workspace:` ranges as written, and no registry can
resolve `"@acme/core": "workspace:*"`. So in a pnpm workspace — a
`pnpm-workspace.yaml` or `pnpm-lock.yaml` in the package's directory or above
it, up to the repository root — `publish` has pnpm pack each package
(`pnpm pack`, which rewrites `workspace:*` to the exact version, `workspace:^`
to `^` it, and so on) and npm publish that tarball. Auth, OIDC, provenance and
the registry are npm's as ever. `shiprig pack` packs with pnpm the same way, so
`--from-pack-dir` sends the same files. pnpm resolves those ranges from the
installed workspace, so run `pnpm install` first, as the build has.

The package's publish scripts run as a directory publish would run them, each
once, in npm's order: `prepublishOnly`, then pnpm pack's own `prepack`,
`prepare` and `postpack`, the upload, then `publish` and `postpublish`. npm
runs none for a tarball, so shiprig runs those three itself, with pnpm's own
pre/post expansion off (`pnpm run publish` would otherwise run `postpublish`
a second time, and a `prepublish` npm doesn't run on publish). Split into
`shiprig pack` and `publish --from-pack-dir`, the same scripts run:
`prepublishOnly` before the pack, since the file is built by then, and
`publish` and `postpublish` after the upload. `ignore-scripts`, in the
environment or an `.npmrc`, turns them all off. A failed `publish` or
`postpublish` fails the run after the upload; a re-run finds the version
published and skips it.

Outside a pnpm workspace (npm, yarn or bun workspaces), a dependency written
with `workspace:` is refused before anything is published, a dry run included,
rather than shipped unresolvable.

### `steps.publish.run` and `shiprig publish` {#publish-run}

A custom publish action (`run` or `script` under `steps.publish`) replaces the
publish step in `shiprig release`. `shiprig publish` doesn't run it: it is the
built-in that action replaces (the step's default action is
`shiprig publish --no-git-tag`), and a custom action commonly calls it in
turn, so running the action from inside it would run it again inside itself.
Run on its own with such an action configured, `shiprig publish` says so and
publishes the built-in way; `shiprig release --only publish` runs the custom
action. Commands `shiprig release` runs carry `SHIPRIG_RELEASE=1`, so a
`shiprig publish` inside a custom action doesn't repeat the note.

## Publishing credentials from Doppler

With a `release` config in the [`.rig.json` `doppler` block](../rig/configuration#doppler),
`doppler:NAME` is a secret reference anywhere shiprig takes one — a publish
`auth`, a `signing.env` entry, a release var's `secret`:

```jsonc
// .rig.json
"doppler": { "project": "acme", "dev": "dev", "ci": "ci", "release": "release" }
```

```jsonc
// .changeset/config.json
"dotnet":  { "auth": "doppler:NUGET_API_KEY" },
"electron": { "signing": { "enabled": true, "env": { "APPLE_ID_PASSWORD": "doppler:APPLE_ID_PASSWORD" } } }
```

On your machine it reads `doppler secrets get NAME -p <project> -c <release>`,
and refuses — naming `doppler login` — when the CLI is missing or signed out. In
CI it reads `NAME` from the step's environment, which the step gets from the
fetch [`rig secrets ci --context release`](../rig/verbs#secrets-ci) writes. A
missing or empty secret fails the release; shiprig never falls back to an empty
value.

A repo moving off the keychain can name both, in a release var: the keychain
lookup runs only while `.rig.json` has no `release` config.

```jsonc
"vars": {
  "key": {
    "secret": "doppler:FEEDZ_API_KEY",
    "os": {
      "macos": ["security", "find-generic-password", "-s", "feedz-push-acme", "-w"],
      "linux": ["secret-tool", "lookup", "service", "feedz-push-acme"]
    },
    "lazy": true
  }
}
```

Once the release config is set, the keychain never runs — a secret missing from
Doppler fails rather than quietly reading the old item. Either way shiprig says
where each credential came from, by name only:

```
    vars.key ← Doppler acme/release (FEEDZ_API_KEY)
    vars.key ← capture command (fallback: no doppler.release in .rig.json)
auth for dotnet: Doppler acme/release (NUGET_API_KEY)
```

No value is ever printed — not in output, not in an error, not in `--dry-run`
(which resolves no credential at all).

## Signing (desktop ecosystems)

Tauri and Electron releases can be code-signed via a `signing` block: build-time
signing through `signing.env` (e.g. macOS `CSC_*` / `APPLE_*` for
electron-builder / Tauri) and post-build signers under `signing.signers` (Azure
Trusted Signing for `.exe`/`.msi`, `rcodesign`/`codesign` for `.dmg`/`.app`).
Artifacts are signed in place by the `sign` step before `release` attaches them.
`--dry-build` previews the signer commands without contacting a signing service.
(Velopack apps sign differently — at `vpk pack` time, configured in
`velopack.json`; see [Desktop apps with Velopack](#desktop-apps-with-velopack).)

A release configured to sign never builds unsigned without being asked. When a
signing secret can't be read — Doppler signed out, a `doppler:NAME` missing from
the release config, an unset `env:NAME` — the `build` (or `sign`) step stops,
naming the variable and how to supply it, on a terminal as in CI. To build
unsigned on purpose, pass `shiprig release --unsigned`: no signing secret is read,
no signer runs, a Velopack app's own macOS and Windows signing from `velopack.json`
is skipped, and the variables `signing.env` names are left out of the build's
environment, so a shell or `.env` value can't sign it either. Each builder's own
switch is set too: electron-builder runs with every `CSC_*` certificate variable
unset, `CSC_IDENTITY_AUTO_DISCOVERY=false`, `-c.mac.notarize=false`, and the
macOS identity nulled for the installed version (`-c.mac.sign.identity=null` from
v27, `-c.mac.identity=null` before), so an identity in its own config can't sign
either; and Tauri
runs `cargo tauri build --no-sign` (which skips the updater's signature too from
tauri-cli 2.9.5; an earlier CLI still signs it, and a failed build says so).
electron-forge has no such switch, so signing set up in its own config still
applies. A `--dry-build` builds unsigned the same way, with one difference: it
still reads the signing secrets, to report any it can't read, so it does reach
your secrets manager or credential helpers; only `--unsigned` reads none. Its
snapshot ships nowhere, so there a missing secret is reported and the rehearsal
carries on.

### Where the release config lives

shiprig resolves the pipeline file from **one** of these locations. If more than
one exists it stops and lists them rather than guessing (a `.json` + `.jsonc`
pair counts as two); with none, the built-in defaults run.

- `.changeset/release.jsonc` · `.changeset/release.json`
- `.changeset/shiprig.jsonc` · `.changeset/shiprig.json`
- `release.jsonc` · `release.json` · `shiprig.jsonc` · `shiprig.json` (repo root)
- a `"shiprig"` (or `"release"`) key inside `.rig.json`:

```jsonc
// .rig.json
{
  "shiprig": {
    "order": ["version", "build", "publish", "tag", "push", "release"]
    // …the same keys as a standalone release config
  }
}
```

- a `"release"` key inside the **changeset config** file
  (`.changeset/config.json` / `changerig.jsonc`):

```jsonc
// .changeset/config.json — one file for both tools
{
  "versioning": { "source": "commits" },
  "ignore": [],
  "release": {
    "order": ["version", "publish", "tag", "release"]
    // …the pipeline; changerig ignores this key
  }
}
```

- the top level of the `SHIPRIG_CONFIG` environment variable, when it has a key
  besides `changeset` (see [config from the environment](#config-from-the-environment))

`shiprig release --config <file>` overrides discovery with an explicit path.

### One file for both tools

shiprig is a superset of changerig, so you can keep **both** configs in a single
file instead of two — it's optional, and existing two-file setups keep working
unchanged. It goes both ways:

- changeset config at the top level **+ a `release` key** (a `config.json`, as
  above), or
- the pipeline at the top level **+ a `changeset` key** (a `shiprig.jsonc`):

```jsonc
// .changeset/shiprig.jsonc
{
  "$schema": "https://rigsmith.dev/schemas/shiprig.json",
  "order": ["version", "publish", "tag", "release"],
  "changeset": { "versioning": { "source": "commits" }, "ignore": [] }
}
```

Both tools read whichever file you choose. If you end up with two files,
`shiprig doctor` flags it and offers to **merge them into one
`.changeset/shiprig.jsonc`**. Defining the *same* config in two places is a loud
error (shiprig never guesses).

### Config from the environment

A CI wrapper that takes settings from its workflow file — the
[shiprig GitHub Action](https://github.com/rigsmith/shiprig-action), say — has
no file to write them to. It passes them in an environment variable instead,
as JSON or JSONC in the same shape as a unified `shiprig.jsonc`:

```sh
SHIPRIG_CONFIG='{"order": ["version", "publish", "tag"], "changeset": {"baseBranch": "trunk"}}'
```

- **`SHIPRIG_CONFIG`** is one more location, not an override. Its `changeset`
  key is a changeset config source, and its other top-level keys (`$schema`
  aside) are a release config source, but only when there is at least one. Each
  half counts against its own kind only: a `SHIPRIG_CONFIG` with just a
  `changeset` key sits happily beside a repo's `release.jsonc`, while one that
  also sets `order` stops with the usual "multiple sources" error naming both.
- **`SHIPRIG_CONFIG_DEFAULT`** has the same shape and fills in only where the
  repo (and `SHIPRIG_CONFIG`) configure nothing, so it never conflicts. Its
  changeset half counts even without the key: `SHIPRIG_CONFIG_DEFAULT='{}'`
  makes an unconfigured repo plan on the defaults, so `shiprig status` exits 0
  instead of "not set up here yet". Its release half applies only when it has
  keys.

Relative paths inside either (a step's `script.file`) resolve against the
workspace root, and a parse error names the variable. A blank variable is the
same as an unset one. With the changeset config from the environment, a repo
with no `.changeset/` folder reads as having no changesets rather than an error,
and `config set` / `config edit` refuse, since there is no file to write.

`shiprig config path` prints `SHIPRIG_CONFIG` or `SHIPRIG_CONFIG_DEFAULT` when
the changeset config comes from one. `shiprig config path --json` reports both
halves for a script, and fails on a conflict or a parse error:

```sh
$ shiprig config path --json
{"changeset":"SHIPRIG_CONFIG","release":"/repo/.changeset/release.jsonc"}
```

Each value is a file path, `.rig.json ("…" key)` style origin, the name of a
variable, or `null` when that config has no source and runs on the defaults.
`shiprig doctor`'s config-layout check looks at the repo's files only.

## Desktop apps with Velopack

A desktop app packaged with [Velopack](https://velopack.io) is a first-class
release unit. Drop a `velopack.json` (or `velopack.jsonc`) next to the project's
manifest and the `build` step produces each channel's binaries + `vpk pack`s them,
wraps the notarized macOS `.app` in a `.dmg` (with a `signIdentity`, signed best-effort;
add a `notaryProfile` and it is signed, notarized and stapled, each step required),
and the `release` step attaches the
installers **and the self-update feed** to the forge release — no `pack.sh`, no
`vpk upload`.

**Velopack is not .NET-only** — `vpk pack` wraps any directory of built binaries,
so the adapter overlays **dotnet, cargo, node, and go**. The base ecosystem is
auto-detected from the sibling manifest (`.csproj` / `Cargo.toml` / `package.json`
/ `go.mod`); version bumps and the changelog are delegated to it, so they work
exactly as for any project in that language. For a **dotnet** base the build runs
`dotnet publish --self-contained` automatically; **every other base supplies a
`build.command`** (see below).

```jsonc
// velopack.json — next to the .csproj
{
  "packId": "MyApp",
  "channels": ["osx-arm64", "osx-x64", "win-x64"],   // each RID = one update feed
  "mainExe": "MyApp",                                  // ".exe" added for Windows
  "icon": { "macos": "app/icon.icns", "windows": "app/icon.ico" },
  "macos":   { "bundleId": "com.acme.myapp",
               "signIdentity": "Developer ID Application: …",
               "notaryProfile": "myapp-notary",        // xcrun notarytool profile
               "entitlements": "app/MyApp.entitlements", // optional; default is vpk's permissive set
               "plist": "app/Info.plist" },            // optional custom Info.plist (NSServices, URL schemes, …)
  "windows": {
    // cross-compiling from macOS/Linux: a custom signer (jsign), {{file}} per binary
    "signTemplate": "jsign --storetype TRUSTEDSIGNING --keystore … --storepass $TOKEN --alias acct/profile {{file}}",
    // building natively on Windows: vpk's native Azure Trusted Signing
    "trustedSigning": { "endpoint": "…", "account": "…", "profile": "…" }
  }
}
```

- **Channels are RIDs.** Each is a per-architecture self-update feed the app
  subscribes to. macOS channels build only on a macOS host; Windows/Linux
  cross-build anywhere — vpk gets the `[win]` / `[linux]` cross directive
  automatically. `--dry-build` packs everything **unsigned** for a fast local
  rehearsal.
- **Build one channel with `--channels`.** By default the `build` step packs
  every configured channel the host can build (on a Mac that includes the
  cross-compiled Windows installer). Narrow it to a subset — comma-separated,
  order doesn't matter — when you only want one installer:

  ```sh
  shiprig release --channels osx-arm64 --dry-build   # just the Apple-silicon .dmg, unsigned
  shiprig release --channels osx-arm64 --only build  # …signed + notarized, at the current version
  ```

  The names must be channels the `velopack.json` declares; anything else is an
  error listing the configured ones, so a typo can't quietly build nothing. On an
  interactive run the plan editor also shows a **Build channels** section under
  the steps — `space` toggles one, `n` narrows to just the channel under the
  cursor — so you can pick without re-running with the flag.
- **Non-dotnet bases use `build.command`.** cargo/node/go have no built-in
  publish-to-directory step, so describe the build. It runs once per channel
  through the shell with `RID`/`CHANNEL`, `OUTPUT` (the absolute dir to fill, which
  vpk then packs), `VERSION`, `RUST_TARGET`, and `GOOS`/`GOARCH` exported — so a
  `cargo build --target $RUST_TARGET` or `go build` needs no RID parsing. Set
  `build.packDir` when the build emits elsewhere (e.g. electron-builder's `out/`).
  Optionally pin `base` to override auto-detection.

  ```jsonc
  // velopack.jsonc — next to a Cargo.toml (Rust app)
  { "packId": "MyRustApp", "base": "cargo", "channels": ["win-x64", "osx-arm64"],
    "build": { "command": "cargo build --release --target $RUST_TARGET && mkdir -p \"$OUTPUT\" && cp target/$RUST_TARGET/release/myapp* \"$OUTPUT\"/" } }
  ```
- **Custom `Info.plist` (macOS).** Set `macos.plist` to a repo-root-relative
  `Info.plist` when you need bundle keys `vpk` doesn't generate — `NSServices`
  (system Services entries), `CFBundleURLTypes` (URL schemes), and the like.
  `vpk`'s `--plist` uses the file **verbatim** (it does not inject
  `CFBundleVersion`/`CFBundleIdentifier`, and forbids `--bundleId` alongside it),
  so the file must carry every standard key — take `vpk`'s generated
  `Contents/Info.plist` as the starting point and add yours. The token
  `${version}` is rendered to the release version at pack time, so
  `CFBundleVersion` still tracks releases; the adapter drops `--bundleId`
  automatically (your plist supplies `CFBundleIdentifier`). `--icon` still applies
  (the `.icns` is copied into `Contents/Resources`).
- **Entitlements (macOS).** Set `macos.entitlements` to a repo-root-relative
  `.entitlements` plist and the app is signed with it (`vpk --signEntitlements`).
  Without it `vpk` signs with its bundled default, which grants JIT, unsigned
  executable memory, Apple Events automation, `DYLD_*` environment variables and
  disabled library validation — broader than most apps need. Entitlements are part
  of the signature, so the setting needs `signIdentity` (a config with
  `entitlements` but no `signIdentity` is rejected) and is skipped on a snapshot
  build. A path that doesn't
  exist fails the build before any channel is built.
- **Signing is build-time**, inside `vpk pack` (not the `sign` step). The
  non-secret identifiers live in `velopack.json`; the secrets (the macOS `.p12`
  password, the signing token) come from the [signing
  env](#signing-desktop-ecosystems) (masked) or simply from `.env.local` — the
  build step inherits the run's [environment](#environment-env). **Windows signing
  is host-aware**: cross-compiling from macOS/Linux uses `windows.signTemplate`
  (e.g. jsign), while a native Windows build uses `windows.trustedSigning` (vpk's
  Azure Trusted Signing) — set whichever matches where you build, the adapter
  picks by host. `$VAR`/`${VAR}` in a `signTemplate` are expanded from the build
  env (vpk runs it without a shell), so `--storepass $AZURE_CODESIGN_TOKEN` works
  from a pre-set env var; the token is redacted from any echoed command.
- **macOS signing without the login keychain.** `macos.signIdentity` and
  `macos.notaryProfile` normally name a cert and a notary profile already in
  your login keychain. On a CI runner or a fresh Mac, put them in the signing
  env instead (Doppler, 1Password, or any other secret reference) and shiprig
  builds a throwaway keychain from them for the build:

  ```jsonc
  // .changeset/config.json
  "velopack": { "signing": { "enabled": true, "env": {
    "MACOS_SIGN_P12":         "doppler:MACOS_SIGN_P12",         // base64 of the Developer ID Application .p12
    "MACOS_SIGN_PASSWORD":    "doppler:MACOS_SIGN_PASSWORD",
    "MACOS_NOTARY_KEY":       "doppler:MACOS_NOTARY_KEY",       // an App Store Connect API key (.p8): PEM text or base64
    "MACOS_NOTARY_KEY_ID":    "doppler:MACOS_NOTARY_KEY_ID",
    "MACOS_NOTARY_ISSUER_ID": "doppler:MACOS_NOTARY_ISSUER_ID"  // omit for an individual key
  } } }
  ```

  With `MACOS_SIGN_P12` set, a signed macOS build creates a keychain under a
  temp dir, imports the cert for `codesign`, checks that `macos.signIdentity` is
  in it, and with `MACOS_NOTARY_KEY` stores the key under `macos.notaryProfile`
  (which must still be set — it names the profile). `vpk` and the DMG's
  `codesign`/`notarytool` are pointed at that keychain with `--keychain`, so your
  login keychain is not read; the keychain is deleted when the build ends,
  failed or interrupted (Ctrl-C), and one left by a build that was killed
  outright is removed by the next signed build. vpk reads the cert and the notary profile from that one
  keychain, so the two travel together: a notary key without a cert is an error,
  and so is a cert with `notaryProfile` set but no notary key (a profile in your
  login keychain can't be reached; clear `notaryProfile` to sign without
  notarizing). Without these variables nothing changes. Snapshot builds skip it.
- **Updates need no `vpk upload`.** Velopack's in-app updater finds updates by
  listing a release's assets over the GitHub API — the `releases.<channel>.json`
  index `vpk pack` produces plus the `.nupkg` payloads — so attaching those to the
  forge release is a complete, working feed.

The result is a fully native desktop release — `version → commit → build → tag →
push → release` with no packaging or upload scripts.

## Environment & `.env`

Before running, `shiprig release` loads `.env` and `.env.local` from the repo
root and layers them **under** the ambient shell environment (`.env` <
`.env.local` < exported variables — a real `export` always wins). That merged
environment is what every part of the run sees:

- `${env.NAME}` placeholders in steps, hooks, and vars resolve from it;
- the commands each step runs (publish, tag, push) inherit it;
- the native `build` and `sign` steps inherit it too, so a desktop packager
  (Velopack / Tauri / Electron) sees your `.env` secrets — e.g. `AZURE_*` for a
  Windows signer reaches `vpk` straight from `.env.local`, no separate sourcing;
- forge releases run with it, so `gh` finds its token;
- `shiprig init`'s token preflight checks it, so a token kept in a local `.env`
  reads as ✓ set rather than a false ⚠;
- `shiprig doctor` probes `gh auth status` with it, for the same reason.

`shiprig publish` loads the same layer when run on its own (not just as a step
of `shiprig release`) and exports it for the run, so the registry push finds a
key that lives only in `.env` — `NUGET_API_KEY`, an `env:NAME` auth reference,
or whatever the package manager it shells out to reads.

This means a release token can live in `.env.local` (git-ignored) instead of
being exported in every shell. The `.env` files themselves are read, never
written or printed.

Secret masking only redacts values it has been given — the ones captured through
`vars` or resolved from `auth` references. A value interpolated straight into a
command with `${env.NAME}` is **not** automatically masked, so avoid putting a
raw secret on a command line that gets logged.

Pass `--no-env` to drop the `.env`/`.env.local` layer for a run (the ambient
shell environment still flows through) — handy when a stray local `.env` would
otherwise shadow what you've exported.

## Releasing from a stackspace

A [stackspace](/rig/stack) publishes too: an app and the forks it depends on,
built from source together and pushed to a private feed as one release. But
every path under a member's prefix leaves in a pull request to that member's
upstream, and the history is three rewritten upstreams fused together, which
must never reach a remote. `shiprig` reads the stack manifest (`rig.stack.jsonc`,
or the `stack` key in `.rig.json`) and adjusts, with no `order` to write:

| Step | In a stackspace |
|------|-----------------|
| `version` | Computes, cascades, consumes changesets and writes changelogs as ever, but **stamps nothing into a member's manifest**. A member's number is recorded in `.changeset/versions.json` and its notes go to the root `CHANGELOG.md`, one section per member ([details](/changerig/lifecycle#no-stamp)). The stackspace's own packages are stamped normally |
| `commit` | Commits the root files: the consumed changesets, the record, the changelog |
| `build`, `publish` | Run as usual — the feed push is the whole point |
| `tag`, `push`, `release` | Skipped, with the reason in the plan. A step you replaced with your own `run` or `script` still runs |

The versions reach the build the way they always do: `${version.<pkg>}` is the
computed number, whether or not it was written anywhere, so a pack step is
`dotnet pack member/src/Lib -p:Version=${version.Lib}` — and the built-in .NET
`build` and `publish` already pack with `-p:Version=` set to it, so a project
whose version is computed at build time packs under the name the release then
looks for. Nothing here depends on the stackspace having a remote, and nothing
tries to give it one.

One thing is required: the `version` step has to run an engine that knows what
a stackspace is. `tool` may be `shiprig` or `changerig` (the default is
`shiprig`); a stackspace release with `"tool": "npx changeset"` is refused,
since that engine would stamp every member it found. A `version` step given
its own `run` or `script` is yours and passes.

## Local rehearsal: `--dry-run`, `--dry-build`, `--local`, `--rehearse`

Four flags keep a release on your machine, trading off how much of the pipeline
actually runs:

- `--dry-run` interpolates and prints the full plan but executes nothing, except
  steps explicitly marked `"dryRun": true` (or given a dry-run command).
- `--dry-build` runs **only** the `build` step to produce artifacts locally (a
  snapshot), then stops — it publishes, tags, and pushes nothing. Global hooks
  and captured vars are dropped so it can't trigger OTP prompts. Requires an
  enabled `build` step.
- `--local` runs the **whole pipeline for real** but skips every step that
  reaches the internet — `publish`, `push`, `release`, and `issues`. The version
  bump, commit, build, sign, and local `tag` all execute, so it exercises the
  full release and produces real artifacts while nothing leaves the machine. Use
  it to confirm an end-to-end release works before letting it ship.
- `--rehearse` is `--local` that *also* skips the git `commit` and `tag`, so
  version, build, and sign run for real but nothing is committed, tagged,
  pushed, or published. It touches neither git history nor the network, so a
  release can be dry-run end to end and re-run at will. (The longhand equivalent
  is `--local --skip commit,tag`.)

```sh
shiprig release --local            # full pipeline, nothing pushed/published
shiprig release --local --from build   # resume a local rehearsal at a step
shiprig release --rehearse         # like --local, and leave git untouched too
```

`--local` is a real run, so it can't combine with the plan-only `--dry-run` or
the build-only `--dry-build`. It *does* compose with `--only`/`--skip`/`--from`/
`--to`, so a local rehearsal can be narrowed or resumed; the network steps stay
skipped regardless. (The longhand equivalent is
`--skip publish,push,release,issues`.) `--rehearse` is a real run
too, so it composes the same way and is likewise mutually exclusive with both
`--dry-run` and `--dry-build`.

::: tip Implementation
The pipeline lives in `internal/shiprig/pipeline` + `internal/shiprig/forge`;
see the [feature-parity audit](https://github.com/rigsmith/rigsmith/blob/main/docs/FEATURE-PARITY.md)
for the delivered surface.
:::
