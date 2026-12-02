# shipRig

RigSmith's release tool — the Go successor to net-changesets. One uniform
`add changeset → version → publish` workflow across .NET, Node, Go, and Rust,
plus Tauri, Electron, and Velopack desktop apps.

Shared discovery with changerig excludes packages under any `testdata` path
segment relative to the repository root, including from `packages list --json`.
Directories such as `mytestdata` remain eligible. `paths` and per-ecosystem
`sourcePath` still narrow discovery; `ignore` marks packages as ignored while
keeping them listed.

```sh
shiprig init               # release-init wizard: pipeline, forge, publish auth
shiprig add -p my/pkg --bump minor -m "Add a feature"   # interactive without flags
shiprig status --verbose
shiprig version            # bump + changelog, with dependency cascade
shiprig publish            # registries (idempotent, confirm-gated on a TTY)
shiprig release            # the configurable step pipeline
shiprig release --dry-build # build artifacts locally, publish nothing
shiprig release --rehearse  # full local dry run — no commit, tag, or network
shiprig doctor             # health-check changesets + release readiness
shiprig info
```

`version` runs the shared engine in [`rigsmith/core`](/core/): it parses
changesets, cascades bumps to dependents, applies linked/fixed/lockstep
grouping, stamps the new versions into each ecosystem's manifest, and writes
`CHANGELOG.md`.

## The full surface

The whole workflow is wired:

- `init`, `add` (`--since`), `status` (`--since`, `--output`)
- `version` (normal / pre / snapshot, changelog enrichment + `format:`;
  `--release-as <pkg>=<current>` is the first release of a version never
  published or tagged: a changelog entry, no bump)
- `pre` — enter/exit prerelease mode
- `config` — `show` / `get` / `set` / `path` / `edit` the `.changeset/config.json`;
  `config path --json` names where the changeset and release configs each resolve
  from, a file or [`SHIPRIG_CONFIG`](./pipeline#config-from-the-environment)
- `info`, `ui`
- `packages` — show every discovered package and what the release does with each
  (its bump, or no change / private / ignored) and include/exclude them via a
  picker that persists the choice to the changeset `ignore` list; `packages list`
  prints and exits, and `packages list --json` prints every package for a script
  (ecosystem, directory, version, next version and bump, private/ignored, and
  where its changelog goes)
- `tag` — create the git tags for the released versions; `--dry-run` lists
  them first, and `--json` prints each tag made (or that would be) or already
  present with the packages it covers (see
  [which packages a tag covers](./pipeline#which-packages-a-tag-covers))
- `forge-release` — create the forge release(s) for the packages tagged at
  `HEAD`, one per package or one combined release per version
  (`forgeRelease` in the changeset config; a `${version}` template needs the
  packages on one shared version, which a changesets `fixed` group
  guarantees), idempotently, with `--dry-run` and `--json` for CI. Push the
  package tags first when publish left them local
  ([details](pipeline.md#shiprig-forge-release))
- `publish-plan` — what a publish would release, as `changeset publish-plan`:
  each package's registry is asked whether its version is already there (for
  npm: `node.packageSource`, else the package's `publishConfig.registry`, else
  the scope routing in the nearest `.npmrc` up to the repository root, so a
  workspace that routes its scope to a private registry at the root is asked
  there, and published there, not npmjs.com; a registry given as a `${VAR}` that
  is unset or empty is an error — set it, or write the URL literally), and a
  package released by its git tag alone (a Go module, a desktop app, a private
  package with `privatePackages.tag`) is listed `tag-only` when its tag is
  missing, and so is a package already published whose tag never made it. A
  private NuGet feed that asks for credentials gets them, first found wins:
  credentials written into the source URL (`https://user:token@…`), else the
  resolved `dotnet.auth`, else `NUGET_API_KEY` (never in place of a
  `dotnet.auth` that can't be resolved); the account is the URL's user, else
  `dotnet.user` (a name, or `env:NAME`), else a placeholder. They're sent only after it asks, and only
  to the source's own host and port over https (plain http only to a loopback
  host, `localhost`, `127.0.0.0/8` or `::1`, for a local test feed).
  `--output <file>` writes @changesets v3's plan JSON, chunked in dependency
  order, and `--tag` sets the npm dist-tag. A registry that can't be
  reached fails it rather than guessing
- `pack --out-dir <dir>` — build the package file for each release the plan
  would publish (`npm pack`, `dotnet pack`) into `<dir>/packages/`, and write
  `<dir>/publish-plan.json` recording each file and its sha256 integrity, as
  `changeset pack` does; `--from-publish-plan <file>` packs a plan made
  earlier. This is the build half of a split release, where the job holding
  registry credentials never builds. Cargo can't publish a prebuilt crate, so a
  cargo release is refused
- `publish` — idempotent, confirm-gated on a TTY, `--yes` for CI. It ships the
  versions already on disk and never versions, so it refuses while changeset
  files are waiting to bump them (a dry run warns instead): run `shiprig version`
  and commit first, or `shiprig release` to do it all, or pass `--allow-pending`
  to publish the versions on disk anyway. Commit-derived changes don't count, since a
  pipeline publishes before it tags. NuGet packages go to `dotnet.packageSource`
  (a URL or a NuGet.config source name), else nuget.org's
  `https://api.nuget.org/v3/index.json`; `--dry-run` prints the exact
  `dotnet nuget push` it would run, with any password in the source URL
  masked. A project whose effective `IsPackable` is false, or a test project
  that leaves it at the default, is never released. A NuGet version the feed
  already holds is reported as skipped, "already on" the feed, not as pushed. In a pnpm
  workspace each npm package is packed with pnpm, which rewrites `workspace:`
  ranges to real versions, and npm publishes that tarball; elsewhere a
  `workspace:` dependency is refused rather than shipped. npm provenance follows
  `node.provenance`: `auto` attests in GitHub Actions with an id-token, whatever
  the auth, for a package published with access `public` or already public on
  the registry (npm attests no other),
  and needs npm ≥ 9.5.0 for a token or ambient auth (≥ 11.5.1 through OIDC);
  with an older npm it publishes without the attestation and says so. A custom `steps.publish` action in the release config is
  `shiprig release`'s, not this command's: `publish` says so and publishes the
  built-in way (see [the pipeline](./pipeline#publish-run)). In pre mode
  npm packages go out under the prerelease tag (`next`, say) rather than
  `latest`, as `changeset publish` does; `--tag <name>` picks another dist-tag
  outside pre mode.
  `--from-pack-dir <dir>` publishes exactly the files `pack` built there, in the
  plan's order and under its npm dist-tag, building nothing, as `changeset
  publish --from-pack-dir` does: each file's sha256 must still match what `pack`
  recorded and its package must be at the plan's version, or nothing is pushed.
  npm and NuGet publish a prebuilt file; cargo can't, so it's refused
- `tag` and `publish` speak @changesets v3's output contract: with
  `--output <file>` or `$CHANGESETS_OUTPUT` set, each appends a
  `{"type":"git-tag","tag":…,"packageName":…}` line per package for each tag it
  creates (a tag several packages share gets a line for each of them), skips a
  tag that already exists locally or on the remote, and pushes nothing. The
  caller owns the push, as with `changeset publish`; this is how changesets/action
  and shiprig-action learn which tags to push and release
- `release` — the [configurable step pipeline](./pipeline) with step filtering
  (`--only` / `--skip` / `--from` / `--to`), `--channels` to build one target
  channel instead of the whole [Velopack](./pipeline#desktop-apps-with-velopack)
  matrix, `--dry-run`, `--dry-build`, `--local`, and `--rehearse`
  (see [local rehearsal](./pipeline#local-rehearsal-dry-run-dry-build-local-rehearse))
- `doctor` — the changeset baseline (git/repo/config/workspace) plus a release
  section: `gh` auth and the publish/build tool each detected ecosystem needs

Beyond the basics, the `release` pipeline adds multi-forge releases
(GitHub / GitLab / Gitea), OIDC trusted publishing + 1Password/secret-manager
auth for npm / crates.io / NuGet, Tengo scripting (`if` gates, computed `vars`,
`script` steps), a cross-platform portable shell, an `issues` step that
comments on and closes resolved issues (GitHub today; GitLab/Gitea are planned),
and code-signing for Tauri / Electron artifacts. See
[the release pipeline](./pipeline).

## shipRig vs changeRig

[`changeRig`](/changerig/) is the changeset lifecycle on its own. shipRig is
everything changeRig does **plus** `tag`, `publish`, `pre`, and `release`. They
share the same `add`/`status`/`version` code, so the changeset half behaves
identically.

- [The release pipeline →](./pipeline)
