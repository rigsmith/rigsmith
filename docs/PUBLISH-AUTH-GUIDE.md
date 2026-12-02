# Publish authentication

`shiprig publish` authenticates to each registry in one of three ways, chosen by
precedence. You don't pick a mode globally — you configure a source, and shiprig
uses the best one available at publish time:

1. **OIDC trusted publishing** — tokenless, for CI (GitHub Actions / GitLab).
2. **A secret reference** — `op://…` (1Password), `env:NAME`, or `cmd:…`, for
   local/manual publishing or any non-OIDC context.
3. **Ambient credentials** — whatever the package manager already has
   (`~/.npmrc`, `cargo login`, `NUGET_API_KEY`, stored feed creds). This is the
   pre-configuration default, so existing setups keep working untouched.

Precedence per registry: an explicit secret ref wins; otherwise OIDC when a CI
OIDC context is present and not turned off; otherwise ambient.

Resolved secrets are **masked** in all shiprig output and fetched **just-in-time**
(cached once per ref per run, so a 1Password biometric prompt happens at most
once per secret).

## Quick reference

| | npm | crates.io | NuGet.org |
|---|---|---|---|
| config block | `node` | `cargo` | `dotnet` |
| OIDC switch | `oidc: "auto"｜"off"` | same | same |
| secret-ref | `auth: "op://…"` | same | same |
| extra for OIDC | — | — | `user: "<nuget username>"` or `"env:NAME"`; unset, `NUGET_USER` |
| provenance | `provenance: "auto"｜"always"｜"off"` | — | — |
| env fallback | `NPM_TOKEN` | `CARGO_REGISTRY_TOKEN` | `NUGET_API_KEY` |

Config lives in `.changeset/config.json` under the per-ecosystem block, keyed
by ecosystem id — `node` for npm packages, not `npm`. A block under an
unrecognized key is never read and never complains.

## OIDC trusted publishing (CI)

No stored secret, ephemeral credentials, and (npm, public repos) automatic
provenance. One-time, register your release workflow as a Trusted Publisher on
the registry:

- **npm** — `npm trust github <package> --file <workflow>.yml --repo <owner>/<repo>
  --allow-publish` (npm 11.5.1+), or npmjs.com → package → Settings →
  Trusted publishing. The CLI is what makes this bearable when a release
  publishes many packages: registering rigsmith's own 41 wrappers is a loop,
  not 41 web forms. `npm trust list <package>` reads back what is registered.
  **Several configurations per package, now.** The CLI docs for `npm trust` said
  "Currently, the registry only supports one configuration per package", and
  that held until at least September 2026; by 2026-09-26 the registry kept a
  second (release.yml beside goreleaser.yml on the same package), and
  `npm trust list --json` prints one JSON object per configuration, one after
  another. An existing connection still cannot be edited: revoke it
  (`npm trust revoke --id <id> <package>`) and make a new one.
  `scripts/npm/trust-publishers.mjs --replace` does both for this repository.

  A configuration names a workflow FILE, so the practical consequence is that
  everything publishing a given package has to live in one file. rigsmith's
  release and its npm recovery path are two jobs in `release.yml` for exactly
  this reason: as separate workflows, the second could never publish without a
  stored token, which is the thing trusted publishing exists to remove.
- **crates.io** — crates.io → crate → Settings → Trusted Publishing
- **NuGet.org** — nuget.org → account → Trusted Publishing. The policy names
  the GitHub repository (owner and name) and the workflow FILE that publishes,
  such as `release.yml`; a push from any other repository or file is refused.
  Then give shiprig the policy creator's username: `dotnet.user` (a name, or
  `env:NAME`), else the `NUGET_USER` environment variable, which needs no
  config at all. With no `dotnet.packageSource`, packages go to
  `https://api.nuget.org/v3/index.json`. See
  [NuGet.org in a GitHub workflow](#nuget-org-in-a-github-workflow).

Then grant the workflow an id-token and drop the token secret:

```yaml
permissions:
  contents: write
  id-token: write            # lets the job mint an OIDC token
steps:
  - uses: actions/checkout@v4
  - uses: actions/setup-node@v4           # npm: publish to the public registry
    with: { registry-url: https://registry.npmjs.org }
  - run: shiprig publish --yes
    env:
      GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
      # no NPM_TOKEN / CARGO_REGISTRY_TOKEN / NUGET_API_KEY needed
```

### NuGet.org in a GitHub workflow

The shortest setup needs no `.changeset/config.json` entry, no `NUGET_API_KEY`,
no `dotnet.auth` and no NuGet login step (`NuGet/login`): the job grants the
id-token write permission, and `NUGET_USER` comes from a secret holding the
policy creator's nuget.org username.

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

Only projects that pack are released: one whose effective `IsPackable` is
false (in the project or a `Directory.Build.props` it inherits), or a test
project referencing `Microsoft.NET.Test.Sdk` without setting it, is left out.
Check before the first real release with `shiprig publish-plan`, or
`shiprig publish --dry-run`, which prints the exact `dotnet nuget push` each
package would run.

## Packages a build generates

Some packages do not exist in the tree at all. rigsmith's own npm wrappers are
written at release time from the archives GoReleaser produced — 41 directories
under `npm/dist/`, each a `package.json` around one signed binary — and they are
gone again after a clean. Discovery walks the working tree for manifests, so it
finds none of them, and `shiprig publish` would publish nothing.

`publishDirs` names them, per ecosystem, as repo-relative globs:

```jsonc
// .changeset/config.json
{
  "node": {
    "publishDirs": ["npm/dist/*"],
    "oidc": "auto"
  }
}
```

Three things follow from what these directories are:

- **Published, never versioned.** The generator already stamped each manifest
  from the release it built. `shiprig version` does not see them, and the
  cascade never rewrites a build output to disagree with the binary inside it.
- **A glob matching nothing is not an error.** Before the build that writes
  them, empty is correct — a publish that ran too early should say it published
  nothing, not fail.
- **A name discovery already found wins.** A generated directory carrying the
  name of a real package in the tree is skipped, rather than racing a second
  upload of that name at the registry.

Each match must hold a manifest the ecosystem understands (`package.json` for
node). A directory without one is simply not a package — generators leave other
things beside their output, and a glob catches those too.

Trusted publishing applies per package, so every generated package needs its own
registration; see the `npm trust` loop above.

GitLab works too: configure an `id_tokens` entry with
`aud: npm:registry.npmjs.org` (npm) / the registry's audience and shiprig picks
up `NPM_ID_TOKEN`. To force a token instead of OIDC, set `<eco>.oidc: "off"`.

## npm provenance

Provenance is decided apart from how the publish authenticates, by
`node.provenance` in `.changeset/config.json`:

```jsonc
"node": { "provenance": "auto" }   // "auto" (default) | "always" | "off"
```

- **`auto`** attests whenever the run is in GitHub Actions with an id-token
  available (`id-token: write`, which sets `ACTIONS_ID_TOKEN_REQUEST_URL`) —
  with an `NPM_TOKEN` or `auth` ref as much as with OIDC. That matters for a
  new package: its first publish has to use a token, since a Trusted Publisher
  can only be registered for a package that exists. Without an id-token it
  publishes without the attestation.
- **`always`** attests or fails the publish, before anything is uploaded.
- **`off`** never attests.

Whenever shiprig doesn't attest — `off`, or `auto` with no id-token or a
package it skips — it passes `--provenance=false`, which overrides a
`provenance=true` in an `.npmrc` or `NPM_CONFIG_PROVENANCE`: npm would
otherwise try to attest anyway and fail the publish.

npm attests a package published with access `public`, or one the registry
already holds as public; it refuses a new or private one ("Can't generate
provenance for new or private package"). With any other access, shiprig asks
the registry first (`npm access get status`), as npm does: a public package is
attested, and otherwise `auto` skips the attestation and `always` fails.

The registry also refuses a provenance statement from a private (or internal)
GitHub repository, with HTTP 422 after the upload has started; npm doesn't
check beforehand. shiprig reads the repository's visibility from the workflow's
event payload (`GITHUB_EVENT_PATH`): from a non-public repository `auto` skips
the attestation and `always` fails before anything is uploaded.

The attestation needs a new enough npm on the runner: npm ≥ 9.5.0 with a token
or ambient auth, npm ≥ 11.5.1 when shiprig publishes through OIDC trusted
publishing. Auth itself never does, so under `auto` an older npm still
publishes (the result says the attestation was skipped); under `always` it
fails. npm reads the id-token itself; nothing else is configured.

## 1Password and other secret managers (local / non-OIDC)

When you publish from a laptop — or any context without a CI OIDC identity —
point shiprig at a secret instead of exporting a long-lived token. Three schemes:

```jsonc
// .changeset/config.json
{
  "node":   { "auth": "op://CI/npm/token" },        // 1Password secret reference (npm = the `node` block)
  "cargo":  { "auth": "env:CARGO_REGISTRY_TOKEN" }, // an environment variable
  "dotnet": { "auth": "cmd:op item get nuget --fields apikey" } // any command's stdout
}
```

- **`op://vault/item/field`** — resolved with `op read`. Works with both the
  1Password desktop app (biometric unlock) and a **service account**
  (`OP_SERVICE_ACCOUNT_TOKEN`, ideal for headless/CI-adjacent runs) — no config
  difference; whichever `op` is set up to use.
- **`env:NAME`** — reads an environment variable (e.g. from your shell or a
  `.env`).
- **`cmd:…`** — runs a shell command and takes its stdout as the secret. Use this
  for anything `op read` can't express, or for **2FA/OTP**:
  `cmd:op item get npm --otp`.

One-off override without editing config (npm only):
`shiprig publish --npm-auth op://CI/npm/token`.

### Check it before you publish

`shiprig init` preflights configured refs without resolving the secret (no
prompt, no value read) — so a missing `op` CLI or a signed-out session surfaces
early:

```
Publish auth (configured refs, never stored):
  ✓ npm     op://CI/npm/token — 1Password CLI signed in
  ⚠ NuGet   op://CI/nuget/key — 1Password: not signed in — run `op signin`
```

### Troubleshooting 1Password

shiprig maps the common `op` failures to actionable messages:

| Symptom | Message | Fix |
|---|---|---|
| `op` not on PATH | *1Password CLI `op` not found* | install the CLI, or use `env:`/`cmd:` |
| signed out | *not signed in to 1Password* | `op signin` locally, or set `OP_SERVICE_ACCOUNT_TOKEN` in CI |
| bad reference | *secret reference … not found* | check the `op://vault/item/field` path |

## Notes

- **No regressions:** with no `auth` and no OIDC context, each adapter uses its
  ambient credential exactly as before.
- **Custom/private registries:** OIDC is scoped to the public registries
  (registry.npmjs.org, crates.io, nuget.org). Private feeds use the secret-ref or
  ambient path.
- Arbitrary release steps (not just publish) can also pull from a secret manager
  via the pipeline's lazy `vars` (`{"command": ["op", …], "lazy": true}`), which
  are masked the same way.
