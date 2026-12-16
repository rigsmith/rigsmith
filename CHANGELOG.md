# github.com/rigsmith/rigsmith

## 1.30.3

### 🩹 Fixes

- **changerig:** Write valid Changesets YAML with explicit package bumps and preserve conventional types and scopes under the metadata key supported by @changesets/parse 1.1.0.

### 📦 Build

- Build with Go 1.26.12 to include the net/http fixes for GO-2026-7049, GO-2026-7051 and GO-2026-7052.

## 1.30.2

### 🩹 Fixes

- **rig:** `rig stack` commands start fewer git processes: the stackspace's root and its `rig.stackHome*` and `remote.origin.url` settings are found once and remembered for the rest of the command, rather than asked of git each time a step needs them. A remembered answer is used only while the repository's `.git` and config file on disk are unchanged, so a setting rig or anything else writes in the meantime is read again.
- On Windows, every rigsmith tool starts git with one process instead of two. Git for Windows puts a launcher on PATH (`Git\cmd\git.exe` or `Git\bin\git.exe`) that only sets a few variables and starts the real `Git\mingw64\bin\git.exe`; the tools now start the real one directly, with the environment the launcher would have given it (`MSYSTEM` and `PLINK_PROTOCOL` when unset, and PATH led by Git's `mingw64\bin`, `usr\bin` and `%HOME%\bin`, read afresh for each call), so hooks and transports behave as before. Elsewhere, and when no launcher is on PATH, git is started as it always was. A `git` line in a script or step of your own, run through a shell, is started by that shell as before.

## 1.30.1

### 🩹 Fixes

- **shiprig:** shiprig pushes .NET packages to nuget.org by URL when no `dotnet.packageSource` is set. It used to push with `dotnet nuget push --source nuget`, a source name that a GitHub runner doesn't have (setup-dotnet registers nuget.org as `nuget.org`), so the push failed with "source 'nuget' is invalid". The default is now `https://api.nuget.org/v3/index.json`; a configured `packageSource`, URL or NuGet.config name, is pushed to as before. A `publish --dry-run` now prints the exact `dotnet nuget push` command it would run, source included, so a source that won't resolve shows before a real release. It still packs and pushes nothing.
- **shiprig:** .NET projects that set `IsPackable` to false are no longer released. Before, a project that inherited its version from a shared `Directory.Build.props` was listed, versioned, packed and pushed whatever its `IsPackable` said, so a repo's test and sample projects went out beside its libraries. `IsPackable` is read across the project and the `Directory.Build.props` files it inherits, as it already was for projects with no version in the tree, and a test project that references `Microsoft.NET.Test.Sdk` without setting `IsPackable` is left out too, as `dotnet pack` would leave it. `dotnet.user` now takes `env:NAME` the way `dotnet.auth` does, so a workflow can pass the nuget.org account name from a secret; an OIDC publish whose variable is unset or empty fails with an error naming it. When `dotnet.user` isn't set, NuGet trusted publishing reads the account from the `NUGET_USER` environment variable, so a GitHub workflow publishing to nuget.org needs only `id-token: write` and `NUGET_USER` from a secret: no `dotnet.auth`, no NuGet login step, and no config. With neither set, the error names both. The shiprig docs and the rigsmith-tools skill now walk through NuGet.org trusted publishing, including the policy naming the repository and workflow file, and checking with `publish-plan` or a dry run first.

## 1.30.0

### 🚀 Enhancements

- **shiprig:** shiprig reads its config from the `SHIPRIG_CONFIG` environment variable, in the unified `shiprig.jsonc` shape, for CI wrappers such as the shiprig GitHub Action: its `changeset` key is the changeset config and its other top-level keys the release config, each one more source that conflicts with a file of its own kind. `SHIPRIG_CONFIG_DEFAULT` fills in only where nothing else configures shiprig, so `SHIPRIG_CONFIG_DEFAULT='{}'` lets `shiprig status` plan on the defaults in a repo that was never set up. `shiprig config path` prints the variable's name when it is the source, and the new `config path --json` reports where the changeset and release configs each resolve from.

## 1.29.0

### 🚀 Enhancements

- **shiprig:** `tag --json` prints every tag a run makes (or, with `--dry-run`, would make) and every one already present, each with the packages it covers by name, version and ecosystem. A script can read which packages a tag releases from it instead of guessing from the tag's name, so a lockstep repo sharing `"tagTemplate": "v${version}"`, or any custom `tagTemplate`, reads correctly. Tag events (`--output` or `$CHANGESETS_OUTPUT`) from `tag` and `publish` now give a tag several packages share one `git-tag` event per package. Before, only its first package was reported, and the others looked unreleased.

### 🩹 Fixes

- **shiprig:** `shiprig release` no longer builds unsigned when signing is configured and a signing secret can't be read. On a terminal it used to warn and carry on unsigned; it now stops, as it already did in CI, naming the secret (never its value) and how to supply it — `doppler login`, or the missing name. Pass the new `--unsigned` flag to build unsigned on purpose. With `--unsigned`, and on a `--dry-build`, nothing signs: a Velopack app skips its own macOS and Windows signing, electron-builder runs with its documented switches to skip signing and notarization, and Tauri builds with `--no-sign` (which also skips the updater signature from tauri-cli 2.9.5). `--unsigned` reads no signing secret at all; a `--dry-build` still reads them, to report any it can't, but passes none to the build.
- `self-update` now updates the whole rigsmith family — rig, shiprig, clauderig, codexrig, changerig and brewrig — to the same release in one run, from whichever tool you run it in. Before, `rig self-update` moved only rig and left the other tools behind. It installs into the directory the running tool lives in, `--check` lists every tool's installed version against the latest release, and the run reports what moved, from which version to which. A Homebrew or npm install is pointed at its own package manager instead. Nothing is installed until the release checks out: `self-update` verifies the release's signed checksums and runs the release's own installer only if it matches them.
- Installing rigsmith now verifies what it downloads. Every release publishes a checksums file covering the installer and every archive, signed with Sigstore by the release workflow itself (no key to manage). The `curl | sh` installer, the PowerShell installer and `self-update` download everything first and check each file against it, and check its signature, before installing anything. A mismatch, or a missing or invalid signature, installs nothing. Checking the signature needs `cosign`; without it the checksums are still checked and the installer says so, and `RIGSMITH_REQUIRE_SIGNATURE=1` refuses instead. `rigsmith.sh` now serves the installers from the latest release rather than from the main branch, so the script always matches the release it installs.

## 1.28.0

### 🚀 Enhancements

- **shiprig:** shiprig can sign and notarize a velopack macOS app from secrets alone, with nothing in the login keychain. Put the Developer ID `.p12` (base64) and its password in the velopack signing env as `MACOS_SIGN_P12` and `MACOS_SIGN_PASSWORD`, and optionally an App Store Connect API key as `MACOS_NOTARY_KEY` (the `.p8` as PEM text or base64), `MACOS_NOTARY_KEY_ID` and `MACOS_NOTARY_ISSUER_ID`. Each can be a `doppler:` reference. A signed macOS build then creates a throwaway keychain, imports the cert, stores the notary key under `macos.notaryProfile`, points `vpk pack --keychain` and the DMG's `codesign`/`notarytool` at it, and deletes it when the build ends, whether it succeeded, failed or was interrupted with Ctrl-C; a keychain left by a build that was killed outright is removed by the next signed build. A cert that doesn't hold `macos.signIdentity`, a notary key without a cert, `notaryProfile` or key id, or a cert with `notaryProfile` but no notary key, fails before anything is built. Errors from these steps never show the passwords. Builds without these variables behave as before.
- **shiprig:** shiprig's velopack packaging takes a `macos.entitlements` setting: a repo-root-relative `.entitlements` plist the macOS app is signed with, passed to `vpk pack` as `--signEntitlements`. Without it `vpk` signs with its bundled default, which grants JIT, unsigned executable memory, Apple Events automation, DYLD environment variables and disabled library validation. Like `notaryProfile`, it needs `macos.signIdentity` (a config with entitlements and no identity is rejected rather than shipping without them) and is skipped on a snapshot build. A path that doesn't exist fails the build before any channel is built.

### 🩹 Fixes

- **shiprig:** shiprig titles each per-package forge release after its tag again, as changesets' own action does: a single-package repo's release on `v1.2.3` is titled `v1.2.3` rather than `<package>@1.2.3`, a monorepo's `@scope/pkg@1.2.3` keeps that title, and a `tagTemplate` or Go `dir/v1.2.3` tag is the title as it renders. This restores the tag-named titles single-package repos had before shiprig-action moved onto `shiprig forge-release`. It applies to the `release` step and `shiprig forge-release` on GitHub, GitLab and Gitea, and `forge-release --json` reports that title as `name`. Combined releases are unchanged and still take their title from `forgeRelease.name`.

## 1.27.0

### 🚀 Enhancements

- **shiprig:** shiprig can make one forge release per version instead of one per package. Set `"forgeRelease": { "mode": "combined", "name": "Acme ${version}", "tag": "v${version}" }` in `.changeset/config.json` and the `release` step makes a single release for everything released at the release commit: tagged from the `tag` template (default `v${version}`, created at the release commit and pushed with the per-package tags, which are unchanged), titled from the `name` template, marked latest on GitHub, a prerelease when any released version is one, with each package's changelog entry under its own heading in package-name order, and every package's assets attached. If a template uses `${version}` and the released packages don't share one, `shiprig release` and `shiprig publish` stop before publishing, naming each package and version (a changesets `fixed` group keeps them on one). The default stays one release per package. New `shiprig forge-release` makes the forge release(s) for the packages tagged at HEAD under the configured mode, for CI that runs `shiprig publish` itself: idempotent, with `--dry-run` and `--json` output naming each release created or skipped and its URL.

## 1.26.0

### 🚀 Enhancements

- **rig:** rig can run your code with its secrets from Doppler. Add `"doppler": { "project": "…", "dev": "dev", "ci": "ci", "release": "release" }` to `.rig.json` and `rig build`, `test`, `run`, `rebuild`, `verify`, `watch`, `coverage`, `publish` and custom commands run under `doppler run -p <project> -c <dev>`, shown in the `→` echo and in `-n`. If the doppler CLI is missing or signed out rig refuses and says to run `doppler login` instead of running without secrets; `--no-doppler` skips it for one run, and in CI rig wraps nothing. `rig secrets` and `rig info` show the project and configs, and `rig secrets ci NAME...` prints the GitHub Actions steps that fetch a job's secrets (the fetch action pinned by commit, no injected env vars) and fail the job when the token or any secret is missing.
- **changerig:** A version already on disk can now have its first release. `version --release-as <package>=<current version>` writes that version's changelog entry without bumping anything, when the version has no git tag and isn't on its registry; it needs no changesets, and uses any that are pending, else `--initial-message` or "Initial release". A version that is tagged or published is refused. shiprig-action's `releaseAs` passes the same flag.
- **shiprig:** shiprig can read publishing credentials from Doppler. With a `release` config in the `.rig.json` `doppler` block, `doppler:NAME` works wherever shiprig takes a secret reference: a publish `auth`, a `signing.env` entry, or a release var's `secret`. A var can keep its keychain lookup beside it (`"secret": "doppler:FEEDZ_API_KEY", "os": {…}`); the keychain runs only while there is no release config. shiprig prints where each credential came from, by name only, and a missing or empty secret fails the release.
- **shiprig:** npm provenance no longer needs OIDC. `node.provenance` in `.changeset/config.json` decides it whatever the publish authenticates with: `auto` (the default) attests whenever the run is in GitHub Actions with an id-token (`id-token: write`), so a token publish, which every new package's first publish is, gets provenance too; `always` attests or fails the publish before anything is uploaded; `off` never attests. Whenever shiprig doesn't attest it passes `--provenance=false`, so an `.npmrc`'s `provenance=true` can't turn it back on. npm attests only a package published with access `public` or already public on the registry, and only from a public GitHub repository, so `auto` skips any other and `always` fails on it before the upload. A token publish attests with npm 9.5.0 or newer; an OIDC publish still needs npm 11.5.1.

### 🩹 Fixes

- **shiprig:** shiprig publishes a pnpm workspace with real versions in place of `workspace:` ranges. In a pnpm workspace (a `pnpm-workspace.yaml` or `pnpm-lock.yaml` at or above the package), `publish` and `pack` have pnpm pack each npm package, so `"workspace:*"` ships as the exact version, and npm publishes that tarball with the same auth, OIDC, provenance and registry as before. The publish scripts still run, each once, in npm's order (`prepublishOnly`, pnpm pack's `prepack`/`prepare`/`postpack`, then `publish` and `postpublish`), with `shiprig pack` and `--from-pack-dir` too, unless `ignore-scripts` is set. Before, npm published the ranges as written, which no registry can resolve. Outside a pnpm workspace a `workspace:` dependency is now refused, a dry run included, rather than shipped. With a custom `steps.publish` action in the release config, `shiprig publish` now says that it doesn't run it (`shiprig release --only publish` does) instead of ignoring it silently.
- **shiprig:** shiprig no longer reads a failed npm visibility lookup as a new or private package. When a package is published with access other than public, shiprig asks the registry whether it already holds the package as public before attesting provenance. A lookup that failed (the registry unreachable, a refused token) used to count as "not public": under `provenance: auto` a public package then published without its attestation, and under `always` the publish failed saying the package was new or private. The lookup is now tried once more, then `auto` skips the attestation naming the failure ("registry visibility lookup failed: …") and `always` fails with it. A package the registry does not have (E404) is still treated as new or private.
- Build with Go 1.26.11 to include the net/http security fix for GO-2026-6859.

## 1.25.0

### 🚀 Enhancements

- **rig:** Add stack edge pack reconstruction and edge status for carried fixes under republished NuGet ids
  
  Reconstruct the committed manifest and fork integration snapshot, record explicit pack outcomes and provenance, and keep dry-run conflicts read-only. Canonicalize reconstruction and working-tree paths so NuGet retains project dependencies and original hooks chain reliably.
  
  Preserve unrelated output files and directories during package cleanup, protect Git metadata paths, and reject non-edge members before fetching.
- **rig:** Add stack edge ci with credential-free build reports and an independent NuGet HTTP publisher that proves ids, versions, fork ancestry, package hashes and monotonicity; tip publishing requires explicit opt-in. Third-party dependency and assembly-name expectations remain build-job claims. Include a two-job workflow and security regression coverage.
  
  Require the same trusted run number in both CI jobs to prevent inflated-version reports. Permit non-empty packed subsets of the publisher’s text-only allowed ids, and use independently discovered NuGet sibling ids for cross-member checks. Protect the publish workflow with a default-branch-only edge-publish environment and environment-scoped secret.
  
  Stream report-job build and test diagnostics to stderr and preserve subprocess failure errors without putting output in report files.
  
  Keep short feed-read timeouts separate from package uploads. Bound pushes with a 15-minute context deadline and two-minute response-header timeout, and explain how to check for a package that may have been stored after a timeout.
  
  Render the GitHub run-number expression literally in the stack documentation so Vue does not evaluate it during the documentation build.
  
  Keep CI-only commands out of the interactive edge menu; prompt for member and PR inputs when choosing pack or adopt.
- **rig:** Add the read-only stack edge manifest block with publishing prerequisites, adopted PR validation and a default 100 MB package limit, plus pure edge version and monotonicity helpers.
- **rig:** Expose edge init and stack doctor --edge with confirmed root workflow publication, default-branch-only publishing environments and environment secrets. Warn on moved adopted PRs in CI reports and cancel edge member prompts cleanly.
- **rig:** Adopt upstream PRs targeting the member's tracked branch as import-rooted, member-scoped edge topics without manifest edits or pushes, and warn when adopted PR heads move beyond their pins.
- **rig:** Return stack consumers from republished package ids to public releases with all-or-nothing sibling checks. Include tracked and non-ignored projects under packages, generated and vendor directories in release edits and all-or-nothing checks.
- **rig:** Watch NuGet stack releases with read-only reports and an independently verified publisher that opens or updates back-to-packages PRs. Add a scheduled two-job workflow example with trusted pinned rig installs, branch reuse, hand-migration no-ops and permission guidance. Local apply keeps interactive clean-tree confirmation. npm and deeper transitive delivery remain unsupported.
  
  Preserve unchanged PR heads, refuse wrong-base PR reuse, escape branch API paths, and fail scheduled publication on read or transient API errors while reporting write denials. Keep report stdout clean and replace reports through a temporary file, preserving old readers and existing contents when preparation fails. Unix reports use 0600; Windows report privacy depends on directory ACLs.
- **rig:** Guard topic proposals against missing integration ancestry and add stack propose --track-only to refresh trackBranch safely after pull

### 🩹 Fixes

- **shiprig:** Exclude packages under testdata path segments from changerig and shiprig release discovery so test fixtures cannot block releases.

### 📖 Documentation

- **rig:** Use the published rigsmith/stack-action v1.0.0 pinned by full commit SHA in stack CI documentation and examples; document the action release sync checklist.

## 1.24.1

### 🩹 Fixes

- **rig:** Use checkout HEAD without fetching the selected stack CI member or requiring its manifest cursor, including upstream-tip runs. Preserve checkout provenance and include the failing sibling in setup errors.

## 1.24.0

### 🚀 Enhancements

- **rig:** Build stack CI from an explicit manifest seed with credential-safe provenance
- **rig:** Test all proposal PR heads in a stack topic together with declared-repository trust checks and provenance
- **rig:** Cache stack CI histories and harden release verification and fork PR execution
- **rig:** Add an observed stack CI warning guard with explicit plain-clone diagnostics and fail-closed package validation
- **rig:** Add scheduled stack upstream canary reports and manifest cursor PR publication
- **rig:** Add a safe stack manifest home for local setup and CI, with seed references and member pointers
- **rig:** Check NuGet release ancestry and direct or verified transitive package delivery before migrating stack guards; opt into status release checks with --releases
  
  Refuse guard migration when MSBuild overrides or unresolved package pins prevent proving delivery.
- **rig:** Build member CI checkouts against sibling sources with rig stack ci and a composite action
- **rig:** Report cross-member stack topic PR dependencies and cursor inclusion, publish only within the current repository, and provide an opt-in scheduled refresh workflow with local GitHub credential reuse.
  
  Keep dependency reporting non-fatal in CI, validate dependency inputs and member names (including self-dependencies and cycles), and bound optional local dependency lookups after local status output.
- **rig:** Expose stack source properties and compile constants, gate member imports, and preview signals in stack doctor
- **rig:** Expose optional stack source availability during MSBuild project evaluation, preserving hand-owned props and existing packing behavior

### 🩹 Fixes

- **rig:** Combine topic CI with immutable seed policy and scrub tokens before seed cloning
- **rig:** Skip inferred proposal dependency edges that would create a cycle, preserving successful propose recording; explain how to repair existing manifest cycles
- **rig:** Reject query and fragment characters in every seed reference form including local paths, reserve the _seed member name for provenance, and distinguish matrix cache saves
- **rig:** Include reachable sibling source signals in stack overlays and recognize hand-owned gated imports. Propagate signals through evaluated ProjectReferences so guarded tests run, and refuse partial upgrades of customized legacy imports. Fail clearly if an SDK item-contract change would silently drop ProjectReference source signals.
- **rig:** Honor stack pull dry-run and guard stack setup operations against unintended writes
- **rig:** Attribute CI guard warnings by file identity across Windows path case and short-name aliases
- **rig:** Report seed manifest dependencies and refresh seed-mode CI caches on each run
- **rig:** Fix Windows seed/archive containment checks for paths mixing separators around a symlink followed by ..
- **rig:** Preserve member warning tolerances and keep sibling compiler diagnostics visible without failing guarded member CI
- **rig:** Reject conflicting or missing action manifest sources before publishing dependency statuses
- **rig:** Preserve resolved local seed paths under directories with query or fragment characters, and remove new setup clones when home adoption fails
- **rig:** Refuse unsupported stack CI and dependency dry runs, validate seed publication previews, and refresh stack agent guidance
- **rig:** Grant topic workflow read-only pull request metadata access and document private sibling limits
- **rig:** Keep topic CI API tokens out of child processes and refuse persisted checkout credentials
- **rig:** Support apostrophes in guard hook paths and clarify guarded build scope and sibling SDK diagnostics
- **rig:** Parse quoted, indented and block Go module directives and sibling requirements while preserving line endings during version updates. Warn about malformed Go module directives inside stack members during wiring.
  
  Avoid discovery panics when a version annotation has no space after `//`.
- **rig:** Discover Go sibling modules with CRLF manifests on Windows and preserve line endings when writing version annotations.
- **rig:** Recognize squash/rebase-merged owned stack members by upstream tree content. Preserve individual new commits on a safe upstream base, refuse ambiguous replay, verify ancestry before every member push, and exclude remove/add administrative history.
- **rig:** Preserve plain-reference warning policies and parse CRLF analyzer diagnostics with isolated metadata output
- **rig:** Reject seed URLs with query or fragment components in CI, deps, setup and seed publication without echoing potentially secret values
- **clauderig:** Prefer ledger session dates over restored file mtimes in recent and search.
- **clauderig:** Refuse escaping project hook writes, preserve foreign handlers, escape diagnostics and reject malformed settings without losing numeric precision.
- **codexrig:** Diagnose untrusted project hooks with one bounded Codex trust probe
- **codexrig:** restrict hook trust to exact current codexrig command/event pairs in the explicitly requested scope. Refuse marker lookalikes and outdated commands, prevent global/project trust leaks, and show every approval and refusal in text and JSON. Doctor's global trust fix uses the same restrictions; reinstall outdated hooks before trusting them.
  
  Leave unrelated hooks alone without doctor warnings. Report stale installations as out of date with a reinstall repair, and refuse hooks with missing source paths with an instruction to update Codex.
  
  After upgrading, `codexrig doctor` checks hooks Codex lists from the current working directory, including inline and nested legacy approvals. It is not a machine-wide scan: approvals in other repositories are not seen. Old substring-based approval may still allow a lookalike to run. STILL TRUSTED hooks fail doctor and trust and include manual revocation steps; this release does not automatically revoke them. Scope now binds both the file and the exact sync/guard plans, matcher and full fields. Unknown fields such as commandWindows and escaping project symlinks fail closed. Reports escape terminal controls, retain all partial outcomes and fail on any in-scope refusal. Safe reinstall preserves unrelated handlers and suppresses no-op fixes; missing sync hooks still warn.
  
  Reject invalid project scopes before classification and guard uninstall as well as install. Keep other tools' handler indices stable where possible, report unavoidable trust-key moves, refuse malformed shapes and preserve large numbers. Surface Codex warnings and distinguish future listing compatibility from raw-file hazards, without recommending revocation for unknown listing metadata.
  
  A malformed hooks file in one scope does not suppress trusted-lookalike diagnostics in other scopes. Keep parse and symlink errors separate from lookalike repair advice, and repair unsupported matcher keys on recognized sync hooks so reinstall and trust agree.
  
  When a current hook already exists, reinstall removes its recognized legacy sibling instead of creating a duplicate command, preserving unrelated handlers.
- **codexrig:** Fail closed on the final account switch scan, including displaced credential save failures

### 📖 Documentation

- Restore agent skill guidance for Codex accounts and sync, Homebrew sync, and Claude session discovery

## 1.23.1

### 🩹 Fixes

- **changerig:** `changerig add` no longer overwrites an existing changeset. The random name it picks for a new changeset could already belong to a pending one, which was silently replaced while the command reported "Created"; it now picks another name instead.
- **shiprig:** `publish-plan` and `publish` now use the registry your workspace routes an npm package to: `node.packageSource`, else the package's `publishConfig.registry`, else the nearest `.npmrc` up to the repository root. Before, a workspace routing its scope to a private registry in the root `.npmrc` had published versions listed as unpublished, and `publish` would have sent the package to npmjs.com. A registry given as an unset or empty `${VAR}` is now an error. OIDC trusted publishing is used only for npmjs.com (or `node.packageSource`); a package routed elsewhere publishes with npm's own auth for that registry and is never sent the CI token.
- **shiprig:** A Velopack macOS `.dmg` is now notarized and stapled, not only signed, when `macos.notaryProfile` is set (with `macos.signIdentity`, which a notary profile now requires: on its own it skipped notarization silently, and it is now a config error, in a `--dry-build` too). Before, only the `.app` inside was notarized, so Gatekeeper rejected the downloaded disk image as "Unnotarized Developer ID". Notarizing adds a few minutes per channel to a release build, and a failure to sign, notarize or staple the DMG now fails the build and removes the DMG instead of shipping it un-notarized. Nothing changes without a notary profile, or for `--dry-build`.
- **shiprig:** `shiprig publish` no longer reports a release that didn't happen. It publishes the versions already on disk and never versions, so it now refuses while changeset files are waiting to bump them, and says to run `shiprig version` and commit first, or `shiprig release` to do it all (`--allow-pending` publishes the versions on disk anyway; a dry run only warns). Before, a publish run with a changeset still pending re-pushed the last release, the feed quietly skipped the duplicate, and the run printed "published … pushed" for every package. A NuGet version the feed already holds is now reported as skipped, "already on" the feed, instead of as pushed.
- Install and autoload static zsh completions for rig, shiprig, changerig, and clauderig. Their completion command now skips ordinary CLI startup, and source, dev, and release installers refresh the files when binaries change.
- Build with Go 1.26.10 to include the crypto/x509 security fix for GO-2026-6809.

## 1.23.0

### 🚀 Enhancements

- **changerig:** `@changesets/changelog-github` now works as it does in @changesets 1.0:
  
  - A changeset can name its pull request, commit or authors on their own lines: `pr: #12`, `commit: abc1234`, `author: @someone` (one line per author). They come out of the changelog text and replace what rig would otherwise look up. These lines no longer count as a `type:` prefix.
  - The `template` option sets the layout of each line, using `{summary}`, `{ref}`, `{pull}`, `{commit}` and `{authors}`, for example `"\n\n- {summary} {ref}"`. rig adds the bullet itself, so a template that starts with one isn't doubled. An unknown token stops `version` with an error.
  - A bare `#123` in a summary becomes a link to that issue.
- **changerig:** `@changesets/changelog-github`'s `disableThanks` option now works: `["@changesets/changelog-github", { "repo": "owner/repo", "disableThanks": true }]` drops "Thanks @…!" from every changelog line and keeps the pull request and commit links. Before this, rig ignored the option.

### 🩹 Fixes

- **changerig:** With `@changesets/changelog-github`, the "Thanks @…!" on each changelog line now skips the same people the Contributors section does: bots, and anyone in `"contributors": { "exclude": [...] }`. Add your own login there and your changelog stops thanking you on every line. The pull request and commit links stay. Set `"excludeBots": false` to thank bots again.

## 1.22.0

### 🚀 Enhancements

- **changerig:** New option `"versioning": { "bumpMinorPreMajor": true }`: a breaking change to a package below 1.0.0 releases as a minor (0.3.0 → 0.4.0) instead of jumping to 1.0.0. In the changelog it's listed under Minor Changes, or under 💥 Breaking Changes if it's a typed breaking change such as `feat!`. It's off by default. When you're ready for 1.0.0, use `--release-as`.
- **changerig:** Custom changelog plugins get more to work with:
  - the options you give them in the config, as in `["./scripts/changelog.js", { "style": "terse" }]`;
  - each change's full commit hash, plus its pull request and author when you set a `repo` option;
  - the released dependencies as a list;
  - whether the version was picked with `--release-as`.
  
  A plugin's output now always ends with exactly one newline.
- **changerig:** `init` can set up changelogs with commit and pull request links on a GitHub repository. Pass `--changelog github`, or answer the prompt. Scripted runs keep the plain changelog and print how to switch. PR and author links need `gh` signed in.
- **changerig:** `version --only <package>` releases just the packages you name and leaves the rest for later, so you can ship one part of a monorepo at a time. Packages that have to go out together form a group, which `status --output` shows: name every package in the group, or `--only` stops before changing anything.
- **changerig:** New option `"versioning": { "record": true }` keeps a record of every release in `.changeset/versions.json`, so:
  - `doctor` catches a version edited by hand, and a release that was never tagged (for a package that's been tagged before, so not a first release);
  - with commit-based versioning, each package counts new commits from its last recorded release, even if its tag is missing.
  
  It's off by default.
- **changerig:** `status --output` now writes the full release plan, the same shape as `changeset status --output`: each changeset with the packages it names (including `none`), and each release's old and new version. Useful for scripts and CI.
- **shiprig:** `publish-plan` now works with private NuGet feeds such as GitHub Packages, Azure Artifacts and feedz. When a feed asks for credentials, it's sent your publish credential (`dotnet.auth`, or else `NUGET_API_KEY`), and only that feed receives it: over https, or plain http to localhost for a local test feed. If `dotnet.auth` can't be resolved, the error says so plainly, and never shows what a credential helper printed.

### 🩹 Fixes

- **changerig:** Repos moving over from Changesets that kept `"changelog": "@changesets/cli/changelog"` in their config now get the normal changelog. Before, every changelog failed to render.
- **changerig:** Changeset files are now read the way Changesets reads them:
  - you can single-quote package names, add comments and blank lines, and put the bump on the line below the package;
  - mistakes that used to slip through are now errors naming the file: a package listed twice, a package with no bump and no `type:` to take one from, and a tab-indented or misaligned line.
- **changerig:** Two commits whose hashes start with the same 7 characters are now told apart. Changelog lines show a longer hash where 7 characters would be ambiguous. With commit-based versioning, each commit keeps its own pull request, author and contributor credit. GitHub commit links now use the full hash.
- **changerig:** `doctor` now reports every problem it finds instead of stopping at the first. That includes changeset files that can't be read, which block `status` and `version`: each one is listed with its error.
- **changerig:** Ignoring a package now fully holds it back: its changesets no longer change the version ranges other packages use to depend on it. The same goes for packages that `version --only` leaves out.
- **changerig:** `version --only` now fails if you name a package that's ignored or private, and says why. It used to print "Nothing to version." and succeed, which could let a release job pass without releasing anything.
- **changerig:** A version you pick with `--release-as`, or at the version prompt, is now labelled by the jump it actually makes. Forcing a patch change to 2.0.0 shows as `major` and gets a Major Changes heading, instead of `patch`. `status` doesn't take `--release-as`, so it still shows the planned bump.
- **changerig:** With commit-based versioning, housekeeping commits no longer trigger a release. That means `chore(deps)`, `chore(release)`, and release commits like `chore: release 1.2.0`. A breaking one still does.
- **changerig:** With commit-based versioning, each package now counts commits from its last release tag in the format you tag with: `name@version`, `v1.2.0`, or your `tagTemplate`. Tags like `lib@1.0.0` weren't found before, so every release counted the package's whole history again.
- **changerig:** Changelogs that use conventional types (🚀 Enhancements, 🩹 Fixes, and so on) no longer mix in Minor Changes or Patch Changes headings: an untyped change joins the typed section for its bump (🚀 Enhancements for a minor, 🩹 Fixes for a patch) when your config has one, and dependency updates get their own 🌊 Dependencies section. Changelogs without types look the same as before.
- Error messages are printed exactly as written. A flag or package name at the start of an error is no longer capitalised (`--Only`, `App`), and there's no stray period after `?` or `:`. This applies in CI logs too.

## 1.21.0

### 🚀 Enhancements

- **changerig:** `config show --json` prints the resolved changeset config for scripts: parsed from whichever location it lives in (JSONC stripped), defaults applied, ecosystem blocks kept, and `versioning.source` always present with its effective value.
- **changerig:** `status --since` narrows commit-sourced releases too: with `versioning.source` of `commits` or `both`, only the commits the branch adds since the ref count, as only its changeset files already did. `version --changelog --since <ref>` previews just the branch's share of the changelog (`--since` needs `--changelog` or `--dry-run`).
- **changerig:** `version --ignore <package>` (repeatable) leaves packages out of one run, as `changeset version --ignore` does: their changesets wait for a later run. As in @changesets, it takes exact names, can't be combined with `ignore` in the config, and every `version` run now refuses to skip a package that a published package depends on unless that dependent is skipped too.
- **changerig:** `version --release-as <package>=<version>` releases a package at an exact version without the interactive prompt, so CI can do it (a bare `--release-as <version>` works when one version is releasing). It's repeatable, shows in a `--changelog` or `--dry-run` preview, and needs the package to be releasing already. Without the flag nothing changes.
- **shiprig:** `shiprig publish --from-pack-dir <dir>` publishes exactly the files `shiprig pack` built there, in dependency order and under the plan's npm dist-tag, building nothing, as `changeset publish --from-pack-dir` does. Before anything is pushed, every file must still match the sha256 `pack` recorded and its package must be at the plan's version. npm and NuGet publish the prebuilt file; cargo, which publishes from source, is refused.
- **shiprig:** `shiprig publish-plan` shows what a publish would release, as `changeset publish-plan` does: it asks each package's registry whether its version is already there, and lists packages released by their git tag alone (Go modules, desktop apps, private packages with `privatePackages.tag`) when the tag is missing. `--output <file>` writes @changesets v3's plan JSON in dependency order, for the split build/publish flow.
- **shiprig:** Ecosystem plugins gain a `published` method: whether a package's version is already on its registry, publishing nothing. The built-in npm, NuGet and crates.io adapters ask their registries; Go modules and the desktop adapters, released by their tag, answer that they have no registry. `shiprig publish-plan` asks it, so an external plugin needs to implement it, and list `published` in its info capabilities, before `publish-plan` runs in a repo that uses it.
- **shiprig:** `shiprig pack --out-dir <dir>` builds the package file for each release a publish would push (`npm pack`, `dotnet pack`) into `<dir>/packages/` and writes `<dir>/publish-plan.json` recording each file and its sha256 integrity, as `changeset pack` does. `--from-publish-plan <file>` packs a plan made earlier. It's the build half of a split release; cargo releases are refused, since cargo can't publish a prebuilt crate.
- `--version` prints the bare version number (`1.20.3`) when its output isn't a terminal, so a script or CI step can read and compare it, as with `changeset --version`. In a terminal it still shows the banner. This applies to every rig.

### 🩹 Fixes

- **shiprig:** In prerelease mode, `shiprig publish` now publishes npm packages under the prerelease tag (`next`, say), as `changeset publish` does. It used to pass no tag, so a prerelease went out as `latest` and became what `npm install` picks. A new `--tag <name>` picks another dist-tag outside pre mode.

## 1.20.3

### 🩹 Fixes

- **changerig:** In a shallow clone (CI's default checkout), changelog entries from `@changesets/changelog-github` or `@changesets/changelog-git` no longer all link the release commit. As `@changesets/git` does, the commit that added each changeset is looked up by deepening the clone until it's found, instead of taking the clone's oldest commit, where every file looks added.

## 1.20.2

### 🩹 Fixes

- **shiprig:** `shiprig tag` and `shiprig publish` now create the `CHANGESETS_OUTPUT` (or `--output`) file even when there is nothing to tag, as `changeset git-tag` and `changeset publish` do. An empty file is how changesets/action and shiprig-action learn there were no tags; before, the file was missing, so a release run with nothing to tag warned, and failed when the action ran `shiprig publish` itself.

## 1.20.1

### 🩹 Fixes

- **changerig:** With `@changesets/changelog-github`, a changelog entry whose author can't be found no longer reads `Thanks ! -`. As in @changesets, "Thanks …!" is written only when there's a user to thank; the commit and pull request links stay.

## 1.20.0

### 🚀 Enhancements

- **rig:** npm packages now publish with no stored credential at all. Every wrapper package has a trusted publisher registered for the release workflow, so CI mints a short-lived credential from its own identity — nothing to expire, nothing to rotate, nothing to leak. Because the repository is public, npm also attaches a provenance attestation to each package, so anyone installing can verify which workflow built it.
  
  Republishing is idempotent as well: recovering a release whose npm step alone failed no longer stops at the first version that is already on the registry, which is the normal state of a recovery run and used to abort it.
- **rig:** npm packages publish with a short-lived credential minted from CI's own identity, instead of a stored token.
  
  npm's trusted publishing binds a publisher to one workflow file, and allows one per package, so the npm recovery path moved from its own workflow into the release workflow as a second job. `Actions → Release binaries → Run workflow` now asks which: a dry run, or re-publishing the npm wrappers for a release that already exists. The old `npm republish` workflow is gone; its job does the same work from the same published archives, checksum-verified.
  
  Publishing through CI's identity also attaches a provenance attestation to every package automatically, so anyone installing can see which workflow built it.
- **changerig:** changerig now matches @changesets v3. Changelogs put a blank line under each version heading, and a release with nothing of its own reads "No changes in this release." A peer dependent that falls out of range gets a patch, not a major. Prerelease mode moves consumed changesets into `.changeset/pre/` and keeps only the mode and tag in `pre.json`; a prerelease started on an older version migrates on the next `version`. Two changes need action: `version` with nothing pending now exits 1, and private packages are no longer versioned unless the config sets `"privatePackages": { "version": true }`.
- **shiprig:** `shiprig packages list --json` prints every discovered package for a script: its ecosystem, directory, current version, next version and bump when it releases, whether it is private or ignored, and the `CHANGELOG.md` its notes go to (with the section title when a stackspace shares the root file). Paths are relative to the repository root.
- **shiprig:** `shiprig publish` and `shiprig tag` speak @changesets v3's output contract. With `--output <file>` or `$CHANGESETS_OUTPUT` set, each appends a `{"type":"git-tag","tag":…,"packageName":…}` line per tag it creates, skips a tag already present locally or on the remote, and leaves pushing to the caller, as `changeset publish` does. A release action can then push exactly those tags and create a release for each.
- **shiprig:** `publishDirs` publishes packages a build generated rather than ones anyone checked in.
  
  Some packages never exist in the tree. rigsmith's own npm wrappers are written under `npm/dist/` from the release archives at publish time, and are gone after a clean — so discovery finds none of them and `shiprig publish` published nothing. Name them as repo-relative globs under the ecosystem block in `.changeset/config.json` (`"node": { "publishDirs": ["npm/dist/*"] }`) and they publish like any other package, OIDC trusted publishing included.
  
  They are never versioned — the build that produced each binary already stamped its manifest — and a glob matching nothing is not an error.

### 🩹 Fixes

- **rig:** A failure in one publishing channel no longer withholds another.
  
  A release publishes in sequence — the GitHub release, then npm, then the winget submissions — and a step is skipped when an earlier one fails, whatever its own error handling says. So when 1.19.0's npm credential expired, all five winget packages were silently skipped: the release was out, the manifests needed no changes, and nothing was submitted or reported. The claudeRig UI release had the same shape, where a failed Homebrew cask push would take its winget submission with it.
  
  Both now depend on the only thing a winget submission needs — a published release with archives to point at — checked directly rather than inferred from whether the build step as a whole succeeded, so a release that published its assets and then failed on a tap push still reaches winget. The dry-run artifacts survive a later failure too; they are most wanted exactly when something went wrong.
- **changerig:** `changerig status` now gates the way `changeset status` does in @changesets v3. It fails when a package that would version changed since `--since`, or the base branch by default, and there is no changeset, which is now checked even without `--since`. With nothing pending and nothing changed it exits 0 instead of 1, and `--output` writes an empty plan, so a script can tell "nothing to release" from an error. Ignored packages, and private ones that are not versioned, no longer trip the gate.
- **changerig:** Two packages with the same name are now an error, naming both, instead of one silently standing in for the other. Changesets name packages by name, so an npm package and a Go module both called `shared` used to share one bump and changelog, and a second npm package with a name already taken was dropped from discovery without a word. Rename one, or narrow discovery so only one is found (`paths`, an ecosystem's `sourcePath`, or a regex ecosystem's `packages` list); `ignore` can't separate them, since it matches by name too.
- **shiprig:** `publishDirs` says something when it cannot do what you asked.
  
  Four ways it could publish fewer packages than intended and report success anyway: a `publishDirs` written as a string rather than a list decoded to nothing and took the no-config path; a matched path that could not be inspected was skipped like a non-directory; a `package.json` that was itself a symlink out of the repository was read anyway, after the directory had been checked; and two generated directories claiming one package name silently published whichever sorted first. Each is now an error naming what it found. A configured glob that matches nothing stays a non-error — before the build that writes those directories has run, empty is correct — but it now says so, because a publish that shipped none of the generated packages otherwise looked exactly like one that had none to ship.
- **shiprig:** `shiprig release --from <step>` no longer silently skips steps an unfinished release never ran. When a release stops partway, shiprig remembers the step it stopped at, and a later `--from` past it is refused with the steps it would skip: resuming "from publish" after a failure at `commit` used to publish packages `build` never built. Resume from the step shiprig names, or pass `--force` to skip them anyway. Every `--from` run now also lists the steps it skips.
- **shiprig:** Generated packages are published, and only published: they are no longer git-tagged, and they publish at the access their own manifest declares.
  
  Review caught both on the `publishDirs` work before it shipped. Packages named by `publishDirs` were joining the workspace's own package list, so the tagging phase would have pushed a ref per wrapper — 41 of them, on every release. And they inherited the workspace-wide `access`, which for a repo configured "restricted" would have published scoped public packages privately, or failed outright. Each generated manifest now carries `publishConfig.access` and that wins for it.
  
  `publishDirs` globs must also stay inside the repository: `../elsewhere/*`, an absolute path, or a symlink resolving outside it are refused, rather than becoming a directory the publisher runs npm in.
- **shiprig:** `shiprig publish --dry-run` no longer waits on the registry one package at a time.
  
  A dry run asks each registry whether a version is already published — that is what lets it report `already published` rather than `would publish` — and it asked serially, so the wait grew with the number of packages. A release generating 41 npm wrapper packages took 29 seconds at 27% CPU to say what it would do; it now takes under 6.
  
  The probes run concurrently, bounded so a large workspace cannot open a connection per package. The report is unchanged, including its order: it reads in workspace order, not the order the answers arrive, so a dry run still reads exactly like the publish it previews. A real publish is untouched — still strictly sequential, still stopping at the first failure rather than racing more uploads out.
- **shiprig:** The generated npm packages declare the repository that builds them, which publishing through OIDC requires: npm attaches a provenance attestation automatically when a public repository publishes that way, and provenance needs the manifest to name its repository.
- **shiprig:** `shiprig packages` (including `packages list --json`) and `shiprig doctor` work in a repo with no `.changeset/` directory, listing every package with nothing releasing, where they used to fail reading changesets. `shiprig release` in such a repo now skips the `version` step as having nothing pending, so a publish-only release works. `changerig status` and `version` still require `.changeset/`, as `changeset status` does.
- **shiprig:** The release action reports scoped packages it published. Its parser split a package coordinate at the first `@`, which a scoped name begins with, so `published @scope/pkg@1.2.3` matched nothing: those packages fell out of `publishedPackages` entirely, and a release publishing only scoped packages reported publishing none.
- **shiprig:** `shiprig release` skips the `version` step when nothing is pending, instead of failing on it, so a release that only publishes what is already versioned still runs. Private packages versioned with `privatePackages.version` get no git tag or forge release unless `privatePackages.tag` is also set.

### 📖 Documentation

- **shiprig:** The per-ecosystem publish config is documented where it actually lives, under the key it actually uses: `.changeset/config.json`, keyed by ecosystem id — `node` for npm packages, not `npm`. Both docs said otherwise, and a block under an unrecognized key is never read and never complains, so anyone who followed them configured nothing at all and got no warning.

## 1.19.0
### 🚀 Enhancements

- **clauderig:** `mcp list` and `mcp get` now say whether each MCP server will exist on your other machine, and the answer is more often "no" than people expect.
  
  Every place Claude Code stores an MCP server is outside the tree clauderig syncs. User- and local-scope servers live in `~/.claude.json`, which sits *beside* `~/.claude` rather than inside it — so a backup that has run nightly for a year carries none of them, and nothing has ever said so. Project-scope servers do travel, but through your own repository rather than through the backup; what does not travel with them is the approval, which is recorded in the gitignored `.claude/settings.local.json`, so a fresh clone is asked again.
  
  A `TRAVELS` column carries the verdict, with the details below it: which env or header values are committed to your repo in plain text, and which absolute paths are spelled for this machine only and will fail to start elsewhere. `mcp list --json` emits the same as records for a script to gate on.
  
  `recent --json` is new alongside it, matching `search --json`.
  
  Two smaller fixes: a file the publication audit condemns is now taken back out of the staging tree instead of being left there, one permissive run from being committed; and the dashboard's shortcut legend is derived from the actions actually on screen, so it can no longer name a key that does nothing.
- **clauderig:** `clauderig account prepare <account>` readies an account's session profile and prints its `CLAUDE_CONFIG_DIR`, for programs that launch `claude` themselves. It does everything `run` does short of starting Claude Code and never touches your machine-wide login. `--json` returns one object, and on refusal a stable `reason` a launcher can branch on: `no-such-account`, `ambiguous-account`, `unmapped-directory`, `no-tokens`, `session-unknown`, `profile-desync` (the profile was re-logged as a different account inside a session), or `failed`. A success always reports `session: ok`.
  
  Two resolution fixes that reach every `account` command: an exact email stored for two organizations is now refused as ambiguous with the ids to use, instead of silently picking one; and a directory mapped to an account that no longer exists is reported as such, instead of as "not mapped".
- **codexrig:** sync your Codex CLI configuration across machines, and run several Codex logins side by side.
  
  The fifth rig does for the Codex CLI what claudeRig does for Claude Code. It copies your setup — `config.toml` and any named profile overlays, `AGENTS.md`, skills, prompts, rules — into a private git repo of your own, rewrites machine-specific paths so it lands correctly on a computer laid out differently, and refuses to publish anything that still looks like a credential.
  
  ```sh
  codexrig init            # a private remote, and the hooks that keep it current
  codexrig global trust    # let Codex actually run them
  codexrig sync
  ```
  
  Your login is never in the backup. `auth.json` is excluded, and a value that looks like a token — anything under an `[mcp_servers.*.env]` table, for instance — is replaced with a sentinel that a restore swaps back for the machine's own value. A restored machine runs `codex login` once for itself.
  
  **Your conversations are not backed up unless you ask.** `codexrig config set syncSessions true` turns rollouts on. They are large, and resuming one on another machine is not a proven round trip yet, so carrying them is a backup rather than portability — and every surface says which mode the machine is in, so nobody assumes otherwise.
  
  **Several logins on one machine.** `codexrig account add` tracks the login you are signed in as; `codexrig account run work` starts Codex as that one without disturbing the others, each in its own `CODEX_HOME`, with your setup shared in so they differ only in who they are. `codexrig account switch` changes which login a plain `codex` uses, and refuses while Codex is running — a live session holds the credential it started with, and swapping underneath it leaves it unable to refresh.
  
  **One thing to know about the hooks.** Codex will not run a hook until its hash is recorded in `config.toml`, and it says nothing at all when it declines. That makes installed-but-untrusted the quietest possible way for a backup tool to stop backing anything up, which is why `install` tells you to run `trust` every time and `codexrig doctor` asks Codex directly rather than checking that a file exists.
  
  Three things differ from claudeRig because Codex differs, and each would have failed quietly if ported straight across. Codex writes absolute paths as TOML table *keys* (`[projects."/Users/you/Git/thing"]`), so a rewriter that walks only values leaves a restored config trusting a directory that does not exist. Codex's configuration is TOML, so it goes through a real codec rather than a second suffix test — a raw-file path would carry `config.toml` past field-level redaction entirely. And a rollout records its working directory *inside* the conversation, so codexRig never rewrites one: `codex resume --cd` is the answer when a directory moved.
  
  **Large conversations.** A rollout past 8 MiB is stored in the repo as content-addressed parts rather than as one blob, so adding a turn costs a chunk instead of a copy. This matters more than it sounds: the biggest rollout on the machine this was built against is 172 MB, which is over the default per-file cap — so without it, the longest conversation you have is the one thing never backed up. Chunked, it becomes 44 parts and a 4 KB index, and one more turn rewrites one of them.
  
  `codexrig peek` reads another machine's session straight out of the repo without restoring anything, and `peek get` copies just that one session onto this machine. `codexrig ledger` remembers a session after its body ages out of the retention window, so a search for an old conversation says "this existed, and here is the command that recovers it" rather than nothing. `codexrig repo status` says what the backup holds by category, because a byte total on its own points at the wrong lever.
  
  `codexrig account map <account>` binds a directory, so a bare `account run` anywhere under it picks that login.
  
  `codexrig doctor` is where the quiet failures become sentences, and `docs/CODEXRIG-PARITY.md` lists, feature by feature, what is built and what is not.
- **brewrig:** keep several machines on the same Homebrew software, and the same versions of it.
  
  The sixth rig. Each machine publishes what it has *deliberately* installed to your own private git repo, and installs whatever the others have that it doesn't. `brewrig init` on both Macs is the whole setup.
  
  It deliberately does not sync a Brewfile. `brew bundle dump` into a shared folder is the obvious answer and it fails in three specific ways: a single file is last-writer-wins, so the other machine's ad-hoc installs are invisible until they are overwritten; `--cleanup` is the only removal story and it uninstalls everything not listed; and a flat list cannot tell "the other machine hasn't installed this yet" from "the other machine deliberately removed it", which are the two cases that need opposite responses. So each machine writes only `machines/<name>.json` and the union is derived — which also means two machines syncing at once touch disjoint paths, so git has nothing to merge. That is about content, not about writes: two brewrig processes on ONE machine share a clone, and they are serialised by a lock. A run that loses that race is refused with a clear message and succeeds when you run it again, rather than quietly replacing the other one's work.
  
  What gets published is `installed_on_request`, not the dependency closure and not `brew leaves`. The closure would turn every upstream dependency change into drift. `leaves` is subtly wrong in the other direction: it means "nothing depends on this", so it drops a tool you installed on purpose the moment anything else picks it up as a dependency — on the machine this was built against it silently omits `ffmpeg` and `python@3.14`, 39 packages where 41 were asked for.
  
  Nothing is uninstalled to make machines match: a package only one Mac has is not drift, it is something the other has not caught up on. The single exception is a package you deliberately removed, which is recorded as `retired` with a timestamp and offered on the other machine one prompt at a time, naming who removed it and when — never in a non-interactive run, where it reports the count and changes nothing. Answer "keep" and that refusal is published as an `acknowledged` entry stamped with the retirement it answered, so you are not asked again — while a later, separate retirement of the same package still is. (It is deliberately not an opt-out: an opt-out means "do not install this here", and it is cleared the moment the package is installed, which it is.) A reinstall outranks a retirement by timestamp, which is what stops the two machines deadlocking: A uninstalls, B reinstalls it on A, A uninstalls again, forever.
  
  `status` separates three things that a Brewfile collapses into one, because they have three different fixes: **missing** here (`apply`), **outdated** against upstream (`update`), and **skew** — the machines on different versions of the same package (`update` on whichever is behind). Skew is the usual reason two Macs "have the same things installed" and still behave differently, and it is invisible to a dumped Brewfile.
  
  Unlike its siblings brewrig ships for macOS and Linux only, since Homebrew does not run on Windows: no winget or Scoop entry, and the install script skips it there instead of failing.

### 🩹 Fixes

- **rig:** The release workflow's dry run builds under the last CLI version again, rather than under the window's tag.
  
  GoReleaser takes its version from `git describe` when there is no tag to build from, and since the claudeRig UI started shipping on `ui/vX.Y.Z`, the newest tag in this history is usually the window's. That version is not merely the wrong number — it contains a slash, and the slash goes everywhere the version does: archives came out as `dist/changerig_ui/…`, a directory nobody asked for, and the casks as `version "ui/v0.3.0-SNAPSHOT-…"` pointing at `…/download/ui%2Fv0.3.0/…`.
  
  Tag pushes were never affected: the ref is the version. But the dry run is the one run whose whole purpose is to prove packaging works before a real release, and it had quietly stopped proving it. It now names the last `v*` tag explicitly, which passes over the window's tags without having to know anything about them.
- **rig:** The Homebrew casks no longer strip the macOS quarantine attribute, which also ends the deprecation warning every `brew upgrade` printed.
  
  Each cask ran `xattr -dr com.apple.quarantine` over the staged binary after install, from the days when releases were unsigned and Gatekeeper would refuse to run them. They are Developer ID signed and notarized now, so a quarantined binary passes on its own — checked by quarantining a released 1.18.0 binary by hand and running it.
  
  That makes the hook a check being disabled on every user's machine for a check that now passes. Homebrew had independently deprecated the `postflight` stanza GoReleaser emits for these hooks, so each upgrade printed a warning naming our tap; GoReleaser has no way to emit the replacement, its cask hooks being pre/post install/uninstall and nothing else. Removing the hook settles both.
  
  If a release ever ships unsigned, cask installs will now be blocked rather than quietly working. That is the correct failure: the answer is to sign the release, not to turn Gatekeeper off for everyone who installs it.
- **clauderig:** The MCP travel verdict now checks whether `.mcp.json` is actually committed, and stops giving absolute paths under your home a pass.
  
  "It travels with your repo" is a claim about git, so it is now checked against git: a `.mcp.json` that is gitignored or was never added reads `no`, because a clone does not get it, and if git cannot be asked the column reads `unchecked` rather than guessing.
  
  Every absolute path is reported, including one under `$HOME`. Rewriting paths for the next machine is something clauderig does to files it carries, and it does not carry this one — git moves `.mcp.json` byte for byte, so a path under your own home is exactly as broken on a machine with a different home. Arguments are named individually (`args[3]`), and UNC paths (`\\server\share\…`) are recognised as absolute.
  
  Also: `recent --json` always emits `query`, matching `search --json`; and a condemned staged file that cannot be deleted is now reported instead of passing silently, because the refusal on its own reads as "nothing left this machine".
- **clauderig:** A transcript rewritten to the same size reaches the repo again.
  
  The sync engine treats a file as unchanged when its mtime and size both match the staged copy's, which is safe only for an mtime that identifies the contents — so it holds that mtime against a measurement of how finely the filesystem records time, and restages anything written close enough to the last run to have shared a tick with it.
  
  That measurement was wrong wherever the clock is finer than the loop taking it. It writes a file eight times and calls the smallest gap it sees the tick, so on an APFS Mac it reports 110µs one run and 220µs the next — for a filesystem that records nanoseconds. What it measures there is its own pace.
  
  Under-stating the tick is the dangerous direction: it narrows the window and trusts an mtime that says nothing about the bytes behind it, and a transcript rewritten to the same size then never reaches the repo. Over-stating it only restages a file that did not need it. So a measurement finer than any kernel tick — 1ms to 10ms, by configuration — is no longer believed.
  
  Found on Linux CI, where the kernel's coarse clock makes it reachable and where stat-ing a file between writes can persuade a recent kernel to stamp it finely, so the act of measuring changed the answer.
  
  codexrig's engine carries the same probe and the same floor. It had no test over it at all; it has two now.
- **clauderig:** A PEM header with no key after it no longer refuses the sync, or gets scrubbed out of the sentence it was mentioned in.
  
  The credential tripwire matched `-----BEGIN … PRIVATE KEY-----` and stopped there, so the header alone counted as key material. Because that verdict is about the FILE — credential material, cannot be redacted — anything that merely names the header refused every sync until the file was deleted by hand.
  
  Which is not a rare shape. A cached tool result holding a grep over a Nuxt project carried minified sourcemaps of `jose` and `@octokit/auth-app`, whose source compares against the header text: `privateKey.includes("-----BEGIN RSA PRIVATE KEY-----")`. Twelve headers, no key, sync refused. Deleting the file bought one run, because the session transcript that discussed the incident then refused the next one. Any runbook, code sample or conversation about PEM was a sync outage waiting to happen — including this project's own tests.
  
  The scan now asks what follows the header: a line break or a space, then PEM base64, allowing for the RFC 1421 attribute lines an encrypted key puts first. Escaped line breaks count, single (`\n`) and doubled (`\\n`) — a transcript records tool output that was itself JSON, so the same break arrives both ways.
  
  The text rule the scrubber uses gained the same requirement, and for the same reason. It used to run from the header to the end of the string unconditionally, which existed to keep the scrubber a superset of a scanner that fired on headers — so a mention of one had the rest of the sentence silently rewritten. With the scanner asking for material, that workaround was what remained of the bug.
  
  The old rule survives, named `HasPrivateKeyHeader` so the difference cannot be misread, for the one place it is still right: raw text read a line at a time, where the body is on the lines after the header and cannot be seen, so the header alone has to be enough.
  
  The two scrubbers were refusing on the marker for the same reason, one layer down: after the rewrite, a surviving header was read as a key the rule had failed to span. Nothing needs rewriting in a sentence that merely names one, so the header always survived and the transcript could not be scrubbed at all. Both now ask for material, which only a JSON record can reach — raw text carrying a header still refuses on the header alone, before the rewrite, because there the body is on lines the loop cannot see.
  
  Detection and removal are held to agreeing on every PEM shape, in both directions, because a disagreement either way is a defect: detected-but-unremovable refuses the sync for ever, and removable-but-undetected is prose rewritten on a guess. The grammar both sides use — an optional separator, optional RFC 1421 attribute lines, then twenty base64 characters — is now written once and shared, so they cannot drift apart again. The separator is optional because a key written straight after its header, with nothing between, is a shape the scan accepts and the rewrite therefore has to.
  
  The scan looks a bounded distance past each header, and running out of that distance is not an answer: a key can be pushed beyond any fixed window by padding the space after its header with attribute-shaped lines, and reading that as "no material" would publish it. An undecided read is treated as key material, so the bound costs a refusal on content nothing sane produces rather than a silent miss.
- **clauderig:** Bringing one Claude Desktop window to the front now reaches the window you asked for.
  
  Two bugs, stacked. The scan that found a profile's processes matched the `--user-data-dir` flag anywhere in a command line, and every Electron helper inherits it — one profile answered with its main process and a dozen renderers and utilities, and the raise went to whichever the scan happened to list first. A helper has no windows; raising one is a no-op or an error depending on how you ask.
  
  Underneath that, the raise itself used System Events to set a process frontmost, which does not work for a second instance of one application: raising the first Claude instance worked and raising the second did nothing at all, silently, with both holding a visible window. Activation is per-application, and two processes sharing a bundle cannot be told apart that way.
  
  Raising now goes through `NSRunningApplication`, which takes a process id — reached through JXA, since these binaries build without cgo. It needs no Automation or Accessibility grant, because nothing sends an Apple Event to another application, and a pid that is not an application (every helper) is refused rather than silently accepted.
  
  `desktop open <profile>` gained the same precision: it used to activate the application, so with two profiles open it could put the wrong window in front and report success.
- **clauderig:** A refused sync now says what was caught, in a sentence that agrees with its own count.
  
  `clauderig status` reported `Refused to push — 1 value look like credentials`, which is ungrammatical at the commonest count there is, and wrong about what happened: the journal entry for the same event said `1 file(s) are credential material`. One sentence had a plural verb beside a singular noun; the other named a different thing entirely.
  
  The distinction is not pedantry. A *value* means the redactor's key rules missed something inside a file worth syncing; a *file* means something is in the allowlist that should not be. They send you to different places, and the summary was naming the wrong one — so the sync report now carries how many findings were whole files, the journal records it, and both front ends render through one helper rather than each writing their own sentence about the same record.
  
  The window's activity feed draws the same distinction per finding, not just in the count above them. It listed every finding as `path (kind)`, and `private-key` is what both a PEM block inside a transcript and an `id_rsa` report — so a refusal could say "1 file" over two rows that looked identical. A whole file now reads `cli/skills/s/id_rsa (private-key file)`.
  
  Records written before this have no such count and read as values, which is how they were always rendered and the only honest answer for a record that never drew the distinction.
- **clauderig:** Six guards that had no working test now have one, found by breaking each one on purpose and seeing whether the suite noticed.
  
  None of this changes what clauderig does. It changes what would be caught if someone changed it by accident. The ones worth knowing about: a Desktop-only sync could have started deleting sidecars, `restore --dir` could have started writing roots you never named, and the gate that refuses a public backup repo had tests for URL parsing and nothing else.
  
  `cmd/clauderig/README.md` now describes the two ways a test ends up unable to fail, and how to sweep for them.
- **codexrig:** `mcp get --json` emits the same object `mcp list --json` does, and `repo status` counts a chunked rollout once at the conversation's size rather than as a pile of 4 MiB parts. A configured machine's custom folder tokens now reach path portability. The app-server client refuses further calls after a timed-out exchange rather than answering one message behind.
- A tool that is new to winget no longer holds back everyone else's update.
  
  winget's first submission for any package has to be made by hand, because komac updates a published manifest and a package winget has never seen has nothing to update. That failure used to abort the whole submission run before anything was sent — so the next release would have published no winget update at all, for any of the five CLIs, on account of `codexrig` being new. It is now skipped and named in the log, and every published package still goes out.

## 1.18.0
### 🚀 Enhancements

- **clauderig:** `clauderig desktop main` opens, or brings forward, the ordinary Claude Desktop — the one with no profile behind it.
  
  Once a profile window is open, that app is unreachable from the OS: every instance is one application as far as macOS is concerned, so the Dock icon, Spotlight and `open -a` all activate whichever instance is already running, which is the profile. There was no gesture anywhere that meant "the other one", and clauderig had no verb for it either — everything it launches, it launches against a profile.
  
  It scans before acting, because the two cases need opposite things. Nothing running: a new instance with no profile flag, which is what leaves it on the app's own data directory. Already running: that process is raised by pid, since asking the OS to activate the application is the problem restated. Launching over a running instance would give two machine-wide windows sharing one history, so a scan that fails refuses rather than guessing.
  
  Every path that leaves a window on screen prints the same warning, because the window is indistinguishable from a profile's on screen (the paths that return early have no window to warn about): it is not a clauderig profile. No account is bound to it, `open`, `quit` and `send` cannot name it, and it competes for `claude://` deep links. Its history is still backed up — sync walks it as the `desktop` root, the same as every profile — but whose sessions those are is whatever that install happens to be signed into.
  
  On macOS, raising a named window goes through System Events, so the first run asks for Automation permission and a refusal is reported rather than silently doing nothing. On Windows there is no equivalent worth the dependency: it says the window is open and names the process instead.

### 🩹 Fixes

- **rig:** A failing package no longer ends a `--all` run. Every package still runs, the closing line counts them (`✓ 33 ok  ✗ 1 failed  – 1 skipped`), and the error names each one — so a single CI log shows every broken package instead of only the first. The live dashboard already worked this way; the plain path now matches it, so a run reports the same thing whether or not stdout is a terminal.
- **rig:** `rig typecheck --all` no longer stops at the first workspace package that has no `typecheck` script — that package is now listed as skipped and every other package still runs. Same for `build`, `test`, `format`, `lint`, `clean` and rebuild's All packages. A script that runs and fails is still a failure and still fails the run; a run ends with a count like `✓ 34 ok – 1 skipped`.

## 1.17.0
### 🚀 Enhancements

- **rig:** `rig stack propose` now names the packages your branch gets from the stackspace instead of a feed, so you find out before a bare checkout fails to restore.
- **rig:** New `rig stack pack` builds a member's packages from inside the stackspace, where cross-member references resolve from source — a bare checkout of a proposed branch cannot.

### 🩹 Fixes

- **rig:** `rig stack` now reaches private upstreams and forks with your `gh` login, for pushes as well as fetches; re-imports a member you had removed; fails with a clear error instead of quietly recording an import that fetched nothing; and says in `status` and `pull` when a member's directory is missing instead of calling it up to date.
- **rig:** `rig stack pull` now names the manifest when it is the only uncommitted file, and says to commit it and pull again.
- **rig:** `rig stack pull` now accepts a conflicted pull you resolved and committed by hand: the re-run records the cursor instead of refusing that the prefix "holds changes of its own".
- **rig:** `rig stack pull` and the import no longer read FETCH_HEAD: each fetch lands on a ref named for that call alone, so two rig processes in one stackspace can no longer merge each other's fetch while recording their own as the cursor.
- **clauderig:** Keep restored memory links inside the selected restore folder and report unexpected link-creation failures.
- **clauderig:** The sync pull fast-forwards onto the commit it fetched, named by sha, rather than onto whatever FETCH_HEAD holds by the time the merge runs.

## 1.16.0
### 🚀 Enhancements

- **rig:** rig stack: `rig stack status` now lists each member's topic branches under it and says where each one went — the branch on your fork carrying its pull request, whether that branch has moved since it was proposed, whether a pull left the topic behind, or that it has not been proposed yet. Recorded in the manifest as `proposals`, written by `propose --from`.
  
  `lastPropose` could not answer this. It holds one branch per repo and is overwritten on every propose, which was enough while a proposal meant the whole prefix and only one could be in flight; two topics for one member are two pull requests. It keeps its own job, naming the branch a rebuild reconstitutes from.
  
  Only what git cannot be asked is recorded: the fork branch and the commit that was sent. Which topics exist, which member each touches and whether a pull left one behind are derived from the repository every time, so a branch deleted after its pull request merged stops being listed rather than leaving the manifest claiming work that is not there. The commit is what keeps a topic recreated under a previously-used name from inheriting the old destination.
- **rig:** rig stack: `propose --from <branch>` proposes one topic branch of the stackspace instead of everything the prefix carries, so a second fix in the same project can be its own pull request rather than showing the first one's changes too. Keep each in-flight fix on a branch rooted where that member was imported — `stack-pr-<name>` is the recommended naming, and a bare `--from reader-wedge` finds it — while `main` merges them and stays the fused line you build and test. An exact branch name always wins, so the convention stays a suggestion.
  
  A topic rooted on the import holds upstream plus its own change and nothing else, so there is no patch to replay and nothing that can fail to apply as histories intertwine. Branch off a line that already carries another unmerged fix and the topic contains that fix too, so `propose` lists the commits it is sending and you see the unexpected subject before a reviewer does.
  
  A `pull` leaves topics behind: their trees are upstream as it used to be, and proposing one would present everything upstream landed since as reverted. `propose --from` now refuses such a topic, and `pull` and `status` name them so you find out when it happens rather than days later. They are not re-rooted for you — an import merges into your integration line, which has already merged your topics, so any base derived from it would fold the fix back in.
  
  `--from` needs `trackBranch` and keeps it current with everything the prefix holds, because `rig stack init` rebuilds from it. `rig stack status` also reports how many commits a prefix diverges by and lists the `stack-pr-*` topics in flight.
- **rig:** `rig stack setup` — the one command a freshly cloned stackspace needs.
  
  It installs the fusion engine, reconstitutes the members, writes the build
  overlay and prints the status, in an order where each step can see what it is
  judging. The obvious order did not: `doctor --fix` is what installs the engine,
  so it had to run first, and with no members imported nothing crosses between
  them — so the overlay looked left over and `doctor` advised deleting it. `wire`
  went further and deleted it. Both now defer while any member the manifest names
  is missing, and point at `setup`.
  
  `rig stack init` also writes a `README.md` when the repository has none,
  generated from the manifest: what a stackspace is, the member table, how to set
  it up, and the two things a seed cannot show — the directories are absent on
  purpose, and work leaves through `propose` rather than a push. `wire` refreshes
  it. **Delete the marker line at the top to make the file yours** — editing it is
  not enough, since a file still carrying the marker is one rig rewrites.

### 🩹 Fixes

- **rig:** `rig stack` commands no longer fail with "josh-proxy exited before becoming
  ready". The engine is handed a free port, and in the moment between rig letting
  that port go and the engine binding it, something else can take it. Rig now
  notices the port was taken and starts again on another one, rather than
  reporting the command as failed.
- **clauderig:** The worktree guard now catches agents that isolate themselves.
  
  A subagent launched with `isolation: "worktree"` creates the same
  `.claude/worktrees/<name>` checkout the guard refuses `EnterWorktree` for, and
  went straight past it — one was created in a guarded repo. Both routes are
  closed now, including `git worktree add` aimed at that directory. Removing one
  is still allowed, since that is the way out.
  
  `clauderig doctor` also reports worktrees it finds under `.claude/worktrees`.
  They are invisible to `rig worktree list` and never reaped by `rig prune`, so
  they accumulate unseen — one repo had 28 registered before anyone looked.
- **clauderig:** `clauderig sync` no longer misses a transcript that was rewritten without its
  timestamp moving. Sync decides a file is already backed up by comparing its
  modification time to the copy it staged last time, and two writes close enough
  together share a timestamp — so the second one was skipped, the backup kept the
  earlier content, and nothing said so. How close is "close enough" depends on
  the filesystem, so sync now measures that and stages the file again when a
  timestamp is too near its own last run to be evidence. On the filesystems most
  machines use the window is well under a millisecond and nothing changes.

## 1.15.5
### 🩹 Fixes

- **clauderig:** `clauderig doctor` now checks this machine under the name it actually has.
  
  It built its environment with the placeholder identity — the literal name `this`, which clauderig uses for a host whose name cannot be resolved. That name is load-bearing history here: a machine that failed to resolve once registered a ghost device under it that sat in the synced registry from June to August 2026 before being removed by hand.
  
  Nothing writes from the doctor, so it never registered anything. But the machine it was given decides which root locations resolve, so a machine with a per-machine root override keyed by its real name had that override ignored and was told its paths resolve — when they resolve to somewhere else. Measured on a machine with no overrides the two agree exactly, which is why this went unnoticed.

## 1.15.4
### 🩹 Fixes

- **rig:** `rig worktree new --dry-run` created the worktree.
  
  So did `rig worktree rm --dry-run` remove one. Both do their work in process
  rather than by shelling out, so neither passed through the place where
  `--dry-run` is otherwise honoured, and the flag was accepted and ignored.
  
  They now say what they would do and do nothing — not even creating the parent
  directory, since an empty `<repo>-worktrees` left behind is still not "nothing
  happened".

## 1.15.3
### 🩹 Fixes

- **clauderig:** Stop warning about staging that is simply waiting for the next sync.
  
  Loose changes in staging are what the time between syncs looks like: the live
  tree keeps moving and the next scheduled sync takes what has accumulated. Amber
  there meant the window sat at "needs attention" for most of every interval while
  nothing was wrong — and a warning that is usually on is one nobody reads.
  
  Both the window and `clauderig status` stay quiet until the interval has passed
  twice without a sync landing, which means the hook is not firing or a sync is
  not finishing. They call the same judgement rather than each making it, since
  making it twice is how they came to disagree.

## 1.15.2
### 🩹 Fixes

- **rig:** Fix the suggested stack seed location when working inside nested Git repositories.
- **clauderig:** Forget a deleted `.gitattributes` before reading Git attributes.
  
  `git check-attr` falls back to the index for a file the working tree no longer
  has, so a `.gitattributes` that stops being synced goes on governing the backup
  after it is deleted — invisible, refusing every publish, and with nothing left
  on disk to remove.
- **clauderig:** Remove missed API keys from existing conversation backups and avoid false secret warnings. Fix sync failures caused by Git ignore rules.
- **clauderig:** Unblock syncing when transcripts hold credentials the scrubber never got to.
  
  Three faults compounded into a sync that refused on every run and re-did all of
  its work each time:
  
  - A transcript quoting a PEM private key was refused rather than scrubbed, even
    though the scrubber gained a rule for exactly that shape. The refusal now
    applies only where it has to — a key block in raw text, whose body runs on
    into lines a line-at-a-time rewrite would copy through untouched. Inside a
    JSON record, which is what every transcript line is, the block is scrubbed.
  - The marker recording what a run scrubbed was written past the tripwire, so a
    refused run never recorded it. Every later run then re-scrubbed every
    transcript in the tree — thousands of files — before refusing on the same
    finding. It is now written once the staging pass is done, whatever the
    tripwire goes on to say.
  - A staged transcript whose live source is gone (a deleted worktree, an
    archived project) was never walked again, so it kept whatever it held when it
    was staged. If that predated redaction, no setting could ever clear it. The
    run that turns redaction on now scrubs those staged copies in place.
- **clauderig:** Never sync a `.gitattributes` from inside a synced tree.
  
  The backup is a Git repository, so one of these arriving as ordinary content
  stops being content and starts governing how the backup stores every file
  beside it. One ships inside a plugin marketplace clone reading
  `* text=auto eol=lf`, which re-enables exactly the byte conversion the backup
  exists to prevent — publication refused, and deleting the file did not help
  because the next plugin update brought it back. It is now pruned by name at any
  depth, like `node_modules`.
- **clauderig:** Stop scanning unchanged staged files twice per sync.
  
  The unchanged path re-read and re-scanned every staged file on every run, then
  the audit read the whole tree again — two full passes over gigabytes to
  conclude that three files had moved. It now consults the verdicts the audit
  already reached, and reads anything it cannot account for.
  
  Read-only, and narrow: the audit writes those verdicts, and only when it finds
  nothing anywhere in the tree. A file staged by an older clauderig, which no
  audit ever vouched for, still fails the sync until it is dealt with.
- **clauderig:** Fix a rare sync-lock issue that could allow overlapping syncs.
- **clauderig:** Stop re-reading the whole backup on every sync.
  
  The pre-publication audit read all of staging on every run, whatever had
  changed — nearly four minutes here to conclude that three files had moved, and
  twice per publish. It now reads with a worker per core, and remembers which
  files it found clean by size and mtime, so a run reads only what has moved
  since. On a 1.8 GB tree: 3m52s to 27s cold, and 75ms warm.
  
  Nothing is taken on trust that has not been read at exactly that size and
  mtime. Findings are never cached — they are reported again on every run until
  they are dealt with — a run that found something leaves no verdicts behind at
  all, a packed transcript is always read through its parts, and the cache is
  discarded whole when the scanner learns a new credential shape.

## 1.15.1
### 🩹 Fixes

- **clauderig:** A sync killed mid-run no longer stops the machine syncing for twenty minutes.
  
  The lock a sync holds records the process holding it, but the check that breaks an abandoned one only asked how old it was. So a hook terminated with its shell — which happens whenever a session ends mid-sync — left a lock that every later sync honoured for the full twenty minutes, reporting `another sync is running — skipping` while nothing was. Seen twice inside a quarter of an hour on one machine.
  
  It reads the pid that is already in the file. A lock whose holder has exited is stale whatever its age, so the next sync takes it immediately. This can only ever break a lock sooner: a pid that has been reused by something unrelated still answers alive, and the age limit still applies to a holder that is genuinely running.
- **clauderig:** `redactTranscripts` can now clear everything the tripwire refuses on.
  
  Two credentials could be detected and never removed, so a sync refused for ever with the scrubber already on and nothing left for its owner to try.
  
  A **PEM private key** was reported on its header alone, while the scrubber declined to rewrite PEM at all — so a transcript that merely quoted one blocked the machine's backups permanently. Key material is now removed from the header to the end of the string holding it, which covers the truncated case too: one file here carried four `BEGIN` markers and no `END`, because a transcript records what was on screen. The surrounding record stays valid JSON.
  
  A **JWT written straight after an escape** — `…turso.io\neyJ…` — sat behind a word character, and the word boundary added to the signatures in 1.15.0 made the scrubber skip it while the scanner still saw it. A JWT's own shape is three dot-separated base64url runs, which prose does not produce, so that rule needs no boundary and now has none.
  
  A test now holds the rule behind both: anything the scanner detects, the scrubber must be able to remove. On the machine that found this, 26 flagged files go to none.

## 1.15.0
### 🚀 Enhancements

- **rig:** `rig stack seed` names the seed by convention. A seed repository is not a project you clone and work in — it is the few kilobytes `rig stack init` rebuilds a whole stackspace from — and nothing in a list of repositories said so. The convention is `rigstack-<something>`: the interactive prompt now offers one derived from the stackspace's own directory (a stackspace in `acme-2.4/` offers `../rigstack-acme-2.4`, and an already-prefixed name is not doubled), and the help and docs use it throughout. The suggestion is anchored beside the stackspace rather than beside you, since `rig stack` runs from any directory inside one and a seed has to land outside every repository. Only a suggestion — the prompt is editable and the argument form takes whatever you type.

### 🩹 Fixes

- **rig:** `rig stack pull` no longer refuses forever once a member's work has been proposed.
  
  With work on a fork branch and upstream moving on, pull merged the two correctly and then reported failure anyway: `libfoo/ holds changes of its own, and moving it to <commit> needs the directory replaced`. Retrying never helped, and the advice it gave — send them first — could not be followed, because the work had already been sent.
  
  The check exists for repinning a member to an older commit, where only replacing the directory can move it and replacing would discard. But a prefix also differs from upstream when a merge has just combined the two, which is the ordinary case, and the trees alone cannot tell those apart. It now looks at whether the merge moved anything: if it did, the work is done and there is nothing to replace. The protection against discarding unsent work is untouched and still guards the only step that discards.
  
  Two more, found behind it:
  
  `rig stack propose` recorded the branch it pushed to in `rig.stack.jsonc` and left the file uncommitted. `rig stack seed` then refused — a seed has to be a revision that exists — and a seed taken anyway carried the previous branch name, so rebuilding reached for work that was not there. Propose commits that record now, and only that file.
  
  A stackspace rebuilt by `rig stack init` from a member's proposed branch did not know its content was already on the fork, so the next propose pushed an identical commit. It records what it rebuilt from, and propose treats content already on the branch as nothing to send — after asking the fork about the branch it is actually proposing to, so neither a renamed branch nor one deleted since is mistaken for work that is safely elsewhere.
  
  Propose leaves a manifest you have edited yourself alone: the branch is still recorded, but committing it would put your unrelated change into a commit whose message describes something else.
- **clauderig:** Preserve backup bytes through Git clone, history and restore even when Git text conversion is enabled.
  
  Backup repositories now carry attributes disabling line-ending, encoding, keyword and clean/smudge conversions. Sync refreshes older indexes when installing these rules, and publication refuses overriding attributes that could rewrite scanned bytes. This protects both native transcripts and content-addressed chunks. Already altered historical blobs are not rewritten or silently accepted; recover those from an intact source or verified backup.
- **clauderig:** The secret tripwire no longer refuses a sync over ordinary English.
  
  1.14.0 started scanning every staged file for credentials, and the patterns it used were never anchored — `sk-` is the tail of **task-**, and `AKIA` matched inside any long uppercase run. On one machine that was 96 of 134 findings, and the sync had been refusing since, so it was not being backed up at all. Turning `redactTranscripts` on could not help: it scrubbed only `.jsonl` files, while the tripwire read everything, and the two disagreed about what counted as a credential.
  
  If your sync started refusing after 1.14.0, this is why, and upgrading is the fix.
  
  `redactTranscripts` now scrubs the whole conversation — the transcript, the tool results written beside it, and notes under `memory/` — deciding text from binary by content rather than by file extension. Your live `~/.claude` files are still never modified.
  
  It cleans what gets published from now on. It does not reach into commits already pushed; history that carries a credential needs `clauderig repo prune --before <date>`.

## 1.14.0
### 🚀 Enhancements

- **clauderig:** Add transcript chunking, on for new configurations and auto for existing ones, with immediate migration and native restore; scan complete staged text for credential signatures before publication; audit raw chunk indexes and clean/resumed merges before committing, avoid duplicate referenced-part scans, and preserve private profile directory modes on transcript restore
  
  Preserve project names that resemble chunk storage, detect long escaped JWTs, bound title previews, keep parked chunked sessions readable, and enforce native size limits after redaction.

### 🩹 Fixes

- **clauderig:** Translate embedded Desktop permission-reason paths during sync and restore across machines
- **clauderig:** The sync journal now records **which** files the size cap left out, and how big they were.
  
  A row in the activity feed reading `Synced 5 files, 2 files too large` names a conversation that did not get backed up without saying which one. `clauderig sync` prints the paths as it runs, but the journal — the record that exists so an outcome survives the process that produced it — kept only a tally, so an hour later there was no way to find out. That is worse than the equivalent gap in the redaction count, because a redacted file is still in the repo and an oversized one is not there at all.
  
  The size comes with it. "Too large" invites exactly one question, and the answer decides what to do: a transcript a little over `maxFileBytes` is an argument for raising the cap, one at ten times the cap is an argument for leaving it behind.
  
  The list is capped at 25 files per record, like the redaction list, so a first sync over a tree of marathon transcripts cannot write a record longer than anything will show. The count stays the true total.
- **shiprig:** a library that describes the package it produces is discovered as one, even where nothing declares `IsPackable`, a `PackageId` or a version. A project carrying `PackageTags`, `PackageLicenseExpression`, `PackageProjectUrl`, `PackageIcon`, `PackageReadmeFile` or an item marked `Pack="true"` is saying what goes in its package; plenty of libraries say only that and let CI supply the version on the pack command line, and those were being skipped — in one workspace, five published libraries were invisible beside the demo apps and tests that correctly were. Read from the project itself, never an ancestor props file — repo-wide licence and author metadata says nothing about which projects beneath it pack. `IsPackable` false still wins, and assembly metadata that a non-packing project carries quite legitimately — `Title`, `Authors`, `Description`, `RepositoryUrl` — is not read as packaging intent.
- **shiprig:** a props file that sets `IsPackable` false for everything and true again under a condition on the project's path is now read rather than tolerated. That rule is how a repo says "what is under src/ packs, what sits beside it does not", and since the condition went unevaluated, every project inheriting the props file came back packable — a workspace listed a repo's tests, benchmarks, gallery and AOT smoke test alongside the two libraries it ships. A condition testing `MSBuildProjectDirectory` or `MSBuildProjectName` with Contains, StartsWith or EndsWith, optionally negated, is now evaluated against the project's own path. Anything else — a comparison, a compound, a property not known here — is tolerated as a true exactly as before.

## 1.13.1
### 🩹 Fixes

- **rig:** `shiprig --version` and `changerig --version` now report the version you installed.
  
  Neither binary was given a version at build time, so both fell through to the description meant for a build from source — and every published copy, from every channel, introduced itself as `source build`, followed by a path on whatever machine it was unpacked onto and the timestamp of the download. There was no other way to ask: `shiprig version` is the command that versions *your* packages, not a report about shiprig. `rig` and `clauderig` were never affected.
  
  Both now carry a version seam filled at release time, in whichever file already calls into the CLI framework — beside `Execute` for shiprig, in `main` for changerig, matching what `rig` and `clauderig` respectively already do. A build from source still says so, which is the point of that description.
  
  A test reads `.goreleaser.yaml` and fails if any released binary lacks its version flag, so a fifth tool cannot join the release and ship unable to name itself.
- **clauderig:** A sync that was killed no longer stops that machine syncing for good.
  
  **Anyone on 1.13.0 should take this one.** The lock a sync holds records when it was taken, and 1.13.0 wrote that in nanoseconds while the check that breaks abandoned locks read it as seconds. A nanosecond count read as seconds lands tens of thousands of years in the future, so the lock's age came out negative and it never became stale.
  
  One interrupted sync — a laptop closed mid-run, a hook killed with the terminal — was enough. The lock file stayed, and from then on every automated sync on that machine reported `another sync is running — skipping` and did nothing. The machine looked fine and stopped being backed up, which is the failure clauderig exists to prevent. Nothing was lost: the transcripts are still on the machine, and the first sync after this fix picks up everything since.
  
  Locks written by earlier versions carry seconds and are still read correctly, so an upgrade mid-flight is safe either way.
  
  Found by Codex while reviewing the transcript-chunking work.

## 1.13.0
### 🚀 Enhancements

- **clauderig:** Three verbs that were only reachable from code are now on the command line: `clauderig merge`, `clauderig peek` and `clauderig device`.
  
  `merge` reconciles a staging repo that has diverged, using clauderig's own merge policies rather than asking you to hand-resolve a conflict between two machines' transcripts. `--abort` backs one out; `--json` emits what each file was resolved by, which is the record of a decision nobody was present for.
  
  `peek` reads another machine's sessions straight from the remote without merging anything into this one — `peek list`, `peek show <id>`, and `peek materialize <id>` to bring a single conversation over. Useful when you want one session from the desktop upstairs and not its entire tree.
  
  `device list` and `device remove <name>` inspect and clean up the synced device registry, which otherwise accumulates a row for every machine that ever synced, including the ones that no longer exist.
- **clauderig:** `clauderig repo` now says what the repo is made of, not just how big it is.
  
  A total says the repo is large without saying what it is large *with*, and the two have entirely different remedies: transcripts answer to retention, attachments to the allowlist, backups to not keeping them, history to a prune. Reading "1.62 GB" and reaching for a prune is the obvious move and, on this repo, the wrong one — 97% of the checkout is conversation, which no amount of squashing touches.
  
  ```
    what it holds
      transcripts                   1.58 GB   97%  1112 files
      attachments & tool output     28.9 MB    2%  1073 files
      plugins                        5.5 MB    0%  461 files
      Desktop session index          4.7 MB    0%  93 files
      memory                         1.7 MB    0%  501 files
      skills, commands & agents      922 KB    0%  59 files
      clauderig records              558 KB    0%  6 files
      Desktop config                 504 KB    0%  82 files
      transcript backups             118 KB    0%  1 file
  ```
  
  Anything under 2% of the checkout folds into a single `other` row, kept last whatever its size, naming its three largest members and counting the rest. A tail of rows all reading 0% buries the one line worth acting on under its own precision. It only folds when at least two categories qualify — replacing one named row with an `other` containing exactly it loses the name and gains nothing.
  
  Categories are ordered so the specific cases sit above the general ones that would otherwise swallow them: a `.pre-import` backup is a `.jsonl` too, and memory lives under `projects/` exactly like a transcript does. Both would land in "transcripts" under a naïve rule, which is the sort of thing that makes a breakdown quietly wrong rather than visibly broken.
  
  The walk reads metadata only, so it costs a stat per file rather than a byte of I/O per byte stored, and `.git` is skipped: history is reported separately and is not part of what the repo is keeping.
- **clauderig:** `clauderig repo` reports what the sync repo costs, and `clauderig repo prune` makes it smaller.
  
  The staging repo is the one part of clauderig that grows without anyone deciding it should. Transcripts are append-only and sync every few minutes, so each run stores another copy of a file that only got longer: history outgrows the content it is history *of*, steadily and invisibly, and the first sign is usually a push getting slow. There has been a size-triggered squash for a while, but it fires on a ratio nobody can see and answers a question nobody got to ask.
  
  `clauderig repo` prints the checkout size and file count, the size and number of commits behind it, the ratio between them, and the span of history still reachable. The ratio is the number worth watching and the one nobody works out by eye — on a real repo here it reads `1.62 GB across 3,391 files` against `2.91 GB in 285 commits`, or 1.8× the content.
  
  `clauderig repo gc` repacks loose objects, reclaiming space without touching a single commit — the remedy to try first, and usually the only one needed. `clauderig repo prune --before 2026-08-01` folds every commit older than that into a single base commit and keeps the ones after it, unchanged — same trees, same messages, same authors and dates. **The checkout does not change**: the files stay exactly as they are and only the record of how they got there is dropped. It rewrites the branch and force-pushes, which is what the automatic squash has always done, so other machines pick the new history up on their next sync.
  
  The kept commits are rebuilt with `commit-tree` rather than replayed with `rebase`. Each carries its exact tree across, so nothing is diffed, there is no conflict to resolve, and a replayed commit cannot end up with a tree that differs from the one it recorded. It also costs time proportional to the number of commits rather than to their content, which matters when a week of syncing is a couple of thousand of them.
  
  Rewriting history other machines share is interactive-only: it confirms in a terminal and refuses outright without one, with no flag to route around that. What it costs you is stated up front — sessions that retention deleted before the cutoff can no longer be recovered by `clauderig ledger backfill`, which reads them out of exactly the history this drops.
  
  It also says when history was last truncated. The oldest reachable commit is not when a repo started if it has ever been squashed — the root is then a commit the squash itself wrote — so reporting that date as the beginning turns discarded history into a repo that merely looks young. A real 2.9 GB repo here claimed to begin the previous morning, because the automatic squash had fired unprompted and nothing said so. A squashed root now reads `squashed <when> — earlier history was discarded` instead of a range.
  
  It also answers the question worth asking — how far back can I go — as a span rather than a date. `retained 28 hours` is read at a glance; `2026-08-27 08:18` makes the reader do arithmetic, and after a squash the answer is usually "less than you think", which is exactly when nobody does it. It will not fold closer than three days: the activity feed's file lists are read out of recent commits, and a prune that left one commit standing would take "what did that sync actually do" away with it.
- **clauderig:** `clauderig reroot <session-id> <dir>` re-files one session under a directory you name.
  
  Claude Code files a session under the directory it was launched in. Start in a folder that merely holds your projects, work in one of them, and the conversation is filed under the folder — so `claude --resume` opens it in the wrong place and it shows up in the wrong project's history. Measured here, 65 of 120 recent transcripts recorded more than one working directory.
  
  You name the session and you name the directory. Nothing is inferred, suggested or defaulted: which directory a conversation belongs to is a judgement only the person who was there can make.
  
  The mechanics are the point. Records recorded at the session's old root are rewritten to the new one, and the transcript moves into the project directory that root flattens to. **Records from deeper directories are left alone** — this is a re-root, not a rebase: nothing moved on disk, so a record naming `~/Git/thing/src` still names a real directory that is still there. `mv` remains the command for when a directory has genuinely moved and everything under it moved with it.
  
  It refuses to overwrite a transcript already filed at the destination, since that would be the same session filed twice and one conversation would be lost. It refuses while that session is running, matched on session id rather than on directory — several conversations run out of one folder at once, and blocking the move because a *different* chat is open there would be refusing for no reason. `--dry-run` reports how many records would change without touching anything.
  
  The next `clauderig sync` carries the change to your other machines.
- **clauderig:** clauderig now notices when a session is filed in two places, and says so.
  
  A conversation that continues in a different directory gets a **second transcript**: Claude Code files by working directory, so it opens a new one under the new slug while the first stays frozen at the moment the work moved. Both are real files with the same id. Anything resolving by directory — Claude Desktop, in particular — can open the frozen one, which looks exactly like the session losing everything after that date.
  
  **The tool was making this worse.** `TranscriptPaths` kept whichever copy the directory walk reached first and discarded the rest silently:
  
  ```go
  if _, seen := paths[id]; !seen {
      paths[id] = p        // first in walk order wins
  }
  ```
  
  That is alphabetical luck. A session whose stale copy sorted first was reported from the day it split, with nothing to indicate a complete copy existed. On a real machine this went the right way only because an uppercase directory name happened to sort before a lowercase one.
  
  The winner is now the copy whose **last record is newest**, ties broken on size and then path so two runs never disagree. The extra read only happens on the rare id that has more than one file, so the ordinary case costs nothing.
  
  The copies not chosen are **kept and reported** rather than dropped. `sessions.CheckHealth` finds both this and the fault it presents as — a Desktop sidecar naming a directory that no longer holds the transcript — and all three front ends call it:
  
  - **`clauderig doctor`** — a `session filing` check naming the sessions and the slugs holding them
  - **The dashboard** (`clauderig` with no arguments) — a warning line, only when there is something to say
  
  One implementation behind both, because two would eventually disagree, and disagreeing about whether a conversation is intact is the worst thing they could differ on.
  
  Parked, never deleted, into `~/.clauderig/parked/<timestamp>/` — and deliberately outside `~/.claude`, because a file parked there would be picked up by the next sync and handed back by the next restore, which is how the copy returns.
  
  It reports and never repairs by itself. Which copy is wanted is usually obvious and occasionally not: when two have genuinely diverged, each holding turns the other lacks, discarding either loses a conversation. When they have diverged the button is absent and the row says why, with the count of records that exist only in the older copy — a missing button is a mystery, and this is precisely the case where a person has to look. There is no flag to override it: "this copy holds three turns the other lacks" has no safe automatic answer, and offering one in a window is how somebody loses a conversation by clicking. `clauderig reroot <session> <dir>` re-files one deliberately.
  
  Found four such sessions on the machine it was written on.
- **clauderig:** Secrets pasted into a conversation can now be scrubbed out of the synced copy, and every sync says which files it redacted.
  
  A key in `settings.json` is a field, and the redactor has always caught those. A key you pasted into a chat is prose in the middle of a `.jsonl` transcript, and nothing caught it: the content rules stop at 64 KB and real transcripts run to megabytes, so they were never examined at all — the whole-file test also requires the file to be a single bare token, which no conversation is. A live key could reach the repo verbatim.
  
  Set `"redactTranscripts": true` in `.clauderig.json` and credential-shaped tokens are replaced with a placeholder on the way into staging. **Your `~/.claude` is never modified** — clauderig backs a machine up, it does not edit it — so the secret stays exactly where you left it and simply stops leaving the machine. Off by default, because rewriting the middle of somebody's conversation is not something a backup tool should do uninvited.
  
  The scrub is deliberately narrow: known vendor prefixes (Anthropic, OpenAI, GitHub, GitLab, Slack, AWS, Google) and JWTs, matched anywhere in a line. The generic high-entropy heuristic that backs the config redactor is *not* used here — a false positive there costs a redacted field nobody reads, while here it would rewrite the middle of a conversation with no copy of the original kept. A PEM private key is reported rather than rewritten: it spans a structure that cannot be edited safely, and half a scrubbed key is worse than a refusal that names the file. Transcripts are streamed line by line, so a 500 MB conversation costs a line of memory rather than 500 MB.
  
  Separately, `N secrets redacted` now means what it says. Every JSON file is redacted on every pass, and the count was tallied at redaction time, so it reported the whole tree's total on every row — `21 secrets redacted` sat beside syncs that had written a single file, and beside the row above and below. It now counts only the files a run actually staged, so most rows say nothing about secrets and the ones that do are worth reading.
  
  And the count names its files: the journal records which files were redacted and what kind of credential was found in each — paths and kinds only, never values. It is a map of where credentials turned up, which is worth having and is not itself a credential.

### 🩹 Fixes

- **rig:** `rig` starts immediately, and stops searching directories that are not projects.
  
  Run in a large directory — a home directory, a mounted share — bare `rig` showed nothing at all for a long time and then opened a menu. Two separate faults, both of which had to go.
  
  **It searched places that hold no project.** `detect.Root` walks up looking for `.rig.json`, a workspace manifest or `.git`, and returns the starting directory when it finds none — which reads exactly like finding one there. So in `~` or `C:\Users\John`, rig concluded the home directory *was* the repo root and went looking for projects in it, which means walking the whole thing.
  
  There is now `detect.FindRoot`, which also reports whether anything actually anchored the root. When nothing does, the menu says so and offers what still makes sense — `init`, `doctor`, `self-update` — and does no searching at all. No ecosystem detection, no capability probe, no tree walk. Build verbs are left out on purpose: they would have nothing to act on, and a menu whose entries all error is worse than a short menu that is honest.
  
  **And it did all of that before painting anything.** Discovery ran inside `newMenu`, so the banner appeared only once the filesystem was done — the slower the machine, the longer the tool looked broken. `newMenu` now returns immediately and discovery runs as a bubbletea command, so the banner is on screen at once with a line naming the directory being searched. Only `q` and `ctrl+c` are accepted while it works: a keystroke that silently does nothing is worse than one ignored on purpose.
  
  Project discovery also takes a two-second budget. Even inside a real repository a tree can be enormous, and the menu waits on it — stopping early finds fewer projects, which is a worse menu, while not stopping finds them eventually, which is no menu.
  
  One existing test claimed to cover "a repo with no recognized ecosystem" while its fixture was a bare temp directory that was never a repo. It passed because nothing could tell those two apart — the confusion this change is about. Its fixture now creates the `.git` its comment always implied.
- **rig:** `stack push --dry-run` is dry. The global `--dry-run` flag is accepted by every verb, and the stack verbs ignored it — so `rig stack push <repo> --dry-run` did the real push, fast-forwarding a repository you own with history you had asked only to see, and reported `pushed …` with the remote already moved. Now it runs the local filter, prints `would push <repo> to <upstream>:<branch>` and the commits that would go, one per line, and stops: nothing reaches the remote, and nothing local records a push — no take-back merge, no cursor move. `stack propose --dry-run` stops the same way, saying which commit it would push to which branch of your fork, without touching the fork, the `refs/rigsmith/propose/<repo>` ref, or the manifest's memory of the branch. No other stack verb writes to a remote.
- **clauderig:** Deleting a session now removes all of it.
  
  A Cowork session's sidecar sits beside a directory of the same name holding that session's uploads, outputs and audit log — one measured on a real machine was 14 MB. Only the sidecar was removed, so the session disappeared from every listing while its data stayed on disk. The same is true of a session filed under two project directories, which has two transcripts here: removing the newer one left the session still listed and still resumable.
  
  Both are now taken with the session. This is deliberately unlike `doctor`'s repair of a split session, which *parks* the extra copies rather than deleting them — that runs on a session you want to keep, and refuses outright when the copies have diverged. Deleting is something you asked for explicitly, having already been refused while the session was running and asked to confirm.
- **clauderig:** `clauderig device remove` now survives the next merge.
  
  When two machines' registries diverged, the merge combined them by taking every row from both sides. That cannot distinguish "the other machine never had this row" from "this machine deleted it", so a removed device came back from the other side's untouched copy — on the next sync, and every sync after that.
  
  The merge now reads the common ancestor: a row that one side dropped and the other left exactly as it was stays dropped, in either direction. A machine that has synced since the removal still comes back, because that one is a live machine again rather than the stale row you meant to clear out. With no common ancestor to compare against, both sides are kept as before — keeping too much is the safe way to be wrong about a registry.
- **clauderig:** Three ways a conflicted sync could quietly lose data, all fixed.
  
  A conflicted manifest was round-tripped through a struct that did not model `links`, so restore lost its record of which worktree project directories share a `memory/` directory with their main project. Links are merged from both machines now, and a test fails if the manifest ever grows another field the merge does not carry — the trap was never specific to links.
  
  A conflicted transcript had the local side deduplicated against itself before the remote's tail was appended. Two records that serialise identically are rare but not impossible, and the merge is not the place to decide someone's conversation contained one fewer turn than it does. The local file is carried over exactly as it was.
  
  The device and manifest mergers matched on filename alone, so a synced project of your own containing a file called `clauderig-devices.json` would be run through a merger that understands a different format entirely and rewritten as one. They match at the repo root now.
  
  Also: `clauderig repo prune` preserves merge commits inside the retained window rather than flattening them into a straight line, and moves the branch only if it is still where the rebuild started — so a sync that commits while history is being rebuilt is not discarded.
- **clauderig:** `clauderig repo prune` no longer force-pushes over work another machine pushed.
  
  It rewrites history and publishes the result, and it did that without ever looking at what the remote was actually at. A machine that had synced since this one last fetched held commits this history did not, and the force-push deleted them — from the remote, and so from every machine, with nothing to say it had happened.
  
  It now fetches before rewriting anything, refuses outright while origin holds commits this machine does not have (run `clauderig sync` first, then prune), and pushes with a lease against the sha it actually saw — so a machine that syncs during the confirmation prompt gets a rejected push instead of being overwritten. With no remote configured it folds locally and says so, rather than failing after the rewrite.
  
  Two related fixes to which commits it folds: it repacks-then-measures rather than trusting loose objects, and it folds only the leading run of commits that are wholly outside the retention window. Commit dates here are not monotonic — machines sync on their own clocks — and a commit inside your retained window could previously be folded away by an older one that arrived after it.
- **clauderig:** A sync that changed nothing now says so, instead of reporting the same file count as every other sync.
  
  JSON files can't be skipped on timestamp the way plain copies can — each one is read, redacted, portablized and re-marshalled on every pass, so there is no cheap way to know up front whether the result will differ. They were therefore written and counted every time, whether or not a byte moved. That made the "files synced" figure a property of the tree rather than of the run: it barely changed between syncs, so `clauderig status` and the UI's activity feed showed an unbroken column of one identical line, and the runs that did something were invisible among them. The produced bytes are now compared against the staged copy, and an identical result is left alone.
  
  So the journal records what a run did rather than what it looked at. Quiet runs — the common case, since syncs fire every few minutes against a tree that only moves when you are working — read `No changes — 1,035 files already current`. Redaction totals are no longer repeated on them, for the same reason they were noise: the redactor runs over the whole tree every pass, so its count says nothing about this run. Pruning and oversize refusals are still reported either way, because those happen to the staged copy whether or not anything new was written.
  
  It also stops rewriting a couple of thousand files an hour to produce identical output.
- **clauderig:** Turning `redactTranscripts` on now scrubs the transcripts that were already synced.
  
  It only ever applied to transcripts staged after the setting was enabled. Nothing about an already-staged copy changes when a setting does — same source, same timestamp — so the incremental skip declared it current and kept handing the unredacted copy back out on every restore, until the live transcript happened to change. Anyone who turned redaction on after noticing a key in a conversation was left with that key still in the repo. The first sync after it is enabled restages transcripts.
  
  An opaque `Bearer` token is now redacted from transcripts too. clauderig already treated one as a credential when it found it in a settings file; a transcript was the one place it survived. The rule is bounded deliberately — token charset, at least 24 characters, and obvious placeholders like `Bearer YOUR_ACCESS_TOKEN` left alone — because `Bearer` appears in every API example anyone has pasted into a chat, and a wrong guess rewrites their conversation with no copy kept.
- **clauderig:** The journal no longer sums two different retention numbers into one.
  
  `aged out` was `RetentionPruned + RetentionByAge`. The first is a deletion — staged files removed because they passed the window — and is an event, normally zero. The second is a file in the live tree that the sync declined to stage because it is already too old. clauderig never deletes from `~/.claude`, so those files stay where they are and are declined again on every run: the count is a standing property of your tree, not something that happened. Added together, the constant swamped the event, and a sync that genuinely pruned something looked identical to the thousands that didn't.
  
  They are now separate. `agedOut` is the prune, and is what gets reported. `tooOld` is recorded but kept out of the summary line, for the same reason the unchanged-file count is: it would repeat forever without ever meaning anything new.
  
  `clauderig sync` renames the per-root figure from `N aged out` to `N too old`, alongside the existing `N too large`. Nothing is aged *out* at that point — the file is simply left where it is. The separate `retention N aged file(s) pruned from staging` line was already the real deletion and is unchanged.
- **clauderig:** The session listing no longer hides sessions, and deleting one no longer reports success it did not achieve.
  
  Transcripts whose file timestamp fell outside the window were excluded without being read, on the reasoning that a timestamp moves forward and never back. That does not hold here: a restore rewrites whole trees and stamps them with the time it ran — one machine's tree had 541 transcripts inside the same minute — and the session hidden that way is the one you opened the listing to find. Every transcript in scope is now read; it was already a bounded read of the file's tail.
  
  `clauderig sessions delete` discarded the error from removing a session's sub-agent transcripts and reported the store fully cleared, leaving conversations on disk under a session the listing said was gone. It now reports the failure, and retries the directory even when the transcript itself is already absent — the state a previous half-failed delete leaves behind. It also refuses when it cannot determine whether the session is running, rather than reading a check that did not complete as "nothing is running".
  
  `clauderig reroot` accepts a session id in any casing, and rewrites the record's own `cwd` rather than the first path-shaped value in it — a record carries several, and rewriting the wrong one left the session filed exactly where it was.
  
  `clauderig search --json` now refuses `--raw` and `--all` instead of quietly emitting grep output to a caller expecting a document, and a session known only from the ledger keeps its project directory in that document, so the `resume` command it hands you does not run wherever you happen to be standing.
- **clauderig:** The automatic history squash was discarding history it never needed to, and saying nothing about it.
  
  `sync` squashes when `.git` outgrows the working tree by `squashFactor`. It measured `.git` as it found it — and every sync writes its objects **loose and undeltified**. Transcripts are append-only, so each version is nearly identical to the last and packs down to almost nothing, but only once packed. On a real repo here `.git` measured 2.93 GB of which **2.39 GB was loose**; the actual history was 559 MB, and GitHub reported the same repo as 562 MB. The squash fired on the inflated figure, collapsed a month of history to a single commit, and force-pushed it — buying nothing that `git gc` would not have given back for free.
  
  Sync now repacks first and re-measures before deciding. On that repo the threshold was 3.24 GB and a repack lands `.git` near 0.9 GB, so the squash simply does not fire.
  
  When it does fire it no longer collapses everything. It keeps whole days — 30 by default, `retention.squashKeepDays` — and cuts on a **day boundary** rather than at the moment the threshold happened to trip. The old behaviour left the root commit at whatever o'clock the sync ran, so a repo reported that its history began at 08:18 on a Tuesday, with the first kept commit eleven minutes later. "Everything before this date" is what the cut is supposed to mean.
  
  If a month is not enough relief, nothing further is folded and the ratio stays visible in `clauderig repo`. That is deliberate: a tool that keeps eating history until the number looks acceptable is how a month went missing without anyone being asked.
  
  `clauderig repo gc` runs the repack on demand, and `repo prune` points at it when most of `.git` turns out to be unpacked rather than old — refusing to trade history for something free.
  
  Existing repos cannot recover what earlier squashes discarded; this stops it happening again.
- **clauderig:** Hook-driven syncs now debounce and take a lock, instead of running at the end of every turn in every chat.
  
  The `Stop` hook fires when a turn ends, and it fired a full sync each time: walk the tree, redact every JSON file, commit, push. Measured on a real machine with **one** conversation open — 37 syncs, a median gap of 163 seconds, and a minimum gap of **7 seconds** — to write one changed file against 3,260 unchanged ones. Several chats at once multiplied that and raced each other on the same git repo.
  
  It applies whenever there is no terminal attached, which is what a hook is. "Typed by hand" is a property of how the command was invoked, not of a flag — and keying it to one would have left every install that already exists thrashing until its owner happened to re-run a command nobody knows they need. `--hook` remains as the explicit form for scripts that want the behaviour with a terminal present.
  
  A run that debounces does two things a bare sync does not. It takes a lock beside the staging repo, so a second sync that starts while one is running steps aside rather than contending — the run already in flight is walking the same tree and will capture the same work. And it skips if a sync completed within `hookIntervalMinutes` (default 5).
  
  `clauderig sync` typed by hand is never debounced and never skipped. Someone asking for a sync now means now.
  
  The interval is a trade and it is worth stating: the last turn before you walk away may not be backed up until something triggers the next sync. That is why the default is five minutes rather than an hour, and why `hookIntervalMinutes: 0` turns the debounce off entirely and restores the old every-turn behaviour.
  
  The key is a pointer internally so that omitting it and writing `0` mean different things — omitted is the default, `0` is off. A plain integer cannot tell someone who wrote zero from someone who wrote nothing, which is exactly the distinction an "off" switch needs.
  
  The last-sync time is read from the journal rather than a stamp file of its own — the journal already records exactly this, is already bounded, and cannot drift from what `clauderig status` reports. Failed syncs do not count toward the interval, so a machine that cannot push is never made to wait before being allowed to try again.
  
  The lock lives beside the repo rather than inside it, so it never shows up as an uncommitted change, and a lock older than twenty minutes is broken and taken: a sync killed mid-run must not stop syncing forever, and two overlapping syncs are something git's own `index.lock` already handles.
  
  `clauderig global install` rewrites the hook to the explicit `clauderig sync --hook`, but existing installs get the debounce either way.
- **clauderig:** Two sessions ending at the same moment no longer sync on top of each other.
  
  `clauderig sync --flush` is meant to skip the debounce — a session that is ending has no later turn to defer to — but it skipped the lock along with it, so two SessionEnd hooks firing together could stage, commit and push the same tree at once. The lock is now taken by every automated sync and only the interval check is skipped; a flush waits briefly for a sync already in progress rather than running beside it.
  
  A sync that overran the lock's twenty-minute lifetime also used to delete whichever lock had replaced its own on the way out, letting a third run overlap after all. Each holder now removes only the lock it wrote.
  
  Related: `clauderig hooks install` listed two commands for the `Stop` event, so an install could only ever satisfy one of them and `clauderig doctor` reported drift against the other for ever after. And a failed first clone no longer creates the staging directory it was cloning into — git refuses to clone into a non-empty directory, which turned one transient network failure into every subsequent pull failing too.
- **shiprig:** two shapes of .NET project that pack were not discovered. When a shared `Directory.Build.props` set `<IsPackable>false</IsPackable>` for everything and a later `PropertyGroup` under a `Condition` set it `true` again, the first value was taken as the last word, so every project beneath it was left out. Discovery now reads every `IsPackable` in the project and its ancestor props files: the last unconditional value wins, as in MSBuild, and a conditional `true` anywhere makes the project packable since conditions are not evaluated; a commented-out element counts for nothing. And MinVer declared once as a `GlobalPackageReference` in the nearest `Directory.Packages.props` (an outer one is read only where the nearer file imports it, as restore does), with no csproj naming it, now counts as a build-time version, so such a project is discovered rather than skipped.
- **shiprig:** `${env.NAME}` now expands inside a captured var's command — `command` or any `os` entry, argv list or shell string — from the release environment, the way it already did in a literal's value and a step's `run`. It used to reach the command verbatim, so `["security", "find-generic-password", "-a", "${env.USER}", …]` asked the keychain for a user called `${env.USER}` and exited 44; with the var lazy and its value masked, that surfaced only at the push step, after the whole build, as "capture command for variable 'key' failed (exit code 44)" and nothing to look at. And a captured var whose command names an env var the release does not set now fails the release before any hook or step runs, in the dry run too, with a message naming both: `variable 'key' refers to ${env.USER}, which is not set in the release environment`. The check covers the captured vars the release will resolve — the eager ones, and the lazy ones a step in the plan or a hook refers to — so a lazy credential behind a disabled step stays optional, as before. A literal value is unchanged: an unset name there still expands to empty.

## 1.12.0
### 🚀 Enhancements

- **shiprig:** three `release.jsonc` `vars` snags, all fixed. `fail(msg)` is in scope for a computed var (and an `if` gate), so `{ "script": "ctx.env.BUILD ? … : fail('set BUILD')" }` refuses with its own message instead of an unresolved-reference compile error — and the dry run says so up front. `${env.NAME}` inside a literal var's value now expands from the release environment the way it does in a step, rather than passing through to the shell unexpanded. And a captured var no longer needs `sh -c 'if …'` to differ by machine: `{ "os": { "macos": "…", "windows": "…", "linux": "…" } }` picks the command for the OS the release runs on (with `command` as the fallback for one not listed), and `{ "secret": "op://…" | "env:NAME" | "cmd:…" }` resolves a credential through the same resolver the publish `auth` config uses, masked either way.
- **shiprig:** a release can be cut from a `rig stack` stackspace. `shiprig` reads the stack manifest and treats every path under a member prefix as not its to write: `version` still computes the numbers, cascades them, consumes the changesets and writes the changelogs, but stamps nothing into a member's manifest — the number is recorded in `.changeset/versions.json`, read back as the current version next time, and handed to the build as `${version.<pkg>}` — and a member's notes go to the root `CHANGELOG.md`, one section per member. `tag`, `push` and the forge `release` are skipped in the plan, with the reason: a fused history is never tagged or pushed. `version --no-stamp` (or `"versioning": { "stamp": false }`) records instead of stamping anywhere.

### 🩹 Fixes

- **rig:** a config file that is a dangling symlink — `rig.stack.jsonc`, `.rig.json`, `.changeset/release.jsonc`, any file the tools find by probing — is an error naming the file, not "no config here". Reading it followed the link, found nothing, and fell back to defaults; for a stack manifest that meant a release would stamp every member as its own. The stack manifest's member keys are now also checked on read by the same rule `rig stack` applies on write, so a hand-edited `"./lib"` is refused rather than matching nothing.
- **shiprig:** a .NET project whose version is computed at build time — MinVer from git tags, a CI-stamped build — is discovered as a package. It declares no `<Version>`, and discovery used to take that as "not a package"; a project that is `IsPackable`, declares a `PackageId`, or references MinVer now comes back with no version in the tree, which `info` and `status` say, and the version a release computes for it is recorded in `.changeset/versions.json` and bumped from next time.

## 1.11.0
### 🚀 Enhancements

- **rig:** a stack member can say it republishes its packages under a different id — `"publishesAs": { "Foo": "Acme.Foo" }`, or `"publishPrefix": "Acme."` for every id it produces. `stack wire` then redirects a reference to the republished id to the project producing the original, so an app written against your private feed still builds from source inside the stackspace instead of quietly taking the feed's copy. A rule naming a package the member does not produce is reported by `wire` and `doctor`.
- **rig:** `stack rm <repo>` takes a repo back out of a stackspace — the counterpart of `add` that was missing. It drops the manifest entry and cursor, deletes the directory (`--keep-tree` leaves it as an ordinary part of the repo), rewrites the build overlay from the remaining members — removing rig's own overlay file when nothing crosses between them any more, so no build keeps a `ProjectReference` to a vanished path — and commits. A repo holding work that has not left the stackspace is refused unless `--force` — and so is one holding files git ignores (build output, a local `.env`), named, since no history gets those back. Work `propose` has put on your fork counts as sent: `propose` keeps the commit it pushed under `refs/rigsmith/propose/<repo>`, so `status` and `rm` stop reporting it as unsent — and `rm` asks the fork that the branch still holds the commit as pushed before it relies on that. Offered in `rig ui` under Stack, with tab completion for the repo name.
- **rig:** a stackspace can be rebuilt on another machine from a few kilobytes. `stack seed <dir>` exports the root files — everything outside every prefix, manifest and cursors included — as a fresh one-commit repo; `stack init` on a clone of it reconstitutes each member at the commit its cursor records. A fork member comes back with its proposed-but-unmerged work: `init` imports from the branch it was last proposed to while that branch still exists, and a new `trackBranch` key names a fork branch to import from explicitly. Pull requests still go to upstream, and the cursor records the upstream commit the branch is based on. `seed` refuses a member holding commits that have not left the stackspace, since a rebuild would not hold them (`--force` to seed anyway).
- **clauderig:** `desktop prune` reclaims a profile's disk space without deleting it. By default it drops Electron's regenerable caches; `--vm` also drops the unpacked Cowork VM root filesystem — a sparse image that only ever grows — so Desktop re-extracts a pristine one on next launch; `--all` drops the whole bundle and accepts a re-download. Logins and chat history are never touched. `--dry-run` prints the per-profile breakdown, an open profile is refused, and the data-losing tiers ask first. `desktop list` now shows each profile's size, and `doctor` points at `prune` once the VM image is holding more than a few gigabytes.
- **clauderig:** `doctor` reports settings Claude Code silently ignores at project or local scope. Since the 2026-09-02 release Claude Code ignores `permissions.defaultMode: "bypassPermissions"` in `.claude/settings.json` and `.claude/settings.local.json` (as it always has with `"auto"`), honouring it only from user or managed settings — so a repo that committed the value when it worked now gets a warning naming the file, instead of a quiet no-op. Nothing is changed in the file.
- **clauderig:** `doctor` warns when `CLAUDE_CODE_RESTRICTED` is set. Claude Code's restricted mode ignores every settings.json tier, so the sync hooks and the guard hook installed there never fire in such a session — previously nothing said so.

### 🩹 Fixes

- **rig:** Make the development and source installers run cross-platform and request Windows elevation only for protected destinations
- **rig:** `stack pull` reports conflicts where they actually are, and settles the ones that were never upstream's to decide. The error named the prefix that was asked for, whichever paths had conflicted; it now lists the files. And a history filtered to one prefix cannot change anything outside it, so conflicts elsewhere — which mean the fetched history shares a full stackspace commit as an ancestor — are settled as the stackspace's own version, with a note saying how many, where, and why, instead of eighty conflicts in the wrong directory. Conflicts inside the prefix stay yours.
- **rig:** the overlay `stack wire` writes now sets `ProduceReferenceAssembly=false`, so swapping a package for a project reference no longer breaks anything that reads a dependency's internals through a publicizer. A project reference hands consumers a reference assembly the publicizer never rewrote, and every internal came back as `CS0122` on members that had not changed. `stack doctor` reports a rig-written overlay that predates this as out of date, an overlay that was never written as missing, and one left over after the last cross-member reference went as such, rather than calling an unwired stackspace healthy; the Go adapter reports a stale generated `go.work` the same way.
- **clauderig:** Force the claudeRig banner mark to render as text in Windows terminals
- **clauderig:** `sync` no longer re-commits a long session's whole transcript on every run. Past `retention.largeFileBytes` (8 MiB by default) a transcript is restaged only once it has grown by half that much again, or has gone quiet for half an hour — so an active marathon session costs one blob per chunk of new content instead of one per sync, and a finished session's last turn is still captured. Smaller transcripts sync on every change as before. A new SessionEnd hook runs `sync --flush`, which restages that session's transcript past the throttle, so a finished session's last turn is captured at once without disturbing other sessions' throttling (`clauderig doctor --fix` installs it on an existing setup). One 47 MB session had put ~800 MB into a four-day-old sync repo this way.
- `curl -fsSL https://rigsmith.sh/changerig | sh` now installs changerig instead of bouncing you to the docs. The install edge function kept a tool allowlist from the days before changerig had a release archive, so a request for it fell through to a 302 — even though both installer scripts have accepted `changerig` by name for a while, and every other channel (winget, Homebrew, the combined archive) has shipped it all along. changerig is on the allowlist now, and a browser hitting the same path lands on `/changerig/` rather than the site root.

## 1.10.0
### 🚀 Enhancements

- **rig:** `rig stack send` is now `rig stack propose`. `send` keeps working as an alias, so nothing you have written breaks.
  
  Both verbs took work out of a stackspace and neither name said where it went, which left a pause every time: `push` fast-forwards a repository you own with its history, `send` put one squashed commit on a branch of your fork for somebody else to accept. "Propose" names the part that is actually distinctive — you are offering a change to a project that is not yours, and someone has to take it. Push to yours, propose to theirs, which is a sentence people get right without being taught it.
  
  It stays forge-neutral, which is why it is not `pr`.
  
  `propose` also asks for anything you leave out. Running it with no arguments, or with a repo and no branch name, opens the picker that until now only `rig ui` could reach — the same form, from the verb itself. Give both arguments and nothing prompts; run it without a terminal and it says which argument is missing rather than waiting for an answer nobody is there to give.
- **rig:** `rig stack doctor` and `rig stack wire` now name every package that crosses from one member of a stackspace to another, and which way it goes, instead of counting them. A count cannot be checked; a list can, and the link people most often miss is library to library, where the app is not involved and nothing looks wrong.
  
  Both also flag a fused repo whose packages nothing else there consumes. That is nearly always one of two mistakes and silent either way: the wrong repo was fused, or the right one was and the code has since moved to a fork that renamed the package. A package is matched by identity rather than by where it came from, so a stackspace like that imports, wires and builds while changing nothing at all. A project you own is left alone, since an app is meant to be the end of the graph.
  
  And where a member carries its own root build file, which ends MSBuild's search and quietly leaves everything under it resolving published packages, `wire` now patches it — but only for a member marked `"owned": true`. That file is yours and the line belongs committed to it. For a fork you contribute to it is reported instead, because the same patch would ride into somebody else's pull request as plumbing they never asked for.
  
  Two things that got in the way of doing this at all. `send` and `push` refused whenever anything in the stackspace was uncommitted, including files outside every member — so `rig stack wire` writing the stackspace's own overlay blocked a push that could not possibly contain it. They now refuse only for uncommitted work inside the project being exported, which is the case that matters: that work would be silently left out of what leaves. `init` and `pull` keep the whole-tree check, and should, since an import amends its merge commit and stages everything.
  
  And `rig stack push` no longer needs the repo named when exactly one project in the stackspace is yours, since only a project you own can be pushed and there is nothing to disambiguate. With several it still asks, because this is the verb that writes to a remote.

### 🩹 Fixes

- **rig:** A verb rig does not have is now refused instead of quietly succeeding. `rig stack` and `rig config` open a picker when run bare, and an unrecognised subcommand was being handed to that picker — so a verb this build had never heard of printed a menu and exited 0. The cost lands on whoever is furthest behind: `rig stack wire` on a rig that predates it reported success and wired nothing, and a stale build showing the picker for `rig stack add` reads as a broken feature rather than an old binary. Both groups now name what you typed, list the verbs they do have, and suggest checking `rig --version`, since an out-of-date build is a likelier cause than a typo and the one nobody thinks to check. Running either bare still opens the picker.
  
  `rig stack propose` also remembers the branch you last used for a repo and offers it back. Proposing again to the same branch is how an open pull request takes review feedback, so that name is usually wanted several times: the prompt now arrives with it filled in, and one keypress updates the pull request already there. Without a terminal it is reused rather than refused, so a second round scripts as `rig stack propose some-lib`.

## 1.9.0
### 🚀 Enhancements

- **rig:** Go modules in a stackspace now resolve each other from the tree. A `require` on a sibling module goes to the proxy however close its sources are — being next to it changes nothing — so `rig stack wire` writes a `go.work` listing every module in the tree, and `rig stack doctor` reports when a hand-written one is missing a module and a require on it is therefore being fetched rather than read.
  
  The generated file declares the highest language version any of the modules asks for. Leaving that line out is not an option: a `go.work` without it is implicitly Go 1.18 and refuses to load any module that wants more, which is a confusing error a long way from its cause.
  
  Discovery gained a matching option rather than changing what it reports. Asking for a package's registry-referenced siblings is now something a caller opts into, so the release path sees exactly what it saw before and nothing about which packages cascade has changed.
- **rig:** Ecosystem adapters can now be asked to make a package resolve from sources in the tree instead of from a registry, and to report what would stop that happening. `rig stack doctor` uses it to check a stackspace's build wiring, and says so when it finds a member whose own build file quietly ends MSBuild's search — the failure that leaves every project beneath it resolving published packages while the build succeeds and says nothing.
  
  The capability is not specific to a stackspace. Any repository holding both a package and something that consumes it through a registry can ask for the same redirect, so it sits on the ecosystem contract beside discovery and publishing rather than inside `rig stack`. Adapters advertise it like any other method; those with no such mechanism report that they skipped rather than failing.
  
  Two things the ecosystem kit could not previously answer are now part of it. Discovery reports a dependency on a package the repo also produces but reaches through the registry, marked as such — invisible before, since only project references counted, and it is exactly what an overlay redirects. And a caller that cares about a package's identity rather than its release readiness can ask for projects carrying no version in the tree, such as a library whose version is stamped by its own CI. The release cascade ignores both additions deliberately, so nothing about versioning or publishing changes.
- **rig:** `rig stack` can now fuse a private upstream. Importing or pulling one previously failed with a `401`, because the engine is what fetches upstream and rig gave it nothing to authenticate with. rig now asks git for the credential you already hold for that host — the keychain, the GitHub CLI's helper, whatever `git credential fill` answers — and passes it to the engine for that single fetch. There is nothing to configure and nothing new stored: if you can clone the repo, you can fuse it. Rig does not prompt for a credential of its own — the lookup runs with terminal prompting off, so a host nothing knows about is simply answered no — though an askpass program you configured yourself can still appear, as it would for a direct fetch. Public upstreams are unaffected, and `send` never needed this, since it pushes to your fork with plain git. The credential travels in the environment rather than on the command line, so it stays out of process listings and out of the error text when a fetch fails.
- **rig:** `rig stack add` puts a repo into a stackspace without hand-editing the manifest. Give it a repo — as `host/owner/name` or the URL you happen to have — and it works out the directory, writes the entry, and imports it. With no argument it asks; every answer is also a flag, so the same thing scripts. `--owned` marks a repo as yours rather than a fork you contribute to, which is what makes `rig stack push` apply to it, and a repo of your own needs no separate fork.
  
  A manifest with no repos in it is now a state rig accepts rather than an error, which is what makes the first `add` possible: it is exactly what `rig stack init` scaffolds. The verbs that act on repos still say so when there are none, and the `rig ui` menu offers only the two things that can be done in an empty stackspace rather than listing seven that cannot.
- **rig:** A stackspace can now fuse a repo at a tag or an exact commit, not only at the tip of a branch. Set `upstreamTag` or `upstreamCommit` on a repo in `rig.stack.jsonc` and that directory stops following upstream: `pull` has nothing to do until you change the pin, and `status` reports `pinned to tag v1.4.2` rather than `up to date`, since the two mean different things. This matters when what depends on the library needs an older release than upstream's tip — fusing the tip there hands you sources that no longer compile against your own code, and no amount of build wiring fixes it, because the wiring was never the problem. Exactly one of `upstreamBranch`, `upstreamTag` and `upstreamCommit` may be set, and an annotated tag resolves to the commit it points at rather than to the tag object. A tag is resolved once and the result recorded, so an upstream that later force-moves or re-cuts it does not move your stackspace — editing the pin does, and `rig stack pull --repin` follows a moved tag when that is what you want. Repinning works in both directions: moving a project to an older revision cannot be done by merging, since the target is already an ancestor of what the stackspace holds, so the directory is replaced with the pinned revision instead — and refused, rather than quietly discarding anything, when that directory holds changes of its own.
- **rig:** `rig stack push` sends a project you own back to its own repository with its history intact. `send` exists for someone else's project: it flattens a directory into one commit on a branch of your fork, which is exactly what a reviewer wants and exactly wrong for a repository that is yours, where it discards every message, author and bisect point on the way out. `push` fast-forwards the project's own branch instead, so each stackspace commit that touched it arrives as its own commit — and a change spanning several projects lands as a matching commit in each of them, while commits that touched nothing there do not appear at all.
  
  It works by running the exact inverse of the filter the repo was imported with, so the history shared with upstream comes back as upstream's own commits and what you added sits on top as a fast-forward. Mark a project `"owned": true` to enable it; that cannot be guessed, because an ordinary fork arrangement is indistinguishable from a repository you happen to own. A pinned project is refused, since a pin names a fixed point and there is no branch there to move, and a project whose upstream has moved since you last pulled is refused for the same reason `send` refuses it.
  
  Pushing also brings the result back into the stackspace before it returns. The commit that leaves is necessarily a different object from the one that produced it — the same content under a different prefix, with different parents — so without this the next pull that found upstream moved would re-import your own work as a parallel line of development, conflicting the moment the same file had been touched since. Taking it back at push time costs nothing, because the content is identical to what the stackspace already has, and it does leave the stackspace holding both shapes of the change: your commit spanning several projects, and the single-project commit that upstream received. That is the honest cost of one history being several.
- **rig:** `rig stack status` now tells you when a fused project holds work that exists nowhere else. A stackspace is disposable by design — a tangled one can be deleted and re-imported — but a change you have not sent lives only there, and until now nothing warned you before you threw it away. A project whose tree has moved away from what was imported is flagged as having unsent changes, along with the command that extracts them.
  
  It compares trees rather than counting commits, so a history you amended or rebased without changing content is correctly quiet. It reports what has changed rather than what reached a fork, since `send` leaves no record behind, so a project stays flagged until upstream's own history moves on. And where it cannot tell — a stackspace whose history no longer contains rig's own import commit — it says so rather than reporting that there is nothing to send, because that is the one wrong answer that loses work.
- **rig:** `rig stack wire` writes a stackspace's build overlay for you. It works out which package references cross from one member to another — those are the ones that would otherwise be fetched from a registry — and points them at the sources instead, taking the answer from what the ecosystem adapters already know about the projects rather than from anything you have to list by hand. Adding a member is a re-run.
  
  No project file changes, so a member cloned on its own still builds from packages exactly as it did. It rewrites its own file and refuses to touch one you wrote yourself, saying so rather than merging blindly. Anything it finds that would stop the redirects taking effect — most importantly a member whose own build file ends MSBuild's search, so everything under it silently keeps resolving published packages — is reported by both `wire` and `rig stack doctor`, which reports without writing.
- **clauderig:** `clauderig desktop open` can now find the session for you. `-i` opens a picker over this machine's recent Claude Code sessions — no id to look up first — and `--session` completes to those same ids on `<Tab>`, each labelled with its title and project. `clauderig recent -l` now prints the command to reopen a session in Claude Desktop alongside the one to resume it in the terminal.

### 🩹 Fixes

- **rig:** A stack manifest now takes a repository URL wherever it takes a repo spec. Pasting the URL from your browser, the one the clone button hands out, or an ssh remote used to be rejected outright, which was pure friction — the information was all there, in the form you happened to have it in. Rig reduces any of them to the canonical `host/owner/name` on load, so `https://github.com/acme/some-lib.git` and `git@github.com:acme/some-lib.git` both work.
  
  A freshly scaffolded `rig.stack.jsonc` also validates cleanly now. The schema demanded at least one entry under `repos`, so the file `rig stack init` writes for you was marked invalid the moment it was written, and the documented next step — fill it in and run init again — began with your editor showing an error. Rig still refuses to import an empty manifest, with a message that says what to do instead.
  
  Only the host, owner and name are taken from a pasted URL; a query string or fragment is dropped rather than left to collide with the `.git` suffix, and an IPv6 host survives every form, including the scp-style `git@[::1]:acme/some-lib.git` whose address is made of the same colons that separate a host from its path. The published schema accepts exactly what the tool accepts, rather than flagging pasted URLs in your editor and passing forms the tool then refuses.

### 📖 Documentation

- **rig:** The thing `rig stack` builds is now called a **stackspace** rather than a workspace, everywhere: the guide, the configuration reference, both READMEs, the JSON schema descriptions and the messages rig prints. Nothing about the commands or the manifest changes — `rig stack init`, `rig.stack.jsonc` and every key in it are untouched.
  
  The old name was overloaded twice over. Inside rig, `workspace` already means intra-repo package discovery, which is what the release engine walks; the design notes had recorded that when the verb was named and the prose then went and used it for the fused repo anyway. Outside rig, a reader arrives having already spent the word on npm workspaces, `go.work` or their editor. A coined word costs a definition the first time you meet it and buys one that means exactly one thing here and nothing anywhere else.
  
  If you wrote the .NET build overlay by hand, its escape-hatch property is now `UseStackSources`, matching the `StackSource` items beside it; rename it in your own file when convenient, or leave it and lose only the ability to force a package-based build with a flag.
- The stackspace guide is rewritten around a single layout: everything goes in the stackspace, your own project included. The page previously offered two arrangements and left you to pick, which sounds accommodating and is not — the arrangement where your app stays outside gives up the thing a stackspace exists for, since a change spanning your app and a library is two commits in two repos again, and it quietly needs a second build file that most people do not discover until something has been building against a published package for a week. One tree, one overlay, one commit.
  
  The page now covers getting work back out both ways: `push` fast-forwards a project you own with its history intact, and `send` proposes a squashed branch to a fork you contribute to. Along with them, the things that cost the most time to find out: a member carrying its own root build file silently hides the overlay from everything beneath it, a swap can be verified by asking MSBuild what it evaluated rather than trusting a green build, conditions written against `Filename` match the wrong package because MSBuild splits at the last dot, and swapping a package for a project reference breaks any publicizer reaching that dependency's internals. Private upstreams and pinning a library to an older release are documented where they come up rather than as caveats at the end.
- The stackspace guide now draws the three things that were hardest to picture from prose alone. A diagram of the round trip shows each upstream repo's history arriving under its own directory, one commit spanning several of those directories, and each project leaving again as a branch on your fork with a pull request against its own upstream — which makes it plain at a glance that importing and sending are not mirror images, since only the inbound half goes through josh. A second diagram counts build overlays by counting directory trees, the quickest way to see why keeping your own project outside the stackspace needs two of them and why the stackspace's own overlay is the one people forget. A third shows the single project file that never gets edited resolving two different ways depending on whether the stackspace is sitting next door, so the fallback to the published package is visible rather than implied. The documentation site renders Mermaid diagrams now, and they follow the light and dark toggle.
- The stack design notes now record a build overlay that names each dependency once instead of three times. Writing the swaps by hand repeats every package name in the path, the condition and the removal, which is tiresome past a couple of libraries and gives you three chances to typo a name into a silent no-op. Declaring the sources as a list and selecting them with `Exclude` set arithmetic does the same job from one line per dependency, and as a side effect removes the `%(Filename)` trap that makes a hand-written condition match the wrong package — MSBuild splits `Filename` at the last dot, so a condition meant for one package quietly matches its differently-named sibling. The notes also record why the obvious approach, `%()` item batching, cannot work here.
- The stack design notes now specify a verb for exporting a stackspace member to a repository you own, with its history intact. `send` deliberately squashes a member's directory into a single commit rooted on the upstream tip, which is what a reviewer wants from a pull request and the wrong thing entirely for your own repository, where it discards every message, bisect point and author on the way out. That trade is tolerable while your own project lives outside the stackspace and is pushed with ordinary git, and stops being tolerable the moment the stackspace becomes the only supported layout — so the notes record this as a prerequisite for that change rather than a follow-up to it. The design rests on the subdirectory filter being the exact inverse of the prefix filter rig imports with, and the note records a spike confirming that the filtered commits come back byte-identical to upstream's, so a push fast-forwards rather than forking the history.

## 1.8.0
### 🚀 Enhancements

- **rig:** new `rig stack` — repos you maintain forks of, fused into one git history so a change can span them in a single commit, while each still leaves as an ordinary pull request to its own upstream. `stack init` imports the repos your `rig.stack.jsonc` names, `stack pull` takes upstream's new commits into the right directory, and `stack send <repo> <name>` puts that project's changes on your fork as a branch holding one clean commit — no trace of the other projects. Send again to the same branch to update an open PR. Guide: https://rigsmith.dev/rig/stack
- **clauderig:** new `clauderig recent` lists your Claude Code sessions newest first — the answer to "I was working on it yesterday, what was it called?". Each line shows the client that ran it, the title, the branch it ended on and the project. `--since` (24h by default), `--until`, `--cwd` and `--account` narrow it, `-l` prints full ids with ready-to-run resume commands, and an optional search term narrows the window by title or body while keeping time order.
- **clauderig:** `clauderig desktop shortcut <name>` makes a clickable launcher for a Desktop profile — a `.app` bundle on macOS, a `.lnk` on Windows — on the desktop (`--to desktop`) or in `~/Applications` / the Start Menu (`--to apps`), with `--all` for every profile and `--rm` to take them away again. `desktop add` offers one at the end on a terminal (`--shortcut` / `--no-shortcut` to decide without being asked), and `desktop rm` deletes a profile's shortcuts along with it so no icon is left opening nothing.
  
  The shortcut runs `clauderig desktop open <name>` rather than launching Claude with the profile flag, so clicking it twice focuses the open window instead of starting a second instance on the same profile.
- **changerig:** changelog entries are now grouped by what a change *is* rather than by the order its file happened to sort in. Give a changeset a conventional type and scope — `feat(rig): …`, or `type:`/`scope:` frontmatter — and the type picks the section while the scope becomes the bullet's lead-in and groups that tool's entries together. `changerig add` infers the scope from the files your branch touched, `changelogScopes` in config sets which tool leads, and leaving the bump off a typed changeset lets the type decide it.

### 🩹 Fixes

- **rig:** `rig stack send` refuses when upstream has moved past your last `stack pull`. The workspace holds a snapshot taken at that pull, so committing it onto a newer tip would open a pull request that reverts whatever landed in between. Pull first, then send.
- **clauderig:** sessions are now dated by the last record inside the transcript rather than by the file's timestamp, which copying rewrites. A restore or a checkout of the synced repo used to re-date hundreds of old chats to today and bury the ones you actually used. Affects `recent`, `search` ordering and the `--since`/`--until` filters; a transcript with no dated record is marked `~` rather than guessed at.
- **clauderig:** `search` and `recent` now read every `clauderig desktop` profile rather than only the machine-wide install, and say which profile owns each session — so a Desktop session shows its title and which app to reopen it in. On a machine with three installs, two thirds of them were previously invisible.
- project discovery no longer walks into a linked git worktree. A worktree is a second checkout of the same repository, so discovering it returned a duplicate of every manifest — and a release could then act on the copy, writing its changelog into the worktree or building a tag out of the worktree's path. Submodules and nested clones are different repositories you put there deliberately, and stay discoverable; `rig --include-worktrees` still opts worktrees back in, and now reaches the walker rather than only the filter after it. The same rule applies to Node workspace globs and `rig copy`, which do their own traversal.

### 💅 Refactors

- The doctor presentation layer moved to `core/doctorui`, so code outside this module can render a `core/doctor` report and run the same fix-on-request flow. Nothing changes about how `rig`, `clauderig`, `changerig` or `shiprig` doctor behaves.

### 📦 Build

- Dependencies updated and the minimum Go toolchain raised to 1.26.7, clearing every `govulncheck` finding. Six were in the standard library, where no dependency bump can reach them — building from source now uses that toolchain, which Go switches to on its own. CI scans for known vulnerabilities on every change from here.

## 1.7.0
### Clauderig

- clauderig: `clauderig search` gains `--since`, `--until` and `--cwd` to narrow by when a session was last used and which project it ran in. Results now close with the device roster, and name any machine whose sessions the search could not see — a chat missing from a laptop that has not synced since Tuesday is no longer indistinguishable from one that never existed.
- clauderig: `sync` and `pull` now settle a diverged sync repo by themselves instead of stopping at the first conflict. Conflicts are resolved by policy — the clauderig manifest and device registry merge across machines, transcripts and memory notes keep both machines' additions, and machine-local state takes the newer snapshot — so a sync started by a hook or an agent no longer needs a terminal to finish. A staging repo left part-way through a merge by an earlier run is now repaired automatically instead of failing every session start with "unmerged files", and `clauderig doctor` reports that state as a `staging repo` failure it can fix.
- clauderig: sync now keeps a permanent record of every session it has staged, so a chat stays findable by title, project and date long after its transcript ages out of the synced window. `search` shows those as ledger results and says the body may still be recoverable from the sync repo's git history. Default transcript retention is now 90 days, up from 30.
- clauderig: new `clauderig ledger` command reports what the session record holds, and `clauderig ledger backfill` recovers entries for sessions that were pruned before the record existed, reading them out of the sync repo's git history. Run it once after upgrading — and before the repo next squashes its history, which prunes what backfill reads.

## 1.6.0
### 🚀 Enhancements

- `rig doctor` now reports on rig itself: which binary is running, the family on `PATH`, and what rig has registered in your shell.
  
  Doctor checked your *project's* environment — toolchains, per-project state, optional tools, `.rig.json` paths — and never checked rig's own. Two questions it couldn't answer:
  
  - Where is rig, and is there more than one? The toolchain rows say "not on your PATH" when a tool is missing but never report *which* binary answered, and nothing looked at rig at all. A second copy earlier on `PATH` is invisible until it answers a command you meant for the one you just upgraded.
  - What is actually wired into my shell? `rig setup` writes a marked block (the `rig()` wrapper that makes `rig cd` work, plus completions) and `rig alias install` writes another. rig wrote both and never read either back.
  
  ```
  Setup
    ✓ rig        1.4.2 · /Users/john/.local/bin/rig
    ✓ family     shiprig, changerig, clauderig · /Users/john/.local/bin
    ! shell      not installed in ~/.zshrc — `rig cd` can't change your directory and
                 tab completion is off; run `rig setup zsh`
    ✓ aliases    4 of 11 installed: rr, rb, rt, rcd · ~/.zshrc
  ```
  
  What warns is chosen so the group stays worth reading:
  
  - **Two copies on `PATH`** warns and names both, since the first is what runs. Running a binary that *isn't* on `PATH` doesn't warn — that's a source build or a `-dev` launcher, an ordinary dev loop — it just says what typing `rig` would run instead.
  - **The setup block missing or stale** warns: `rig cd` silently doesn't change directories and completion silently doesn't complete, so neither failure announces itself. A startup file holding only a `--dev` block is called out by name — that is the state behind "I ran setup and `rig cd` still does nothing", because the block that got installed binds `rig-dev`.
  - **The family and the aliases never warn.** Both are optional, and each companion's completion is loaded only when it's on `PATH`, so installing one later needs a new shell rather than a re-run. The rows exist to say what's there and where.
  - **A shell rig writes no snippet for** (`ksh`, an unset `$SHELL`) is reported as a fact about the shell, and the aliases row says "not checked" rather than claiming none are installed off a file it never read.
  
  The group runs before the ecosystem checks and, unlike them, runs everywhere: doctor used to return early with "no recognized projects found here — nothing to check", which skipped the whole report in exactly the directory you'd be standing in while asking why `rcd` does nothing. That directory now gets the Setup group and a note that only it ran.
  
  Nothing here is offered to `rig doctor --fix`. Splicing a block into your startup file is `rig setup`'s job, it asks first, and `--fix` doesn't — so the rows point at the command instead of running it for you.
  
  Also: **`rig alias list` marks the aliases that are actually installed.** It printed the fixed candidate set, identical on a machine with all eleven and one with none — so it answered "what could I install" while people were asking "why doesn't `rt` work". The mark comes from `installedAliases`, which already existed and was used in exactly one place: pre-checking boxes in the install checklist.
  
  ```
    ✓ rr   rig run  — Run the project
      rt   rig test  — Run the tests
    ✓ = installed in ~/.zshrc; `rig alias install` adds the rest
  ```
  
- `rig explain <verb>` prints what a verb resolves to — command, directory, environment, source — without running it.
  
  A `.rig.json` custom command can be silently wrong in a way nothing catches. Two real ones, live for weeks in a Chromium fork:
  
  ```jsonc
  "markers": "grep -rho 'sheepish-[a-z-]*' src | sort -u",
  "unowned": "grep -rho 'sheepish-[a-z-]*' src | grep -v '^./sheepish/' | sort -u"
  ```
  
  The first character class has no digits, so `sheepish-p3a-removal` was truncated to `sheepish-p` and counted as its own marker. The second pipes into a path filter that can never match, because `-h` upstream suppressed the filenames. Both exited 0 and printed a plausible list. Both were found by eye, long after the fact.
  
  Neither is a config error — the JSON is valid and the shell is valid — so no amount of validating `.rig.json` would have caught either. What was missing was a cheap way to look at the resolved command and think about it for ten seconds:
  
  ```
  $ rig explain markers
  Verb
    name:    markers
    source:  custom command · /repo/.rig.json
  
  Command
    runs:    grep -rho 'sheepish-[a-z-]*' src | sort -u
    shell:   portable · rig's in-process POSIX shell, same on every OS
    dir:     /repo
  
  Environment
    API_TOKEN=abc      · .env / .env.local
    SHEEPISH_ROOT=src  · .rig.json env
    the rest is inherited from the current environment
  
    nothing ran — `rig markers` runs it
  ```
  
  It covers every form a verb can take: the shell string after OS selection (with the shell that will interpret it — portable or the OS one, which decides what syntax works), the argv form (flagged as exec'd directly, since that is why a pipe in it would not do what it looks like), a Tengo script's source, a `package.json` script, a script directory, and the ecosystem conventions. Env is listed per variable with the layer that set it, and a `.env` value the ambient environment overrides is marked as such — the stated value is otherwise one the command never sees. Bare `rig explain` lists every verb the repo resolves.
  
  **Resolution is not reimplemented.** `customPlan`, `nodeScriptPlan`, `goScriptPlan` and `ecosystemPlan` are now the single resolvers, and the run paths call them: `runCustom` resolves then executes what came back. The env layers are named in one place and feed both the environment a command gets and the listing explain prints. A test asserts the two agree by comparing explain's output against what the run path echoes under `--dry-run` — an explain that can drift from a run is worse than no explain, since it would describe a command nobody executes.
  
  For the same reason, explain refuses rather than guesses. `coverage`, `rebuild`, `publish`, `outdated` and `upgrade` decide part of their command while running; an argument to a built-in verb selects a project or a test class at run time. In both cases explain says so, and where that verb's `--dry-run` prints an exact command it points there, since that goes through the real path. `info` and `outdated` have no such contract — one has no underlying command, the other runs its scans without echoing them — so explain says only that it cannot show a guaranteed answer.
  
  Also in this change:
  
  - **A `commands` entry shadowed by a built-in verb now warns on load.** Defining `"build"` in a Node repo was silently ignored: the built-in ran, the config appeared accepted, and the symptom read as rig malfunctioning rather than as a naming collision. It now says `"build" in /repo/.rig.json is a built-in rig verb, so that entry never runs — rename it (e.g. "build:custom")`, and `rig explain build` repeats it next to the verb, which is where someone asking the question will be.
  - **Config parse warnings are surfaced at all.** A malformed file degraded to defaults, an unknown top-level key, a script file that wouldn't load — these were collected into `Config.Warnings` and then read by nobody, so a broken config looked like an accepted one. Some of them were good messages nobody had ever seen: an unknown key already came with `did you mean "commands"?` attached. They now print once per run, and `rig info` — the report about the config, and where you look when rig isn't doing what the config says — grows a `Warnings` section listing the same problems. Commands that report them in their own output (`info`, `explain`) skip the per-run notice rather than saying it twice, and completion requests are exempt because a shell parses that output.
  
- `rig verify` runs build → test → run in sequence, then proves the artifacts were built together.
  
  `build`, `test` and `run` each produce or consume artifacts, and nothing checked that the ones in play were produced *together*. Every verb answers its own question honestly and the answers are still collectively wrong. On a Chromium fork: `rig tests` built only the unit tests (the underlying script takes one comma-separated `--target`, the config passed the flag twice, so the first target was silently dropped), then ran a browser-test binary that was two hours old, while a resource change had renumbered string IDs and regenerated the `.pak` files without relinking it. Every browser test crashed in a feature nobody had touched. Then the same shape from the other side: `rig start` launched a bundle loading a fresh dylib beside a stale `.pak`, and the crash read "invalid extension manifest". Three verbs, three green results, one broken product — and every stack trace pointed at innocent code.
  
  `rig verify` does the sequencing (stopping at the first failure, so "I checked" means one thing instead of three) and then the part that actually matters: it compares modification times to catch artifacts that disagree, *without* rebuilding to find out. Sequencing alone doesn't solve this, it hides it, by rebuilding everything every time — fine for a Go service, unusable where a build takes hours, which is exactly where stale artifacts survive longest.
  
  With no configuration it asks the generic question: is anything under the source tree newer than the newest build output? Output locations follow the ecosystem (Go `bin`/`dist`, Node `dist`/`build`/`out`/`.next` plus `node_modules` against its lockfile, .NET per-project `bin/<config>/<tfm>`, Cargo `target/<profile>`), and "source" is narrow enough that editing a README never reads as "you didn't rebuild". Artifacts rig cannot infer — generated resources, multi-artifact builds, an `out/` tree beside the repo — are declared in `.rig.json`:
  
  ```jsonc
  "artifacts": {
    "browser":    { "path": "../out/Component_arm64/Sheepish.app",
                    "inputs": ["**/*.cc", "**/*.grd", "**/*.gni"] },
    "unit-tests": { "path": "../out/Component_arm64/brave_unit_tests",
                    "inputs": ["**/*.cc", "**/*.h"] }
  }
  ```
  
  `rig verify --stale-only` then answers "are the things I am about to trust built from the code I have?" in a second, against a build that takes two hours:
  
  ```
    ✓ build output  up to date with main.go
    ✗ browser       out/App.app/Contents/Resources/en.pak is 2h older than src/strings.grd (and 1 more file)
    ✗ unit-tests    out/unit_tests is 2h older than src/renderer.cc
  ```
  
  A directory artifact is judged by its **oldest** file, which is the whole point — a bundle whose newest file is minutes old can still hold a resource the build never refreshed. Staleness exits non-zero (a warning in a long log is what got missed the first time), checks that couldn't run are reported as skipped rather than counted as passes, and a report where nothing could be checked says so instead of printing a green line. The run step passes by staying alive: a server never exits, so "still running after `--run-timeout`" (default 10s) is the answer to "does it start" — `--no-run` or `verify.run: false` drops it. It runs in its own process group, so the timeout takes down everything it started (`go run`'s compiled binary, a dev server's children) instead of leaving one behind holding a port. Each step is the same `build`/`test`/`run` command the root tree registers, because a `verify` that could disagree with the verbs about what it ran would be worse than no `verify` at all.
  
- An unknown flag now names itself and hands back the `--` form of your own command line.
  
  `rig build --target=brave_browser_tests` in a Node repo ended at `Unknown flag: --target.` and nothing else. The flag was named — pflag has always done that — but the way out wasn't: rig forwards anything after `--` to the ecosystem command, and no error, no `--help` screen and no page of the docs said so. The escape hatch existed and was unreachable except by guessing.
  
  The error now answers both questions it used to leave open — was that a typo, and how do I pass it through:
  
  ```
    ERROR
  
    Unknown flag: --target.
  
    rig build doesn't take --target. To pass it to the underlying command, put it after --:
  
        rig build -- --target=brave_browser_tests
  ```
  
  The suggested line is the user's real command line with `--` inserted at the flag that failed, not a generic example, so it can be pasted as typed — quoting included, and with the tokens rig did understand left in front of the separator (`rig build -aZ` suggests `rig build -a -- -Z`, keeping `-a` as `--all`). Inserting at the *first* unrecognized flag means one edit fixes a line carrying several of them.
  
  Unknown flags still error rather than forwarding automatically. Forwarding would mean `rig build --dry-runn` silently runs a build with no dry run, and rig's own flags would become the special case needing an escape hatch instead of the ecosystem's. The cost of erroring was never the rule, it was that the rule was undiscoverable — so a near-miss of a real flag is now called out as one (`Did you mean --dry-run?`), and the passthrough form is offered alongside it in case it wasn't a typo. The budget for "near miss" scales with the flag's length: two edits over a short name is a different flag, not a typo of one, and a confident wrong guess is worse than none.
  
  Applies to every verb that appends what it doesn't consume to the ecosystem command — `build`, `test`, `run`, `format`, `lint`, `typecheck`, `clean`, `rebuild`, `install`, `ci`, `add`, `global`, `dlx`. A verb that assembles its own argv (`coverage`, `publish`, `worktree …`) keeps pflag's plain error rather than promising a `--` it cannot honour; those still get the did-you-mean. Each forwarding verb also states the convention in its own `--help`, so `--` is findable before you need it:
  
  ```
    EXAMPLES
  
      # flags rig doesn't own go to the underlying command after --
      rig build -- --verbose
  ```
  
  Two supporting fixes make the suggested line true wherever it is printed:
  
  - Args after `--` are no longer read as a selector. `rig test -- --logger=trx` in a .NET repo used to hand `--logger=trx` to the test-class matcher as if it were a class name; a verb now takes its project/class argument only from the tokens ahead of the separator.
  - `core/fang` renders a multi-line error with its layout intact — the headline as the error sentence, the rest unwrapped — instead of reflowing every line to the terminal width, which would break a command line the reader is meant to copy.
  

### 🩹 Fixes

- clauderig sync no longer aborts on a project memory/ symlink, and restore now recreates it: worktree slugs share memory with their main project via a symlinked directory, which the allowlist walker surfaced as a regular file — the copy then read a directory and the whole sync failed ("read …/memory: is a directory"). The walker now reports directory symlinks whose endpoints are both in the synced set, sync records them in the manifest (`links`), and restore recreates them — endpoints rewritten through the machine's slug map — whenever the target directory exists and nothing already occupies the link path. The shared memory itself still syncs once, under its canonical project slug.

### Changerig

- changerig: `status` and `version` now warn when a changeset names several packages but its body only talks about some of them — because one body is rendered verbatim into every changelog it names, so the packages you were not thinking about get an entry about something else. The warning names the packages that will get the text and suggests splitting; it never blocks a release, and stays quiet for packages in the same `fixed` or `linked` group, which share a body by design.
  

### Clauderig

- clauderig: stop syncing Cowork sandbox contents from the Desktop root. A `local_<id>/` directory under `local-agent-mode-sessions` is a session working directory — audit log, build outputs, an `.audit-key`, and the documents the user uploaded to that session — and was being carried to the sync remote wholesale. Only the `local_<id>.json` sidecar (the session metadata) syncs now. Sync also reconciles the staging tree against the allowlist on every run, so files an earlier, looser rule already staged are removed rather than left tracked and pushed forever — without that, tightening a rule only affects new files. Also fixes the Desktop `config.json` keep-filter, which retained a `preferences` key the app no longer writes and so synced an empty document; it now keeps `locale` and `userThemeMode` as well.
  
- clauderig: the worktree/base-branch guard now covers Claude Code's new `Monitor` tool, which runs shell commands like `Bash` and was slipping past unchecked. Installing hooks also brings an already-installed clauderig hook up to date instead of leaving it on an older release's tool list — run `clauderig doctor --fix` (or `clauderig project install`) to update an existing repo, which `doctor` now flags.
  
- clauderig: the `clauderig guide` CLAUDE.md block now says who a changeset entry is written for — the person reading the changelog, not the reviewer reading the diff. Run `clauderig guide install` to refresh the block.
  
- clauderig: `status` now reports which account the machine-wide Claude Code CLI is logged in as — the email, the plan, and the alias if one is set. On a machine tracking several accounts the live login changes and is otherwise invisible until something fails, which is exactly the state status should surface. It also flags the two ways that identity can be quietly wrong: a credential and profile block that disagree (the desync `account doctor` exists to catch), and a clauderig active pointer naming a different account, which makes the arrow in `account list` a lie. A login clauderig has never captured is called out too, since `switch` cannot return to it.
- clauderig: `status` and `doctor` now tell you whether your sync actually reached the remote. `last sync` reports the last local commit, so it stays green while pushes are being rejected — `status` adds an `unpushed` line and `doctor` a `pushed` check that fails when commits have never left the machine, pointing at the reconcile path when the remote has diverged.
  
- clauderig: `account` now states its scope — it switches the Claude Code CLI login only. Claude Desktop is a separate login with its own token store and its own claude.ai web session, and clauderig neither reads nor writes it, so a switch never signs Desktop in or out. `account list` says so, the `account` and `account switch` help say so, and docs/CLAUDERIG-ACCOUNTS.md records why moving Desktop's session is not something clauderig will do: Desktop signs in twice at moments a capture cannot see, Electron rewrites its config and holds its cookie DB open so writes underneath a running app are silently lost, and reading the session at all means driving a private Chromium sqlite schema.
- clauderig: `account switch` no longer logs the machine out. Switching to an account whose stored credential had been blanked (an expired refresh token, or a logout) wrote that blank over the live credential — it parses and writes like any healthy blob, so nothing stopped it, even though `list` and `doctor` were already flagging the account as `credential ✗ no tokens`. The switch now refuses and points at the repair. Also fixes two things found alongside it: the running-instance guard read session registry files that Claude Code 2.1.227 no longer writes, so it reported "nothing running" with a live session open and never refused anything — it now consults the process table, while still ignoring isolated `account run` sessions that a swap cannot affect; and repairing an account with `--from-session` no longer strips `organizationUuid` (which is the only field `doctor` can compare, so losing it turned the desync check into an unconditional all-clear) or `mcpOAuth` (the MCP servers' own logins).
  
- clauderig: account and Desktop ergonomics — `--json` on `account list`/`account switch`/`desktop list` (one object on stdout, human lines on stderr, refusals included so a script can branch on them); `account alias` for a short handle usable anywhere an id or email is, refused when it would shadow another account; `account disable`/`enable` to hold an account out of a bare `switch`'s rotation while keeping it switchable by name; and `account map`/`desktop map` binding a directory to an account and/or Desktop profile so a bare `account run` or `desktop open` there picks the right one, inheriting the nearest mapped ancestor. Mappings are per-machine, never synced, and dropped when their target is removed. The accounts screen gains alias editing and a disable toggle, and Claude Desktop profiles get an interactive screen of their own (also on the dashboard). Ergonomics credit claude-swap by realiti4.
- clauderig: `desktop add` now seeds a new profile from your existing Claude Desktop install, so it is usable immediately — MCP servers (`claude_desktop_config.json`), theme and locale come across, along with the small declarative config files. Nothing that carries the login does: `config.json` is rebuilt from the vetted portable keys rather than copied and filtered, so `oauth:tokenCache`, `oauth:tokenCacheV2` and `lastKnownAccountUuid` are absent by construction, and the session-state directories are never touched. A seeded profile still starts signed out. The vetted key list is now shared with `clauderig sync`'s config filter so the two cannot disagree about what is safe to copy. `--no-seed` starts from an empty profile.
- clauderig: `clauderig desktop` now walks you through setting profiles up — the ordered flow leads the group help, `desktop add` names the next step, and `open`/`quit` ask which profile instead of guessing when given no name.
  
- clauderig: understand Claude Code's per-profile Keychain entries (`Claude Code-credentials-<hash>`); refuse token-less credential round-trips; add `account add --from-session` repair; doctor now lists stored-account health
- clauderig: `clauderig sync` now backs up your Claude Desktop profiles — settings and chat history, never the login — staged as `desktop@<name>` with the same retention and redaction as the machine-wide install. `restore` recreates them on a machine that has never run `clauderig desktop`, each one signed out. Profiles follow the Desktop root's enabled flag, and `status` lists them. Removes `clauderig desktop share`, which pooled history between profiles by writing inside them.
  
  Also stops syncing `local-agent-mode-sessions/skills-plugin` — Desktop's own copy of the bundled docx/pptx/xlsx/pdf skills, 8 MB per profile that the app re-downloads on its own. Your next sync will drop it from the repo.
  
- clauderig: prune Desktop session sidecars whose transcript is gone. Transcripts were aged out of staging by mtime while their `claude-code-sessions` sidecars were never pruned at all, so the two trees drifted apart and staging accumulated titles for sessions that no longer existed. A staged sidecar is now retained exactly as long as the transcript it names, so retention drives both on one clock. Retention is deliberately NOT applied to a sidecar's own mtime — Desktop rewrites that on its own schedule, and sidecars a month old routinely name transcripts written days ago.
  
- clauderig: `desktop open` and `desktop quit` now resolve their target the same way — the profile you named, else the one bound to this directory, else a picker on a terminal (`quit` lists only the open windows), else an error naming both ways to say which. Neither picks for you. `quit` takes an optional name to match `open`, and reports "no profile windows are open" as a fact rather than an error.
- clauderig: new `clauderig desktop` command runs several Claude Desktop accounts side by side, each in its own permanent Electron profile, so they all stay logged in and their windows can be open together — `desktop add work`, then `desktop open work`. This is the opposite of the withdrawn session-switching feature and inherits none of its problems: nothing is captured, copied or decrypted, clauderig never reads Desktop's login, and each profile is a directory the app owns outright. macOS and Windows (where Anthropic ships Desktop); elsewhere it says so and points at `clauderig account`. Profiles live under ~/.clauderig, outside every sync root, so a logged-in session can never reach the sync remote — asserted by a test. Model and macOS launch mechanism credit guise by siddhjagani.
- clauderig: extend the secret tripwire to non-JSON files. Until now only parsed JSON was scanned, so a credential that wasn't JSON — Claude Desktop's `.audit-key`, an `id_rsa`, a stray `.pem` — synced untouched. Files are now judged on their name (key material is conclusive; `.npmrc`/`.env`/`.netrc` are confirmed against their content first) plus two unambiguous content rules, and a hit refuses the sync naming the file. Deliberately narrow: transcripts are never entropy-scanned, because a tripwire hit aborts the whole sync and a false positive there would stop syncing entirely.
  
- clauderig: `account switch` now holds Claude Code's own credential locks while it swaps. Claude Code guards its token refresh with two advisory locks — `<config-home>/.oauth_refresh.lock` and the legacy `~/.claude.lock` — and refreshes by reading the credential, making a network round trip, then saving; a swap landing inside that window was overwritten by the refreshed *old* account's token, leaving the machine authenticating as the account it had just left. Under the lock, Claude Code's own re-read sees the swapped credential and abandons the refresh. Two more capture-path fixes alongside it: `account add` refuses to run inside an isolated session profile (`CLAUDE_CONFIG_DIR`/`CLAUDE_SECURESTORAGE_CONFIG_DIR`), where it would have stored the machine-wide credential under the session account's name; and atomic writes now resolve a symlinked `~/.claude.json` instead of replacing the link with a regular file, which silently detached it from a dotfiles repo. Lock protocol and both fixes credit claude-swap (realiti4, MIT) PRs #167, #190/#205 and #201; the protocol was re-verified against the Claude Code 2.1.227 bundle.

### Rig

- rig: `rig explain` now describes what the run path will actually do. A Go module whose mains live under `cmd/` no longer gets `go run .`, and the `--dry-run` suggestion places the flag before any `--` so it enables dry-run instead of being forwarded to your program.
  

## 1.5.2
### 🩹 Fixes

- Running `changerig` or `shiprig` outside a configured repo now exits 0 with guidance, instead of exiting 1.
  
  Both route their bare invocation to `add` and `status`, which need a configured workspace, so merely running the binary anywhere else failed — while `rig` and `clauderig` exit 0 from the same place. Anything that probes an installed CLI sees that first: winget's validation VM runs the executable after installing a package, records the non-zero exit against the install, and labels the submission `Validation-Executable-Error`. It did so for ChangeRig in 1.4.0 (16 days to merge) and again in 1.5.1.
  
  Only a genuinely bare run is softened. `changerig -m "…"`, `shiprig status`, and the `add`/`status` subcommands invoked by name all still exit non-zero in an unconfigured repo — a CI gate calls `status` explicitly, and that contract is unchanged and now covered by its own test. The guidance text is identical either way; only the exit code moved.
  
- `clauderig`'s description no longer makes Windows tooling read the binary as an installer.
  
  komac decides whether a `.exe` inside a zip is an installer or a portable binary by substring-matching its PE `FileDescription` and `OriginalFilename` against `["installer", "setup", "7zs.sfx", "7zsd.sfx"]`. Nothing else about the binary is considered. clauderig's description read *"Sync your Claude Code **setup** across machines"*, so komac wrote `NestedInstallerType: exe`, winget unpacked the zip and put nothing on PATH, and the failure surfaced only as a moderator asking "Is this a Portable package?" — 23 days after the ClaudeRig 1.4.0 submission, and again on 1.5.1.
  
  It was never a quirk of the binary. `rig`, `shiprig` and `changerig` were always detected correctly, and `rig` actually contains *more* installer-related strings than clauderig; the only difference was one word in a description. Reworded to "configuration", and verified by rebuilding the Windows binary and re-running the analyzer: `NestedInstallerType: portable`.
  
  A test in `build/winres/` now fails if any tool's `FileDescription` or `OriginalFilename` picks up one of those words. It is deliberately stricter than komac, which matches case-sensitively — a capitalised "Setup" would slip past komac today, but it reads as an installer to a human and to any future tightening of that check. The correction step in `winget-submit.sh` stays as a regression detector: it now warns loudly rather than quietly fixing, because after this it should never fire.
  
- winget submissions go through komac again, so a version bump stops dropping half the package's metadata.
  
  All five 1.5.1 submissions drew `Manifest-Metadata-Consistency`: `PublisherSupportUrl`, `Copyright`, `Tags`, `ReleaseNotes`, `ReleaseNotesUrl` and `Commands` had all vanished compared to the published 1.4.0 manifests, and `Moniker` had regressed from `changerig` to `ChangeRig`. The cause is structural rather than a missing setting — GoReleaser writes each manifest from its own config, so whatever it has no field for is gone, while komac updates the *published* manifest and rewrites only the version, URLs, hashes and notes. `Commands` — what `winget search` and `winget install --command` read — has no GoReleaser field at all.
  
  `scripts/winget-submit.sh <version> [--submit]` now owns the lane: generate with komac, correct, verify, then submit. GoReleaser's winget publisher is disabled, its config kept so switching back is one line per package.
  
  The correction step is not incidental. komac analyses each installer instead of trusting the published manifest, and reads `clauderig.exe` as an installer — writing `NestedInstallerType: exe` for that one package while getting the other four right. That is the same misdetection that shipped in ClaudeRig 1.4.0 and returned 23 days later as a moderator asking "Is this a Portable package?". It is corrected and logged before submission.
  
  Because komac submits a directory as a separate step, `check-winget-manifests.sh` now runs **before** anything reaches winget-pkgs — a real gate, where every earlier version could only fire after the PRs were open. It also learned two things about manifests it had been assuming: the keys may sit at the root (komac) or inside each `Installers:` entry (GoReleaser), and winget-pkgs files are CRLF, which defeats `$`-anchored patterns. It now requires `Commands` too, so this regression cannot repeat silently. Fixtures captured from both producers, byte for byte, cover all four shapes.
  

## 1.5.1
### 🩹 Fixes

- The npm wrapper packages can now be published from an already-published release, so one channel failing no longer needs a new version to fix.
  
  `node scripts/npm/build-packages.mjs --from-release v1.5.0 --publish` downloads that release's per-tool archives, verifies each against the release's own `checksums.txt`, unpacks the binaries and publishes the wrappers — the same bytes every other channel already carries, signatures intact. A `npm republish` workflow runs it with the registry token, taking a tag and an optional dry run.
  
  This exists because v1.5.0 published its GitHub release, Homebrew cask, Scoop manifest and five winget PRs, and then skipped npm: a manifest check placed before the npm step failed on a false positive and took the rest of the job with it. Recovering from a laptop was not an option — the wrappers are built from GoReleaser's `dist/`, which holds the *signed* binaries and exists only on the runner that built them, so a local rebuild would have pushed unsigned Windows binaries to npm. The alternative, cutting a fresh version to fix one channel, drags every other channel along with it, including five more winget PRs into a queue that already takes weeks.
  
  Verified end to end against the real v1.5.0 release: 24 binaries unpacked into 29 packages, and the Windows binary inside the built package still carries its Authenticode signature.
  
- `status` and `doctor` now name the changesets that can never release, instead of reporting "nothing to release" and leaving the contradiction to a human.
  
  A changeset whose front matter omits the package line parses cleanly, counts as pending, and is attributed to no package — so it contributes to no bump and no changelog, forever. Nothing surfaced that: `status` printed "Changesets found, but nothing to release" while holding sixteen of them, and `doctor` cheerfully reported "16 changeset(s)" pending. In this repo they accumulated across a full release cycle; 1.5.0 nearly shipped three weeks of merged work with no changelog entry, and the oldest stranded file had been sitting there since before 1.4.0.
  
  The tool already knew. It has the changesets and the package list, so it can say which file is inert and why — `status` now lists each one with its cause (names no package / names unknown package(s) / names only ignored package(s)) and, when exactly one package is releasable, prints the exact command that writes it correctly:
  
  ```
  Changesets found, but nothing to release.
  
    brave-lamps-hum      names no package
    lonely-otters-drift  names no package
    typo-comets-race     names unknown package(s): example.com/nope
  
  Name the package in the front matter — `changerig add -t <type> -p example.com/demo` writes it correctly.
  ```
  
  `doctor` gains a `changeset targets` check carrying the same finding as a warning, so it surfaces without having to run `status` and read past a line that says everything is fine.
  
  A changeset naming at least one releasable package is never reported, including one that also names ignored packages — the empty plan is not that file's doing.
  
- A contended identity-journal lock no longer fails on Windows — it waits its turn, as it always did on Unix.
  
  `clauderig`'s journal lock is an advisory file lock taken by exclusive create. Unix reports `EEXIST` when someone else holds it, which the retry loop expects. Windows reports `ERROR_ACCESS_DENIED` instead while the name is held by a file *pending deletion* — precisely the window another writer's release opens when it removes the lock. That isn't `EEXIST`, so it fell through to the fatal branch: two `clauderig` processes running at once could report `lock journal: Access is denied` rather than serializing, and the concurrent-writer test failed on roughly half of CI's Windows runs — including on commits whose diff was nothing but markdown.
  
  The retry loop now treats that spelling as "someone has this name right now" and keeps waiting. It stays Windows-only, so a genuine permission fault on Unix is still fatal immediately; and even on Windows it is safe, because the loop already gives up at its deadline and proceeds unguarded rather than blocking a diagnostic forever.
  
- The winget manifest check now reads the manifests GoReleaser actually writes, and runs last so it can't block a publish.
  
  Its first live run failed all five correct manifests. The check was written against the *published* manifest shape, where winget's publish pipeline has flattened the keys to column 0; in what GoReleaser generates they sit inside each entry of the `Installers:` list, indented. The `^NestedInstallerType: portable$` anchor therefore matched nothing, anywhere, ever — the check could only pass a manifest that would never exist.
  
  It cost more than a red tick. The step sat before the npm publish, so v1.5.0 published its GitHub release, Homebrew cask and five winget PRs, and then skipped npm entirely, leaving that channel a version behind a release that was otherwise fine.
  
  Two changes:
  
  - **It reads the real shape**, matching the keys wherever they are indented, and counts per installer rather than per file: a manifest with x64 portable and arm64 not is broken for half its users and used to pass. Fixtures are the bytes GoReleaser produced for the RigSmith.Rig 1.5.0 submission, captured verbatim, with the half-broken variant alongside — `go test ./scripts/` runs the script against both, so the check that gates a release is itself covered.
  - **It runs last.** The winget PRs are already open by the time it can look at them, so it is an alarm, not a gate: it has nothing left to prevent and everything left to break. A reporting check must not sit upstream of a publish.
  

## 1.5.0
### 🚀 Enhancements

- `rig alias` installs short shell aliases for the verbs you type most — `rr` run, `rb` build, `rt` test, `rf` format, `rl` lint, `rcd` cd, `ri` install, `rup` upgrade, `rrm` uninstall, `rk` kill, `rw` watch. They're written to your shell startup file (zsh, bash, fish, or PowerShell) in their own marked block, separate from `rig setup`'s completion/cd block, so the two are managed independently: `rig alias install` / `rig alias remove` splice idempotently and never touch your setup block, and vice versa. Aliases are opt-in (they claim names in your shell's namespace) and named to avoid shadowing common commands — the uninstall alias is deliberately `rrm`, not `run`. `rcd` is rendered as a self-contained cd function (since `rig cd` can only print a path, not change the parent shell) that works with or without the setup wrapper. You choose which to install: on a terminal `rig alias install` shows a checklist, and `--only rb,rt,rcd` / `--all` pick without prompting; off a terminal (pipes, CI, `rig setup --aliases`) it takes the full set. Re-running is an edit — the checklist comes up pre-checked with what you already have, so unchecking an alias removes it and checking one adds it (the block is replaced with your current choices); uncheck everything to remove the block outright. The block always renders in canonical order so it stays diff-stable. `rig alias list` shows the set; `--print` inspects the snippet without writing. For a one-command setup, `rig setup --aliases` installs the shell integration and the aliases together, and a plain `rig setup` now points you at the flag.
  
- `shiprig release --channels` builds one target channel instead of the whole matrix. A Velopack app's `build` step packs every configured channel the host can handle — on a Mac that's both macOS RIDs *and* the cross-compiled Windows installer — so producing a single `.dmg` to hand someone meant editing `channels` in `velopack.json` and remembering to put it back. Now `shiprig release --channels osx-arm64 --dry-build` packs just the Apple-silicon installer (unsigned, for a local rehearsal), and `--channels osx-arm64 --only build` does the signed, notarized one. The flag takes a comma-separated list, matches case-insensitively, and builds in the order `velopack.json` declares regardless of how you type it; a name the config doesn't declare is an error listing the ones it does, so a typo can't quietly produce an empty build. Interactive releases don't need the flag at all: the plan editor grew a **Build channels** section beneath the steps, where `space` toggles a channel and `n` narrows to the one under the cursor (the last checked channel won't untoggle — an empty build isn't a state worth reaching). The list is discovered by dry-running the build, so it appears only for a release that actually has channels, and `--channels` preselects it when both are used. The underlying `channels` field is part of the adapter protocol's artifacts request and response, so an ecosystem with no channel concept simply ignores it.
  
- `clauderig account doctor` and `account watch` give a name to a failure mode that previously had no diagnostic at all. Claude Code's signed-in identity lives in two places written by independent code paths — the credential (the macOS Keychain, else `~/.claude/.credentials.json`) and the `oauthAccount` block in `~/.claude.json` — and nothing reconciles them. The server authenticates every request as the credential while every screen shows you the block, so once they drift apart, published artifacts, usage and rate limits land on an account the UI never names and no error is ever raised. Diagnosed from a live machine where the Keychain held one org for two weeks while the block named another. `doctor` prints both halves side by side and exits non-zero on a mismatch; `watch` polls and records each flip to `~/.clauderig/account-journal.jsonl` along with every Claude Code process alive at that instant, which is what makes attributing a change to its writer possible after the fact. Only identity-bearing fields count as a change — the file mtime and the process list are deliberately excluded from the fingerprint — so a poll loop can't bury real events under its own noise. Both commands are read-only and never write a credential. `add` and `list` run the same check and warn, since `list`'s `→` marks claudeRig's own pointer rather than proof of what the server sees.
  
  `doctor --fix` repairs a desync by rewriting the `oauthAccount` block from the stored profile of whichever account matches the live credential, and repointing `active.json` at it. The direction is the only safe one: the credential is what the server authenticates you as, so it is the truth, and the block is local belief — so the repair makes the belief honest and never touches the credential, meaning no running session is logged out. It makes the display honest about who you already are rather than choosing an account for you; `switch` remains the way to actually change account.
  
  `switch` is hardened to match: it now reads the target's stored `oauthAccount` block *before* any mutation and refuses when it's missing, instead of writing it best-effort after the credential had already moved. The old ordering meant that switching to an account with no stored block produced precisely this desync and still reported `Switched to …`.
  

### 🩹 Fixes

- Every ecosystem adapter now reports what its tool actually said when a command fails, whichever stream the tool chose.
  
  The .NET fix — errors built from stderr alone lose the diagnosis whenever a tool writes it to stdout — was not specific to .NET. `node`, `cargo`, `gomod`, `tauri` and `electron` all wrapped `strings.TrimSpace(stderr)` the same way, so any of them could reduce a real failure to an exit code and a colon. Meanwhile `velopack` had already hit this with `vpk` and fixed it locally, with a comment describing the identical `exit status 255:` symptom.
  
  That treatment is now one shared helper, `core/cmderr.Detail`: stderr plus the tail of stdout (bounded to 20 lines, so a build log can't bury the summary it ends with), or `(no output)` when a command fails silently. All seven adapters use it, and the two private copies are gone.
  
  Two nearby callers were deliberately left alone, because the pattern is only a bug where stdout carries diagnostics:
  
  - `core/auth`'s 1Password path — `op read`'s stdout is *the secret*. Appending it to an error would write a credential into a message that gets logged.
  - `core/plugin`'s subprocess host — stdout is the JSON protocol channel, not human output, and the plugin contract puts errors on stderr. It already falls back to the bare error rather than printing a dangling colon.
  
  The behaviour is pinned by tests on the shared helper (each stream alone, both together, the silent case, the line bound) plus the adapter-level wiring test.
  
- A lockstep group's release plan now lists every member, not just the ones carrying a changeset — the bump was already moving all of them.
  
  Packages that share a `Directory.Build.props` take their version from that one file, so writing a bump into it moves every member whether or not it has a changeset. Coordination only ever ran over the members that were already releasing, so the plan reported a subset of what the release did. In Avalite, one changeset on `Avalite.Core` printed a five-package plan and then moved all nine: `Avalite.Editing`, `Avalite.Icons`, `Avalite.IconTool` and `Avalite.Previews.Sdk` were versioned with no plan entry, no changelog, and would have been published at the new version.
  
  Lockstep now coordinates *and* adds the non-releasing members, the way fixed groups already do. Ignored packages are still skipped: the shared file moves their number, but `ignore` means "do not release this". The guard drops from "fewer than two releasing" to "none releasing", because with a shared version file a single releasing member is enough to move the whole group.
  
  Three tests cover it — the pull-in, the ignored-member exclusion, and the no-changesets case that must not manufacture a release. The first was verified to fail against the previous behaviour.
  
- `clauderig sync`'s secret tripwire no longer aborts the sync on two shapes it was misreading as credentials. Desktop names MCP tools `mcp__<server-uuid>__<tool>`, and the UUID escape hatch only recognized a UUID in *leading* position (`local_<uuid>`), so every approved MCP tool name in a Cowork session — and the matching entries in that session's `.claude/settings.local.json` — tripped as high-entropy. The entropy backstop now strips embedded UUIDs anywhere in the string and judges what's left, which covers both shapes; a blob that stays long and opaque after the UUID comes out still trips. npm/yarn lockfile `integrity` digests (`sha512-…`) are also exempt now: they're public content hashes of published packages, and they were tripping non-deterministically — only the ones whose base64 happened to contain no `/` got past the path filter, so a synced lockfile would fail on a random fifth of its entries.
  
- `shiprig publish` now loads `.env`/`.env.local`, so a registry key kept in a local `.env` reaches the push instead of the push going out with no credential.
  
  Only `release` and `init` ever called the env loader. A direct `shiprig publish` ran with the bare ambient environment, so the dotnet adapter's `NUGET_API_KEY` fallback (and core/auth's `env:NAME` references, and the OIDC context probe — all `os.Getenv` lookups) saw nothing: `dotnet nuget push` ran without `--api-key` and the feed rejected it. Exporting the same variable into the shell fixed it, which is what made this env loading rather than the key. The persistent `--no-env` flag was documented on `shiprig publish --help` as "skip .env/.env.local loading for this run" while that command never loaded any.
  
  `publish` now layers `.env`/`.env.local` under the ambient environment (a real `export` still wins) and *exports* the result for the run, before anything resolves a credential. Exporting rather than threading the map through `plugin.PublishRequest` is what the publish path needs: every credential lookup on it reads the process environment, and the adapters spawn their package manager with an inherited one — which is exactly why the same publish works under `shiprig release`, where it runs as a subprocess seeded with that environment. `--no-env` skips the file layer, making it a no-op.
  
  Auditing the other holders of the persistent flag turned up two more:
  
  - `shiprig doctor` probed `gh auth status` with the ambient environment only, so a `GH_TOKEN` declared in `.env` reported "not authenticated" while the release that check gates authenticated fine. It now probes with the layered view, honouring `--no-env`. It also *reports* an unreadable `.env` as a failure rather than quietly falling back to the ambient environment: `release` and `publish` both refuse to start on that error, so the one command whose job is to warn you should not be the one hiding it. The `gh` probe still runs, so a single bad file doesn't blank the rest of the report.
  - `rig`'s custom commands (`.rig.json` `commands`) loaded `.env` *regardless* of `--no-env` — the same flag inert in the opposite direction. Both env builders did it: `customEnv` for the shell/argv forms, and `customEnvMap` for the script form, where it feeds a Tengo script's `ctx.env` *and* the runner its `sh()` calls go through. They now share one file-layer reader that honours the flag, matching the built-in verbs.
  
  `shiprig tag` takes the flag too but creates local tags only — no credential, nothing for the layer to feed. The remaining subcommands (`add`, `status`, `version`, `info`, `config`, `packages`, `pre`, `ui`) are inherited from changerig and do no env-dependent work.
  
  Four tests cover it: an end-to-end `publish` run against a fake `dotnet` on PATH asserts the push carries `--api-key` from a key present only in `.env` (verified to fail on the old behaviour, with the reported keyless push), a `--no-env` run asserts it does not, and unit tests pin the export precedence and the `rig` custom-command flag across every command form.
  
- The .NET adapter no longer mistakes an `<ItemGroup>` item's `<Version>` metadata for the project's version — it was reading the wrong number, and the matching write path was corrupting the item.
  
  MSBuild spells item metadata with the same element syntax as a property, so a custom item can legitimately carry its own `<Version>`. Avalite's icon packs do exactly that: an `<IconPack>` item declares the pack's version alongside its name and source directory. The adapter matched `<Version>` anywhere in the document, so for a project whose `<ItemGroup>` precedes its `<PropertyGroup>` it reported the icon pack's `0.2.0` as the package version — visible in `shiprig info` as one package sitting at a version nothing had ever released.
  
  The write half was worse, because `writeVersion` targets "the same element `fromText` reads". A bump would have spliced the new version into the icon pack's metadata and left the project's own version untouched — silently changing a value that feeds the baked pack manifest, while the release appeared to succeed. Nothing about that surfaces until someone notices the pack version drifting with each release.
  
  Version reads and writes are now scoped to `<PropertyGroup>` blocks, so item metadata is invisible to both. The element-choice in `SetVersion` (`Version` wins over `VersionPrefix`) is scoped the same way, since an item's metadata should not decide which element a project bumps. A project whose only `<Version>` is item metadata is correctly treated as having no project version, so the bump is inserted into a `PropertyGroup` rather than hijacking the item.
  
  Three tests cover it — discovery, the in-place bump, and the insert-when-absent path — each verified to fail against the previous behaviour.
  
- `clauderig sync` no longer ages project memories out of the sync. Memory files
  (`~/.claude/projects/<slug>/memory/`) live under `projects/`, so the 30-day
  retention window applied to them exactly as it did to transcripts — a memory that
  hadn't been rewritten in a month stopped syncing and was then deleted from the
  staged tree, leaving a restored machine with a `MEMORY.md` index pointing at files
  it never received. Memory is durable state rather than a dated record, and a few KB
  per file, so it is now exempt from the window on both paths that enforce it: the
  copy-time cutoff and the staging prune. A project whose transcripts have all aged
  out also keeps its slug when it still has memory, so the memory keeps a home.
  
- rig prune now removes merged worktrees that contain submodules — git refuses a plain `worktree remove` on them ("working trees containing submodules cannot be moved or removed"), so prune force-removes worktrees it has already verified clean. The confirm screen also no longer swallows the per-item table when a run removes nothing, so a failed removal shows its reason instead of a bare "nothing to prune".
- A failing `dotnet` command now reports what went wrong instead of `exit status 1:` and nothing.
  
  The .NET adapter captured both streams and built its error from stderr alone. The dotnet CLI writes its diagnostics to **stdout** — a rejected push says `warn : No API Key was provided` and `error: Response status code does not indicate success: 403 (Forbidden).` there, with stderr empty — so the one thing that explained the failure was captured and discarded, and a 403 surfaced as an exit code, a colon, and blankness. Reproducing the command by hand was the only way to see the reason.
  
  Errors now carry stderr plus the tail of stdout, bounded to the last 20 lines so `dotnet pack`'s build log can't bury the summary it ends with, and a silent failure reads as `(no output)` rather than trailing off. This matches the treatment the velopack adapter already applies to `vpk`, which writes its fatal line to stdout for the same reason.
  
  Tests cover each stream in isolation, both together, the silent case, the bounding, and the end-to-end wiring through `runCmd` — the last using a sentinel split across `printf`'s format and argument so it exists only in the command's output and never in the argv the error echoes back. (Asserted the obvious way, that test passes with the fix backed out.)
  
- `clauderig sync` no longer syncs `node_modules`. A Cowork session that runs a build leaves its dependency tree inside the session's `outputs/` dir, which sits under an allowed tree — so tens of thousands of reinstallable files rode along with the session metadata (10 MB in one session here, plus the lockfile churn that was tripping the secret scanner). Allowlist rules gained an any-depth form, `**/name`, which matches that segment wherever it appears and prunes the whole subtree; specificity is now measured by how many path characters a rule pins down rather than raw pattern length, so a short any-depth exclude correctly outranks the long include it sits inside. Both roots exclude `**/node_modules`, covering session build output and skills with npm deps alike. Note that this only governs what future syncs stage: a `node_modules` tree already committed to your sync repo stays there until you remove it.
  
- `clauderig account`'s profile-block write is now atomic, and `doctor --fix` refuses an ambiguous repair. Both are follow-ups to the identity-desync tooling.
  
  Writing the `oauthAccount` block used `os.WriteFile`, which truncates the destination before writing. `~/.claude.json` holds far more than the identity block — project state, history, per-org caches, around 75 KB in practice — so a failure partway through would have left it truncated, and would also have made `switch`'s "credential rolled back, nothing changed" message untrue, since the credential would be restored while the profile stayed corrupt. The write now goes to a sibling temp file that is flushed and renamed over the destination, so the file is either wholly the old contents or wholly the new one, never a fragment. The destination's permissions are carried across rather than inherited from the temp file.
  
  `doctor --fix` located the account to repair from by organization and took the first match. Two logins can legitimately belong to the same organization, and a credential names only the organization — no email, no account uuid — so there was nothing to tell them apart, and the repair could have stamped one identity's profile block over another's. That is precisely the mislabeling the command exists to prevent, so it now refuses when more than one stored account claims the credential's organization, names the candidates, and points at `switch` or a fresh `add` to resolve it deliberately.
  
- `shiprig publish` and `shiprig tag` report each git tag once, instead of once per package sharing it.
  
  Both tagging loops iterated packages and rendered a tag for each. A `tagTemplate` like `v${version}` collapses every package in the repo onto one tag, so a 12-package repo printed `would tag v0.2.0 → push origin` twelve times for the single tag it would create. A real run was worse in a quieter way: one `tagged+pushed` followed by eleven `tag exists`, because each iteration re-read the tag the previous one had just created — reporting a tag it made as pre-existing. `shiprig tag`'s summary counted the same way, so "12 tag(s)" meant one.
  
  Both loops now skip a tag they have already handled this run, so the output has one line per git ref and the counts match what the run actually did. A tag left over from a *previous* run still reports `tag exists`, once.
  
  Covered by an end-to-end `publish --dry-run` over three packages sharing `v${version}`, asserting the tag is reported exactly once (three times before the fix).
  
- `clauderig sync` no longer lets one runaway transcript wedge the whole sync. A single marathon session can produce a `.jsonl` of several hundred MB — GitHub warns past 50 MB and refuses the push outright past 100 MB, so one such file took every other file down with it and the sync could never complete. Files above `retention.maxFileBytes` (default 50 MB, under the warning rather than at the cliff) are now dropped, and any copy an earlier uncapped sync had already staged is removed, so the cap can dig an existing repo out of the hole it was added to fix. Dropped files are named in the sync output rather than silently omitted — they're whole conversations, not incidental churn. A config predating the setting gets the default; disabling the cap takes an explicit negative value.
  
- The release workflow now verifies its own winget manifests, and a new script answers a moderator's questions before they're asked.
  
  `RigSmith.ClaudeRig` 1.4.0 took 23 days to merge because its manifest wasn't `NestedInstallerType: portable`: winget unpacked the zip and put nothing on PATH, automatic validation reported it as an unattended-install timeout (which reads like flakiness), and it took a human asking "Is this a Portable package?" to name it. Every pipeline we own was green the whole time.
  
  `scripts/check-winget-manifests.sh` runs after GoReleaser and fails the job unless every generated manifest is portable with a command alias per binary. GoReleaser opens the PRs before the check can run, so this is an alarm rather than a gate — but it fires in minutes instead of weeks, while the submission is still fresh enough to fix quietly.
  
  `scripts/winget-note.sh <version>` posts a short note on each open submission — portable, what lands on PATH, publisher, and that the binaries are signed. It previews by default (it comments on a third-party repo), skips PRs it has already noted, and exists because our submissions keep drawing `Policy-Test-1.2` manual review: ChangeRig 1.4.0 needed six waiver rounds.
  
  `docs/WINGET-SUBMISSIONS.md` records what the 1.4.0 batch actually cost and why — including that two of the five merged the same day, so winget is not uniformly slow for us — and the evidence against the obvious-but-wrong theory that the word "Claude" is what draws manual review (`RigSmith.ClaudeRig` has never tripped it; ChangeRig, with no brand word at all, tripped it twice).
  

## 1.4.0
### Minor Changes

- `rig build <name>` now disambiguates duplicate project names, just like `rig run`. When the same project is checked out in more than one location (e.g. a nested worktree) and its name matches several targets, `build` opens a picker on a TTY; off a TTY it lists the candidate paths and returns actionable guidance (narrow the name, run `rig build` from the target directory, or exclude the extra copies in `.rig.json`) — instead of silently falling through to the repo-root build command.
  

### Clauderig

- clauderig: `search` command finds Claude Code sessions by title or content across live ~/.claude and synced history, grouped into named sessions with ready `claude --resume` commands (--raw for grep lines, --all for every file); `restore`/`pull` now nudge you to restart Claude Desktop so recovered Code sessions reappear in the Code tab

## 1.3.0
### Minor Changes

- Install the whole toolchain with one command via a new combined `rigsmith` archive (all four binaries): `winget install RigSmith.Rigsmith`, `scoop install rigsmith`, `brew install --cask rigsmith/tap/rigsmith`, or `irm https://rigsmith.sh | iex`. Per-tool packages still ship. Also fixes the banner mojibake on legacy Windows consoles by switching the output code page to UTF-8 at startup.
  
- Add `shiprig release --rehearse`: a full dry run that touches neither git history nor the network. Shorthand for `--local --skip commit,tag` — version, build, and sign run for real while nothing is committed, tagged, or pushed. Like `--local`, it's a real run, so it can't combine with `--dry-run` or `--dry-build`.
  
- Surface duplicate-named projects instead of silently collapsing them by name (common with nested worktrees under `.claude/worktrees/`): `rig info` and `--all`/workspace views now list every copy with its path. `rig run <name>` matching several projects opens a picker (name · ecosystem · path) on a TTY, or lists the paths and errors actionably off one, rather than falling through to a misleading "Couldn't find a project to run." Name resolution also gained .NET dot-short matching (`App2` → `Tweed.App2`).
  

### Velopack

- Velopack: a new `macos.plist` config key feeds a custom `Info.plist` to `vpk pack --plist`, for bundle keys vpk doesn't generate (`NSServices`, `CFBundleURLTypes`, …). The adapter renders `${version}` to the release version before packing and drops `--bundleId` automatically (the plist supplies `CFBundleIdentifier`); `--icon` still applies. Omitting `macos.plist` keeps the current behavior.
  

## 1.2.1
### Velopack

- Velopack: the macOS install DMG now opens as a proper "drag to Applications" window (backdrop + arrow, app icon beside the Applications folder), and the mounted volume carries the app icon. The layout is written deterministically by building the `.DS_Store` directly instead of driving Finder, so builds are reproducible and work headless / in CI. Apps can override the built-in backdrop via `macos.dmgBackground` (and `macos.dmgWindow` for a HiDPI image's logical size).
  
- Velopack: re-packing the same version is now idempotent. The adapter clears that version+channel's existing nupkg(s) before `vpk pack` (prior versions stay, so delta generation still works), so vpk no longer fails with "a release equal or greater already exists" — `shiprig release --from build` resumes cleanly after a partial failure and local re-runs no longer need a manual `dist/releases` cleanup.
  

## 1.2.0
### Minor Changes

- Add `shiprig release --local`: run the full release pipeline for real but skip every network step (`publish`/`push`/`release`/`issues`), producing real local artifacts. Composes with `--only`/`--skip`/`--from`/`--to`; mutually exclusive with `--dry-run`/`--dry-build`.
  
- Velopack packaging is no longer .NET-only — the adapter now overlays **dotnet, cargo, node, and go**, releasing a `velopack.json`/`.jsonc` beside any of their manifests as a self-updating desktop app. `base` pins the ecosystem (else auto-detected); `build.command` builds the pack directory for non-dotnet bases (dotnet still auto-runs `dotnet publish`). Existing dotnet configs are unchanged.
  

### Patch Changes

- The release `build` step now inherits the run's resolved environment (`.env`/`.env.local` + ambient), so a desktop signer (Velopack/Tauri/Electron) gets secrets like `AZURE_*` straight from `.env.local` — no separate `source` or `signing.env` entry needed.
  
- `rig`'s dev-verb discovery no longer double-counts a project that has a Velopack (or Electron/Tauri) overlay file beside it. Overlay ecosystems re-emit their base-language project for the release path; surfacing them as dev targets produced a duplicate that, because `topoSort` keys by name, shadowed the real base target with an overlay copy that maps no `run`/`build`/`test` verb. The visible symptom: a configured `defaultProject` naming such an app "didn't match a runnable project", so a bare `rig run` opened the picker instead of launching it. Dev verbs now act only on the base ecosystem.
  
- `rig prune` now opens with a one-line banner — working directory, current branch, and primary-checkout-vs-worktree — so it's clear which repo you're tidying and that the current checkout is protected.
  
- The interactive `rig run` picker gains a `d` key that sets the highlighted project as the repo's `defaultProject` (so a bare `rig run` launches it without the picker), or clears it when pressed on the project that already is the default. The current default is marked with a green "★ default" tag in the list.
  
- Fix Velopack Windows packaging when cross-compiling from macOS/Linux: the adapter now prepends vpk's `[win]` directive and signs via a new host-aware `windows.signTemplate` (native Windows still uses `windows.trustedSigning`). `$VAR`s in the template expand from the build env, and `--storepass` tokens are redacted from echoed commands.
  

### Velopack

- Velopack: host-agnostic Windows signing, a real install DMG, and legible failures.
  
  - **Azure Trusted Signing now works from any host with no hand-written `signTemplate`.** When cross-compiling a Windows build from macOS/Linux, the adapter mints a Trusted Signing token from the `AZURE_*` service-principal creds in the build env and synthesizes the `jsign` command itself (RFC3161 timestamp + `--signExclude '\.dll$'` baked in). On Windows it still uses vpk's native `--azureTrustedSignFile`. A pre-set `AZURE_CODESIGN_TOKEN` is honored, and an explicit `signTemplate` still overrides. Missing creds now fail fast naming exactly which `AZURE_*` variable is absent, instead of an opaque signer error.
  - **macOS DMG is now a proper installer window** — the `.app` staged next to an `/Applications` symlink, arranged in icon view (drag-to-install), with a plain-symlink DMG fallback when Finder scripting is unavailable.
  - **The `version` step no longer fails for a project in a subdirectory.** The changerig version writer now populates `Package.Dir`, and the Velopack overlay falls back to the manifest's directory when `Dir` is empty — previously it resolved the base ecosystem at the repo root and errored.
  - **`0.0.0` no longer breaks `--dry-build`/`--only build`:** a skipped `version` step packs a valid `0.0.1` snapshot; a real build at `0.0.0` errors with guidance.
  - **Failures are legible.** Command errors now include the tool's stdout (not just stderr) — vpk writes its fatal line to stdout, so errors that read `exit status 255:` now carry the real reason. The release TUI's failure panel surfaces the failing command's output instead of only `step 'X' failed`.
  

## 1.1.0
### 🩹 Fixes

- Validate `add --package` names against the workspace, and drop ignored packages from the picker and the suggestion list
  

### Minor Changes

- Add `clauderig mv <src> <dst>` — move or rename a directory and relink its Claude Code history so the conversation stays attached. It renames the `~/.claude/projects` slug dir(s), rebases the cwd inside the transcripts, and updates the Desktop session metadata and settings additionalDirectories. Guards against moving a directory a live Claude session is running in, and against clobbering existing destination history. `--dry-run` previews; the move requires an interactive confirmation.
  
- `rig prune` now always shows why each worktree/branch was kept (the aligned name/state/reason table renders even when nothing is removable), and can force-remove kept items: `rig prune <name> --force` overrides a soft skip (unmerged, dirty, upstream-gone), and the confirm screen's `[f]` opens a checklist of forceable items. Hard rails still hold — the current, base, and primary checkouts can never be force-removed.
  
- rig custom commands now run cross-platform by default. A `.rig.json` shell-string command (e.g. `"lint": "eslint . && prettier --check ."`) executes through an in-process portable shell — pipes, `&&`/`||`, `$VAR`, globbing, and `cp/mv/rm/mkdir` all behave identically on Linux, macOS, and Windows, so per-OS `os.{macos,windows,linux}` variants are no longer needed just to be portable.
  
  Opt back into the OS shell with `"shell": "system"` (config-level, or per command) for scripts that need a real userland (`sed`, `awk`) or OS-specific syntax. Argv-form commands are unaffected (still exec'd directly).
  
  Behavior change: existing shell-string commands switch from `/bin/sh -c` / `cmd.exe /c` to the portable shell. The output and exit code are unchanged; only the interpreter differs. Set `"shell": "system"` if a command relied on a host-shell feature the portable shell doesn't provide.
  
- rig custom commands gain a Tengo `script` form for cross-platform command bodies with real logic. Alongside the shell-string and argv forms, a `.rig.json` command can now be a script:
  
  ```jsonc
  "commands": {
    "release": {
      "script": [
        "mkdir(`-p`, `dist`)",
        "log(`building for ` + ctx.os)",
        "if ctx.ecosystem == `go` { sh(`go build ./...`) }",
        "sh(`tar czf dist/app.tgz dist/app`)"
      ]
    },
    "clean": { "script": { "file": "./scripts/clean.tengo" } }
  }
  ```
  
  The script runs through the shared `core/script` runtime with `sh()`, `cp()`/`mv()`/`rm()`/`mkdir()`, `log()`, and `fail()` builtins — `sh()` and the file ops go through the portable shell by default, so the body is cross-platform (use `"shell": "system"` to opt `sh()` into the OS shell). A `ctx` object exposes `args`, `env`, `root`, `cwd`, `ecosystem`, and `os`. `--dry-run` previews side effects. Accepts a string, an array of lines, or `{ "file": "path.tengo" }` (resolved relative to the config; a non-`.tengo` extension still loads but is flagged as a likely typo).
  
- shiprig release: three ergonomics features that let custom pipelines (e.g. a local Velopack desktop release) stay declarative instead of falling back to hand-written shell.
  
  - **`${version}` is now the new (bumped) version**, resolved from the pending changesets at plan time — so it is correct in `--dry-run` and in every step, with no need to re-read the bumped value out of a manifest. Adds `${lastVersion}` (the pre-bump version) and `${nextVersion}` (an explicit alias of `${version}`), each with addressed (`${lastVersion.<pkg>}`) and aggregate (`${lastVersions}`/`${nextVersions}`) forms; also exposed on the script `ctx`.
  - **`commit.paths`** scopes the release commit to the listed paths (`git add -- <paths>`) instead of `git add -A`, keeping unrelated working-tree changes out of the release commit.
  - **Single-app repos default to the `vX.Y.Z` git tag.** A repo with exactly one discovered, non-Go package has no sibling name to disambiguate, so the tag now defaults to `vX.Y.Z` instead of `<name>@<version>`. (A repo with a second package — even an ignored one — stays on `<name>@<version>`.) **BREAKING** (treated as a minor for now): a single-package non-Go repo that was tagging `name@version` will switch to `vX.Y.Z` on its next release — set `tagTemplate: "${name}@${version}"` to keep the old tags. Go is unaffected (its `dir/vX.Y.Z` module-path tags are required for `go get`, and a root module already tags `vX.Y.Z`).
  - **`tagTemplate`** (changeset config) overrides the git tag for any repo, e.g. `"v${version}"` or `"${name}@${version}"`. Honored consistently by the tag, publish, and forge-release steps and the `${tag}` variable. Placeholders: `${version}`, `${name}`.
  
  See `examples/velopack-desktop/` for a worked configuration.
  
- Add a Velopack ecosystem adapter. A .NET project with a sibling `velopack.json` is now a first-class release unit: shiprig's `build` step runs `dotnet publish --self-contained` + `vpk pack` for each configured channel (RID), wraps the notarized macOS `.app` in a `.dmg`, and the `release` step attaches the installers **and the self-update feed** to the GitHub release — replacing both a hand-rolled `pack.sh` and a `release-github.sh`/`vpk upload` script.
  
  - **Overlays dotnet** (like Tauri overlays cargo): the adapter claims the `.csproj` next to a `velopack.json` and owns its build, while plain dotnet keeps packing ordinary libraries to NuGet. Version discovery and stamping delegate to the dotnet adapter, so csproj/`Directory.Build.props` handling is reused unchanged.
  - **Config in `velopack.json`** next to the project: `packId`, `channels` (RIDs), `mainExe`, `icon`, and per-OS signing (`macos.signIdentity`/`notaryProfile`, `windows.trustedSigning`). Signing secrets ride in through the existing signing-env seam, not the file.
  - **Host-aware**: macOS channels build only on a macOS host (signing/notarization/DMG); Windows/Linux channels cross-build anywhere. `--dry-build` (snapshot) builds everything unsigned for a fast rehearsal.
  - **vpk compatibility check**: the build fails fast if the installed `vpk` CLI major differs from the `Velopack` `<PackageReference>` the project pins.
  
  The update feed needs no `vpk upload`: Velopack's in-app updater finds updates by listing a release's assets over the GitHub REST API (the `releases.<channel>.json` index `vpk pack` produces, plus the `.nupkg` payloads named in it), so attaching those files to a published release via the generic forge step is a complete, working feed. The result is a fully native desktop release — no packaging or upload scripts.
  

### Patch Changes

- Embed per-tool icons and version metadata into the Windows .exe builds
  
- Fix the `tag` step never advancing a Go module past its first release. The gomod adapter treated the latest git tag as authoritative over the `// rigsmith:version` comment, so after `version` bumped the comment to the pending release, `shiprig tag` re-read the *previous* version from the existing tag and refused to create the new one ("0 tags, 1 already present"). It now takes the higher of the comment and the latest tag, so the comment — bumped ahead of the tag for a pending release — wins and the tag step creates `vX.Y.Z`. A released tag ahead of the comment is still authoritative.
  
- Extract the Tengo scripting runtime and the cross-platform portable shell into shared `core/script` and `core/shellrun` packages (previously private to shiprig's release pipeline), so other tools can reuse them. No behavior change for shiprig releases.
  

## 1.0.0
### Major Changes

- Initial release
