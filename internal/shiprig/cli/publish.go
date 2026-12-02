package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/rigsmith/rigsmith/core/auth"
	"github.com/rigsmith/rigsmith/core/config"
	"github.com/rigsmith/rigsmith/core/ecosystem/dotnet"
	"github.com/rigsmith/rigsmith/core/gitutil"
	"github.com/rigsmith/rigsmith/core/planner"
	"github.com/rigsmith/rigsmith/core/plugin"
	"github.com/rigsmith/rigsmith/core/prestate"
	"github.com/rigsmith/rigsmith/core/secrets"
	"github.com/rigsmith/rigsmith/internal/changerig/commands"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// newPublishCmd publishes each discovered package to its ecosystem's registry
// (idempotently — already-published versions are skipped), then creates and
// pushes a git tag per package. Go modules have no registry push; they are
// published purely by the tag (module/vX.Y.Z), which the module proxy serves.
type publishResult struct {
	pkg     plugin.Package
	resp    plugin.PublishResponse
	err     error
	skipped bool // not ours to publish: ignored, or no ecosystem
}

// report renders one package's outcome. Both the concurrent and sequential
// paths call it, so a dry run and the publish it previews cannot drift into
// different wordings.
func report(out io.Writer, r publishResult) {
	if r.skipped {
		return
	}
	switch {
	case r.resp.Published:
		fmt.Fprintf(out, "%s %s@%s  %s\n", commands.PatchStyle.Render("published"), r.pkg.Name, r.pkg.Version, commands.DimStyle.Render(r.resp.Message))
	case r.resp.Skipped:
		fmt.Fprintf(out, "%s %s@%s  %s\n", commands.DimStyle.Render("skipped  "), r.pkg.Name, r.pkg.Version, commands.DimStyle.Render(r.resp.Message))
	default:
		fmt.Fprintf(out, "%s %s@%s  %s\n", commands.DimStyle.Render("·        "), r.pkg.Name, r.pkg.Version, commands.DimStyle.Render(r.resp.Message))
	}
}

// pendingReleaseMessage says which packages have unreleased changesets and
// what to do about it.
func pendingReleaseMessage(pending []*planner.Module) string {
	names := make([]string, 0, len(pending))
	for _, m := range pending {
		names = append(names, m.Name)
	}
	return fmt.Sprintf("%d package(s) have unreleased changesets (%s), so the versions on disk are the last release's. "+
		"Run `shiprig version` and commit the bump first, or `shiprig release` to do it all; "+
		"pass --allow-pending to publish the versions on disk anyway",
		len(pending), strings.Join(names, ", "))
}

// dryRunProbeLimit bounds how many packages a dry run probes at once. Each
// probe is one registry round trip; the point is to stop waiting for them one
// at a time, not to open a connection per package at a registry that has its
// own opinion about that.
const dryRunProbeLimit = 8

// openPublishWorkspace opens the workspace publish runs in: a variable so a
// test can hand it one whose adapters record what they're asked instead of
// publishing.
var openPublishWorkspace = commands.Open

func newPublishCmd() *cobra.Command {
	var (
		dryRun     bool
		noGitTag   bool
		noPush     bool
		outputPath string
		access     string
		yes        bool
		npmAuth    string
		packDir    string
		distTag    string
		allowPend  bool
	)
	cmd := &cobra.Command{
		Use:   "publish",
		Short: "Publish packages to their registries and tag the release",
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := openPublishWorkspace()
			if err != nil {
				return err
			}
			// The event sink is resolved once, here, from the flag or the
			// process environment: canon never reads .env, so a
			// CHANGESETS_OUTPUT that only .env sets (loaded below) is not one.
			// It is opened before any registry is touched, and with
			// --no-git-tag too, as `changeset publish` does (see
			// tagEvents.ready). A dry run writes nothing, the file included.
			events := openTagEvents(outputPath)
			if events != nil && !dryRun {
				if err := events.ready(); err != nil {
					return err
				}
			}
			// Layer .env/.env.local under the ambient environment and export it
			// (skipped by --no-env) before anything resolves a credential: the
			// registry push reads its key from the process environment
			// (NUGET_API_KEY, `env:NAME` auth refs, the OIDC probe) and the
			// adapters spawn their package manager with an inherited one. Without
			// this, a key that lives only in .env is invisible here — while the
			// same publish run from `shiprig release` sees it — and the push goes
			// out with no credential.
			if _, err := applyReleaseEnv(ws.Root, noEnv); err != nil {
				return err
			}
			if note := customPublishNote(ws.Root, ws.ChangesetDir); note != "" {
				fmt.Fprintln(cmd.OutOrStdout(), commands.DimStyle.Render("note: "+note))
			}
			pkgs, ecoOf, err := ws.Discover(cmd.Context())
			if err != nil {
				return err
			}
			// Publish ships the versions already on disk; it never versions.
			// With changesets still waiting to bump them, those versions are
			// the LAST release's, so publishing now re-pushes it: a registry
			// skips the duplicate, the tag already exists, and the run reads
			// as a release that went out. Refuse before anything is touched.
			if !allowPend {
				pending, err := commands.PendingRelease(cmd.Context(), ws, pkgs)
				if err != nil {
					return err
				}
				if len(pending) > 0 {
					msg := pendingReleaseMessage(pending)
					if !dryRun {
						return errors.New(msg)
					}
					fmt.Fprintln(cmd.OutOrStdout(), commands.DimStyle.Render("warning: "+msg))
				}
			}
			// Packages a build generated rather than a person checked in — npm
			// binary wrappers built from release artifacts, say. Discovery walks
			// the tree and cannot see them; `publishDirs` names where they land.
			//
			// They stay OUT of `pkgs`, which is the workspace's own list and the
			// one the tagging phase below iterates. A git tag marks a commit as a
			// released version of something in this repository; a wrapper built
			// from an archive is not that, and tagging them would push 41 refs
			// like `@rigsmith/rig@1.19.0` on every release. Only the publish loop
			// sees them, via toPublish.
			known := make(map[string]bool, len(pkgs))
			for _, p := range pkgs {
				known[p.Name] = true
			}
			gen, err := generatedPackages(ws.Root, ws.Config, known)
			if err != nil {
				return err
			}
			for name, eco := range gen.Eco {
				ecoOf[name] = eco
			}
			// Said out loud rather than inferred from a short list: a publish
			// that shipped none of the generated packages otherwise looks
			// exactly like one that had none to ship.
			for _, note := range gen.Notes {
				fmt.Fprintln(cmd.OutOrStdout(), commands.DimStyle.Render(note))
			}
			toPublish := make([]plugin.Package, 0, len(pkgs)+len(gen.Packages))
			toPublish = append(toPublish, pkgs...)
			toPublish = append(toPublish, gen.Packages...)
			// The npm dist-tag, as `changeset publish` picks it. Settled
			// before any registry is touched.
			pre, err := prestate.Read(ws.ChangesetDir)
			if err != nil {
				return err
			}
			// Only npm has dist-tags, so the tag is only checked when an npm
			// package is going out: a Go- or .NET-only prerelease can be
			// tagged anything.
			npm := false
			for _, p := range toPublish {
				if ecoOf[p.Name] == "node" && !p.Private && !ws.Config.IsIgnored(p.Name) {
					npm = true
				}
			}
			// A --tag given explicitly counts even when it's empty: an empty
			// one mustn't slip past the pre-mode and pack refusals.
			tag, err := publishDistTag(distTag, cmd.Flags().Changed("tag"), packDir != "", pre, npm)
			if err != nil {
				return err
			}
			// forgeRelease "combined" needs the packages this publish tags to
			// share a version when its templates use one. Checked now, before
			// a registry is touched, rather than at the forge release after.
			if !noGitTag && ws.Stackspace == nil {
				if err := checkCombinedPublish(cmd.Context(), ws, pkgs, ecoOf, events != nil); err != nil {
					if !dryRun {
						cmd.SilenceUsage = true
						return err
					}
					fmt.Fprintln(cmd.OutOrStdout(), commands.DimStyle.Render("warning: "+err.Error()))
				}
			}
			// From a pack directory, exactly the files pack built go out, in
			// the plan's order, and nothing is built.
			packed := map[string]packedRelease{}
			if packDir != "" {
				releases, err := readPackDir(packDir, toPublish, ecoOf)
				if err != nil {
					return err
				}
				toPublish = toPublish[:0]
				for _, r := range releases {
					toPublish = append(toPublish, r.pkg)
					packed[r.pkg.Name] = r
				}
			}
			out := cmd.OutOrStdout()
			acc := access
			if acc == "" {
				acc = ws.Config.Access
			}

			// Confirm before the first real network side effect (registry
			// pushes, tag pushes) when a human is at the terminal. --yes and
			// non-TTY runs (CI) skip the gate; --dry-run never needs it.
			if !dryRun && !yes &&
				term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())) {
				n := 0
				for _, p := range toPublish {
					if !ws.Config.IsIgnored(p.Name) {
						n++
					}
				}
				if !(ttyPrompter{}).Confirm(fmt.Sprintf("Publish %d package(s) to their registries (and push tags)?", n)) {
					fmt.Fprintln(out, commands.DimStyle.Render("Publish cancelled."))
					return nil
				}
			}

			// Registry credentials are resolved just-in-time and redacted from any
			// surfaced output. Cache per ecosystem so a secret-manager command
			// (e.g. `op read`) runs at most once per run.
			redactor := auth.NewRedactor()
			authCache := map[string]*plugin.AuthCredential{}
			// Each secrets-manager credential is named once, by where it came
			// from — never by value.
			sourceNamed := map[string]bool{}

			// 1. Registry publish per package (ignored packages are never published).
			//
			// A real publish stays strictly sequential: each one is a side effect
			// on a registry, they are reported as they happen, and the first
			// failure stops the rest rather than racing more uploads out.
			//
			// A dry run is the opposite. Every adapter's dry-run path is
			// read-only by contract — no credential is even resolved — and its
			// cost is almost entirely waiting: the npm adapter asks the registry
			// whether each version already exists, which is what lets a dry run
			// say "already published" rather than "would publish". Serially that
			// is one round trip per package, and a repo whose release generates
			// 41 wrapper packages waited 29 seconds at 27% CPU to be told what it
			// would do. Probing concurrently keeps the answer and drops the wait.
			results := make([]publishResult, len(toPublish))
			var firstErr error

			// publishOne runs one package through its ecosystem. Credentials are
			// resolved only for real publishes, which is also what keeps the
			// concurrent path below safe: the auth cache is never touched there.
			publishOne := func(i int, p plugin.Package) {
				results[i] = publishResult{pkg: p}
				if ws.Config.IsIgnored(p.Name) {
					results[i].skipped = true
					return
				}
				eco, ok := ws.EcosystemFor(ecoOf[p.Name])
				if !ok {
					results[i].skipped = true
					return
				}
				ecoID := ecoOf[p.Name]
				var cred *plugin.AuthCredential
				var oidc bool
				if !dryRun {
					var credErr error
					cred, oidc, credErr = resolvePublishCreds(cmd.Context(), ws.Config, ecoID, npmAuth, authCache, redactor)
					if credErr != nil {
						results[i].err = fmt.Errorf("auth for %s: %s", p.Name, redactor.Redact(credErr.Error()))
						return
					}
					if src := managerCredentialSource(cmd.Context(), ws.Config, ecoID, npmAuth); src != "" && !sourceNamed[src] {
						sourceNamed[src] = true
						fmt.Fprintln(out, commands.DimStyle.Render("auth for "+ecoID+": "+src))
					}
				}
				user, userErr := oidcUser(ws.Config, ecoID, oidc)
				if userErr != nil {
					results[i].err = fmt.Errorf("auth for %s: %w", p.Name, userErr)
					return
				}
				// The workspace `access` describes the packages in the tree. A
				// generated wrapper carries its own: these are scoped npm
				// packages that must go out public, from a repo whose config
				// says "restricted".
				pkgAccess := acc
				if a, ok := gen.Access[p.Name]; ok && a != "" {
					pkgAccess = a
				}
				// Checked here rather than left to EcoConfig, which would read
				// a mistyped `provenance` (a boolean, say) as unset: auto.
				provenance, perr := ws.Config.EcoProvenance(ecoID)
				if perr != nil {
					results[i].err = fmt.Errorf("publish %s: %w", p.Name, perr)
					return
				}
				// A packed release carries the access and dist-tag its plan was
				// made with.
				pr, fromPack := packed[p.Name]
				if !fromPack {
					pr.tag = tag
				}
				if fromPack && pr.access != "" {
					pkgAccess = pr.access
				}
				resp, pubErr := eco.Publish(cmd.Context(), plugin.PublishRequest{
					RepoRoot:      ws.Root,
					Package:       p,
					PackageSource: packageSourceFor(ws.Config, ecoID),
					Access:        pkgAccess,
					DryRun:        dryRun,
					Auth:          cred,
					OIDC:          oidc,
					OIDCUser:      user,
					ArtifactPath:  pr.file,
					Tag:           pr.tag,
					Provenance:    provenance,
				})
				if pubErr != nil {
					// As in publish-plan: an adapter's error can carry a registry URL with credentials in it (npm
					// echoes --registry), and a resolved token.
					results[i].err = fmt.Errorf("publish %s: %s", p.Name, redactor.Redact(redactURLCredentials(pubErr.Error())))
					return
				}
				results[i].resp = resp
			}

			if dryRun {
				// Bounded, so a large workspace cannot open a connection per
				// package at a registry that would rather it did not.
				sem := make(chan struct{}, dryRunProbeLimit)
				var wg sync.WaitGroup
				for i, p := range toPublish {
					wg.Add(1)
					go func(i int, p plugin.Package) {
						defer wg.Done()
						sem <- struct{}{}
						defer func() { <-sem }()
						publishOne(i, p)
					}(i, p)
				}
				wg.Wait()
			} else {
				for i, p := range toPublish {
					publishOne(i, p)
					// A failed publish stops the run where it happened, rather
					// than pushing the rest out behind it.
					if results[i].err != nil {
						firstErr = results[i].err
						break
					}
					report(out, results[i])
				}
			}

			// A real publish reports each package as it happens. It is a series
			// of uploads over a slow link, and the operator watching it needs to
			// see the one that is taking a while, or where it stopped — buffering
			// until the end would hold every line behind the next package, and
			// lose them entirely if that one hangs.
			//
			// A dry run has nothing to watch: the probes finish out of order and
			// take seconds in total, so its lines are printed after the wait, in
			// workspace order. Both read the same in the end, which is the point
			// — a preview whose order differs from the publish is worse than a
			// slow one.
			if dryRun {
				for _, r := range results {
					if r.err != nil {
						return r.err
					}
					report(out, r)
				}
			} else if firstErr != nil {
				return firstErr
			}

			// 2. Tagging phase (this is what actually publishes Go modules).
			if noGitTag {
				return nil
			}
			// A stackspace's fused history is neither tagged nor pushed: the
			// registry push above is the whole publish there.
			if ws.Stackspace != nil {
				fmt.Fprintln(out, commands.DimStyle.Render("\nstackspace: a fused history is not tagged — registry push only"))
				return nil
			}
			// With tag events on, the caller owns the push (see tagEvents):
			// tags are created locally only, and the remote is consulted just
			// to skip a tag that is already there, as `changeset publish` does.
			remote := ""
			if !noPush && events == nil {
				remote = gitutil.DefaultRemote(cmd.Context(), ws.Root)
			}
			eventRemote := ""
			if events != nil {
				eventRemote = gitutil.DefaultRemote(cmd.Context(), ws.Root)
			}
			fmt.Fprintln(out)
			soloApp := singleApp(pkgs)
			// A git tag is one ref, but several packages can render the same one —
			// a `tagTemplate` like "v${version}" collapses every package in the repo
			// onto a single tag. Iterate distinct tags, not packages, or a 12-package
			// repo reports the one tag 12 times ("would tag v0.2.0" twelve over, or
			// one "tagged+pushed" then eleven "tag exists" as each iteration
			// re-reads the tag the previous one just created).
			// With tag events, a shared tag still reports each of its
			// packages (see tagEvents).
			done := map[string]bool{}
			var taggedNow []plugin.Package // packages whose tag this run creates at HEAD (or would)
			for _, g := range tagGroups(ws.Config, pkgs, ecoOf, soloApp) {
				p, tag := g.Packages[0], g.Tag
				done[tag] = true
				localExists := gitutil.TagExists(cmd.Context(), ws.Root, tag)
				if events != nil {
					if localExists || (eventRemote != "" && gitutil.RemoteTagExists(cmd.Context(), ws.Root, eventRemote, tag)) {
						fmt.Fprintf(out, "%s %s\n", commands.DimStyle.Render("tag exists"), tag)
						continue
					}
					if dryRun {
						fmt.Fprintf(out, "%s %s\n", commands.DimStyle.Render("would tag"), tag)
						continue
					}
					created, err := events.create(cmd.Context(), ws.Root, tag, g.names())
					if err != nil {
						return fmt.Errorf("tagging %s: %w", p.Name, err)
					}
					if !created {
						fmt.Fprintf(out, "%s %s\n", commands.DimStyle.Render("tag exists"), tag)
						continue
					}
					fmt.Fprintf(out, "%s %s %s\n", commands.PatchStyle.Render("tagged"), tag, commands.DimStyle.Render("(local; the caller pushes it)"))
					continue
				}
				// Without a remote, a local tag is the terminal state. With one, the
				// tag is only "done" once it's actually on the remote — a previous run
				// could have created the tag locally and then failed to push it.
				onRemote := remote == "" || gitutil.RemoteTagExists(cmd.Context(), ws.Root, remote, tag)
				if localExists && onRemote {
					fmt.Fprintf(out, "%s %s\n", commands.DimStyle.Render("tag exists"), tag)
					continue
				}
				// Only a tag made now is made at HEAD. One that exists locally
				// and only needs pushing may sit on an earlier commit; if it is
				// at HEAD, releasedAtHead already counts it.
				if !localExists {
					taggedNow = append(taggedNow, g.Packages...)
				}
				if dryRun {
					push := ""
					if remote != "" {
						push = commands.DimStyle.Render(" → push " + remote)
					}
					action := "would tag"
					if localExists {
						action = "would push" // recover a tag created but never pushed
					}
					fmt.Fprintf(out, "%s %s%s\n", commands.DimStyle.Render(action), tag, push)
					continue
				}
				if !localExists {
					if err := gitutil.CreateTag(cmd.Context(), ws.Root, tag, tag); err != nil {
						return fmt.Errorf("tagging %s: %w", p.Name, err)
					}
				}
				if remote != "" {
					if err := gitutil.PushTag(cmd.Context(), ws.Root, remote, tag); err != nil {
						return fmt.Errorf("pushing tag %s: %w", tag, err)
					}
					label := "tagged+pushed"
					if localExists {
						label = "pushed" // tag already existed locally from a prior run
					}
					fmt.Fprintf(out, "%s %s %s\n", commands.PatchStyle.Render(label), tag, commands.DimStyle.Render("→ "+remote))
				} else {
					fmt.Fprintf(out, "%s %s\n", commands.PatchStyle.Render("tagged"), tag)
				}
			}
			// forgeRelease "combined": its tag too, made and pushed like the
			// rest. With tag events the caller pushes only the tags reported,
			// and `shiprig forge-release` makes this one (see newTagCmd).
			if events == nil && notPerPackage(ws.Config) {
				atHead, err := releasedAtHead(cmd.Context(), ws, pkgs, ecoOf)
				if err != nil {
					return err
				}
				ctag, err := combinedReleaseTag(ws.Config, unionByName(taggedNow, atHead))
				if err != nil {
					return err
				}
				if ctag != "" && !done[ctag] {
					line, err := combinedTagEnsurer(cmd.Context(), ws.Root, remote)(ctag, dryRun)
					if err != nil {
						return fmt.Errorf("tagging %s: %w", ctag, err)
					}
					fmt.Fprintln(out, line)
				}
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.BoolVarP(&yes, "yes", "y", false, "skip the confirm prompt (CI / scripted runs)")
	f.BoolVarP(&dryRun, "dry-run", "n", false, "show what would be published/tagged without doing it")
	f.BoolVar(&noGitTag, "no-git-tag", false, "skip creating git tags")
	f.BoolVar(&noPush, "no-push", false, "create tags locally but do not push them")
	f.StringVarP(&outputPath, "output", "o", "", "append a git-tag event per tag created to this file (default $CHANGESETS_OUTPUT); tags are then created locally only, for the caller to push")
	f.StringVar(&access, "access", "", "npm access (public|restricted); defaults to config")
	f.StringVar(&npmAuth, "npm-auth", "", "npm auth secret ref (op://… | env:NAME | cmd:… | doppler:NAME); overrides node config")
	f.StringVar(&distTag, "tag", "", "the npm dist-tag to publish under (default: the prerelease tag in pre mode; not allowed in pre mode or with --from-pack-dir)")
	f.BoolVar(&allowPend, "allow-pending", false, "publish the versions on disk even though changesets are waiting to bump them (by default publish refuses until shiprig version has run)")
	f.StringVar(&packDir, "from-pack-dir", "", "publish the files `shiprig pack` built into this directory, building nothing (as `changeset publish --from-pack-dir`)")
	return cmd
}

// checkCombinedPublish fails when forgeRelease is invalid, when its combined
// tag already exists on another commit, or when a template uses ${version} and
// the packages the combined release will cover are on different versions: the
// ones this publish will tag at HEAD and the ones already tagged there, the
// same set the tagging phase renders the combined tag from.
//
// Which packages get tagged follows the tagging phase's own rule. With tag
// events (remoteSkips), a tag already on the remote is skipped. Otherwise only
// the local tag counts, so a tag that exists only on the remote is made again
// here at HEAD, with --no-push or without, and its package belongs to the set.
func checkCombinedPublish(ctx context.Context, ws *commands.Workspace, pkgs []plugin.Package, ecoOf map[string]string, remoteSkips bool) error {
	fr := ws.Config.ForgeRelease
	if err := fr.Validate(); err != nil {
		return err
	}
	if !fr.Combined() {
		return nil
	}
	remote := gitutil.DefaultRemote(ctx, ws.Root)
	solo := singleApp(pkgs)
	var pending []plugin.Package
	for _, p := range pkgs {
		if ws.Config.SkipsTag(p.Name) {
			continue
		}
		tag := gitutil.RenderTag(ws.Config.TagTemplate, ecoOf[p.Name], p.Dir, p.Name, p.Version, solo)
		if gitutil.TagExists(ctx, ws.Root, tag) || remoteSkips && remote != "" && gitutil.RemoteTagExists(ctx, ws.Root, remote, tag) {
			continue
		}
		pending = append(pending, p)
	}
	atHead, err := releasedAtHead(ctx, ws, pkgs, ecoOf)
	if err != nil {
		return err
	}
	ctag, err := combinedReleaseTag(ws.Config, unionByName(pending, atHead))
	if err != nil || ctag == "" {
		return err
	}
	// A combined tag already on another commit would fail the tagging phase
	// after the registries have the packages; a dry run of it says so now.
	_, _, err = ensureCombinedTag(ctx, ws.Root, remote, ctag, true)
	return err
}

// releaseRunEnv is set in the environment of every command `shiprig release`
// runs.
const releaseRunEnv = "SHIPRIG_RELEASE"

// customPublishNote says, when the release config gives the publish step an
// action of its own (`steps.publish.run` or `script`), that this command
// doesn't run it. `shiprig publish` is the built-in that action replaces: the
// publish step runs `shiprig publish --no-git-tag` unless told otherwise, and
// a custom action commonly calls it in turn, so running the action from here
// would run this command again, inside itself. Empty under `shiprig release`,
// which has already run the custom action (and may be running this command
// as part of it), and when there is no such action or no readable config.
func customPublishNote(root, changesetDir string) string {
	if os.Getenv(releaseRunEnv) != "" {
		return ""
	}
	cfg, err := resolveReleaseConfig(root, changesetDir)
	if err != nil || cfg == nil {
		return ""
	}
	sc := cfg.Steps["publish"]
	if sc == nil || (sc.Run == nil && sc.Script == nil) {
		return ""
	}
	return "the release config sets its own publish action (steps.publish), which `shiprig release` runs in place of this command; " +
		"`shiprig publish` is the built-in it replaces and doesn't run it. Use `shiprig release --only publish` to run it"
}

// resolvePublishCreds decides how an ecosystem's publish authenticates:
//
//   - An explicit secret ref (the `auth` config block, or --npm-auth for node)
//     wins — resolve it to a credential, cached so a secret-manager command runs
//     at most once per run.
//   - Otherwise, for an ecosystem that supports OIDC trusted publishing, when it
//     is not turned off and a CI OIDC context is present, signal OIDC — the
//     adapter mints and exchanges the token itself.
//   - Otherwise return nothing: the adapter uses its ambient credential
//     (~/.npmrc / NPM_TOKEN), i.e. pre-auth-seam behaviour.
func resolvePublishCreds(ctx context.Context, cfg *config.Config, eco, npmAuthOverride string, cache map[string]*plugin.AuthCredential, redactor auth.Masker) (*plugin.AuthCredential, bool, error) {
	ref := cfg.EcoConfig(eco).Auth
	if eco == "node" && npmAuthOverride != "" {
		ref = npmAuthOverride
	}
	if ref != "" {
		if cached, ok := cache[ref]; ok {
			return cached, false, nil
		}
		cred, err := auth.Resolve(ctx, auth.Request{Ref: ref, Masker: redactor})
		if err != nil {
			return nil, false, err
		}
		var ac *plugin.AuthCredential
		if cred.Resolved() {
			ac = &plugin.AuthCredential{
				Token:      cred.Token,
				Method:     string(cred.Method),
				Provenance: cred.Provenance,
			}
		}
		cache[ref] = ac
		return ac, false, nil
	}

	if ecoSupportsOIDC(eco) &&
		!strings.EqualFold(cfg.EcoConfig(eco).OIDC, "off") &&
		auth.HasOIDCContext() {
		return nil, true, nil
	}
	return nil, false, nil
}

// managerCredentialSource names where an ecosystem's doppler:NAME auth ref
// reads from, or "" when its auth is not a secrets-manager ref.
func managerCredentialSource(ctx context.Context, cfg *config.Config, eco, npmAuthOverride string) string {
	ref := cfg.EcoConfig(eco).Auth
	if eco == "node" && npmAuthOverride != "" {
		ref = npmAuthOverride
	}
	_, name, ok := secrets.ParseRef(ref)
	r := secrets.ReaderFrom(ctx)
	if !ok || r == nil {
		return ""
	}
	return r.Describe(name)
}

// oidcUser is the account an ecosystem's OIDC exchange is keyed to; `user` may
// name the environment variable holding it. One that can't be resolved fails
// only an OIDC publish whose exchange needs a user — NuGet's — and is sent as
// empty everywhere else: npm and crates.io never read it, and a key-based
// publish has no exchange.
func oidcUser(cfg *config.Config, eco string, oidc bool) (string, error) {
	user, err := cfg.EcoUser(eco)
	if err != nil && oidc && ecoOIDCNeedsUser(eco) {
		return "", err
	}
	return user, nil
}

// ecoOIDCNeedsUser reports whether an ecosystem's OIDC exchange is keyed to a
// registry account. NuGet's is; npm's and crates.io's are not.
func ecoOIDCNeedsUser(eco string) bool {
	return eco == "dotnet"
}

// ecoSupportsOIDC reports whether an ecosystem can publish via OIDC trusted
// publishing. npm, crates.io, and NuGet today.
func ecoSupportsOIDC(eco string) bool {
	return eco == "node" || eco == "cargo" || eco == "dotnet"
}

// packageSourceFor resolves the publish feed for a package's ecosystem: the
// per-ecosystem `packageSource` config block wins, falling back to the built-in
// default. The adapters fall back to their own defaults on "".
func packageSourceFor(cfg *config.Config, eco string) string {
	if src := cfg.EcoConfig(eco).PackageSource; src != "" {
		return src
	}
	return ecosystemSource(eco)
}

// ecosystemSource returns the default package source per ecosystem when config
// doesn't specify one. The adapters fall back to their own defaults on "".
func ecosystemSource(eco string) string {
	switch eco {
	case "dotnet":
		return dotnet.DefaultSource
	default:
		return ""
	}
}

// publishDistTag picks the npm dist-tag a publish goes out under, as
// `changeset publish` does. --tag names it, except in pre mode, where the
// prerelease tag is the only one allowed, and from a pack directory, whose
// plan carries each release's own. In pre mode it's the prerelease tag. Empty
// otherwise, which leaves npm's default (latest). Without this, a prerelease
// version went out as latest.
//
// supplied says --tag was given, even as an empty string. npm says whether an
// npm package is being published: only npm has
// dist-tags, so without one the tag isn't checked against npm's rules.
func publishDistTag(flag string, supplied, fromPackDir bool, pre *prestate.PreState, npm bool) (string, error) {
	inPre := pre != nil && pre.Mode == prestate.ModePre
	switch {
	case supplied && fromPackDir:
		return "", errors.New("--tag can't be used with --from-pack-dir: the pack plan carries each release's dist-tag")
	case supplied && inPre:
		return "", errors.New("--tag can't be used in pre mode: prereleases go out under the prerelease tag (run `pre exit` to publish under another)")
	case supplied:
		if err := checkDistTag(flag); npm && err != nil {
			return "", fmt.Errorf("--tag %q: %w", flag, err)
		}
		return flag, nil
	case fromPackDir:
		return "", nil
	case inPre:
		if strings.TrimSpace(pre.Tag) == "" {
			return "", errors.New(".changeset/pre.json is in pre mode with no tag: set its tag")
		}
		if err := checkDistTag(pre.Tag); npm && err != nil {
			return "", fmt.Errorf(".changeset/pre.json's tag %q: %w", pre.Tag, err)
		}
		return pre.Tag, nil
	}
	return "", nil
}

// distTagChars is what a dist-tag is made of, as npm has it: characters
// encodeURIComponent leaves alone (letters, digits and - _ . ! ~ * ' ( )),
// so no whitespace and nothing a URL would need to escape.
var distTagChars = regexp.MustCompile(`^[A-Za-z0-9\-_.!~*'()]+$`)

// checkDistTag refuses a tag npm would refuse, before anything is published:
// npm checks it per package, so a bad one would fail partway through a
// release. Beyond the characters, npm refuses a tag that reads as a version
// or range ("1", "v2", "1.x"), since `npm install pkg@<tag>` couldn't tell
// the two apart.
func checkDistTag(tag string) error {
	if !distTagChars.MatchString(tag) {
		return errors.New("a dist-tag is letters, digits and - _ . ! ~ * ' ( ) (what a URL doesn't need to escape)")
	}
	if looksLikeVersion.MatchString(tag) {
		return errors.New("npm refuses a dist-tag that reads as a version or range")
	}
	return nil
}

// looksLikeVersion matches what npm's semver would read as a version or
// range, among tags distTagChars allows: an optional ~ (the only range
// operator a URL leaves alone), an optional v, then a number or wildcard and
// more of either, and any suffix, with or without a separator, since npm's
// loose parsing takes "1.2.3beta" as a version ("1", "v2", "1.x", "~1.2",
// "*", "1.2.3-rc.1", "1.2.3beta").
var looksLikeVersion = regexp.MustCompile(`^~?[vV]?(\d+|[xX*])(\.(\d+|[xX*]))*[-+]?[0-9A-Za-z.+-]*$`)
