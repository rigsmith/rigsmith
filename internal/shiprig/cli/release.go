package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/rigsmith/rigsmith/core/brand"
	"github.com/rigsmith/rigsmith/core/cfgfind"
	"github.com/rigsmith/rigsmith/core/config"
	"github.com/rigsmith/rigsmith/core/envstack"
	"github.com/rigsmith/rigsmith/core/gitexec"
	"github.com/rigsmith/rigsmith/core/gitutil"
	"github.com/rigsmith/rigsmith/core/plugin"
	"github.com/rigsmith/rigsmith/core/secrets"
	"github.com/rigsmith/rigsmith/core/shellrun"
	"github.com/rigsmith/rigsmith/core/sign"
	"github.com/rigsmith/rigsmith/internal/changerig/commands"
	"github.com/rigsmith/rigsmith/internal/shiprig/forge"
	"github.com/rigsmith/rigsmith/internal/shiprig/pipeline"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// newReleaseCmd builds the `release` command: a configurable step pipeline
// (.changeset/release.jsonc) around the built-in version/commit/build/publish/
// push/release steps, with hooks, captured variables, confirm gates, and
// secret masking. The `build` step produces each package's distributable
// artifacts (the ecosystem Artifacts method) into dist/ before publish; the
// release step attaches the Attach:true ones. Ported from net-changesets.
func newReleaseCmd() *cobra.Command {
	var (
		dryRun     bool
		dryBuild   bool
		local      bool
		rehearse   bool
		only, skip []string
		channels   []string
		from, to   string
		configPath string
		yes        bool
		gitOnly    bool
		ui, noUI   bool
		force      bool
		unsigned   bool
	)
	cmd := &cobra.Command{
		Use:   "release",
		Short: "Run the release pipeline (version → commit → build → publish → tag → push → release)",
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := commands.Open()
			if err != nil {
				return err
			}

			var cfg *pipeline.Config
			if configPath != "" {
				cfg, err = pipeline.LoadConfig(configPath)
			} else {
				cfg, err = resolveReleaseConfig(ws.Root, ws.ChangesetDir)
			}
			if err != nil {
				return err
			}
			// Marks the steps' commands as run by the pipeline, so a
			// `shiprig publish` among them knows it is the publish step's
			// action, or what a custom one calls, and needn't say that a
			// custom one exists.
			_ = os.Setenv(releaseRunEnv, "1")
			// The Go binaries are their own changeset engine — default the
			// built-in version/publish steps to shiprig itself, not the Node CLI.
			if cfg.Tool == "" {
				cfg.Tool = "shiprig"
			}
			if ws.Stackspace != nil {
				if err := requireStackAwareTool(cfg); err != nil {
					return err
				}
			}

			// Ecosystem targeting (steps with an "ecosystems" filter) needs to know
			// which ecosystems this release touches and which ids are valid. Only
			// pay for discovery when a step actually opts in; otherwise leave both
			// sets nil so filtering and validation are no-ops.
			var presentEcos, knownEcos []string
			if configUsesEcosystems(cfg) {
				knownEcos = registryEcosystemIDs(ws)
				_, ecoOf, derr := ws.Discover(cmd.Context())
				if derr != nil {
					return derr
				}
				presentEcos = distinctEcosystems(ecoOf)
			}

			steps, err := pipeline.Resolve(cfg, pipeline.ResolveOptions{
				Only: only, Skip: skip, From: from, To: to, DryBuild: dryBuild, Local: local, Rehearse: rehearse,
				Ecosystems: presentEcos, KnownEcosystems: knownEcos,
				// A stackspace is a fused history: its members' manifests are not
				// stamped (the version step knows), and nothing about it is
				// tagged, pushed or released — those steps are skipped in the plan.
				FusedHistory:     ws.Stackspace != nil,
				NothingToVersion: nothingToVersion(cmd.Context(), ws),
			})
			if err != nil {
				return err
			}

			// Resume guard (#420). A rehearsal (--local, --rehearse, --dry-build)
			// neither reads nor records it: its success says nothing about what
			// shipped.
			statePath := ""
			if !dryBuild && !local && !rehearse {
				statePath = resumeStatePath(cmd.Context(), ws.Root)
			}
			if from != "" {
				if skipped := skippedByFrom(steps); len(skipped) > 0 {
					fmt.Fprintf(cmd.OutOrStdout(), "--from %s skips: %s\n", from, strings.Join(skipped, ", "))
				}
				if st := readResumeState(statePath); st != nil {
					if unrun := neverRan(steps, st, from); len(unrun) > 0 {
						guard := resumeGuardError(cfg.Tool, from, st.Next, unrun)
						switch {
						case dryRun:
							fmt.Fprintln(cmd.OutOrStdout(), "warning: a real run would refuse: "+guard.Error())
						case !force:
							cmd.SilenceUsage = true
							return guard
						default:
							fmt.Fprintf(cmd.OutOrStdout(), "--force: skipping %s, which the last release never ran\n", strings.Join(unrun, ", "))
						}
					}
				}
			}
			record := func(ran []pipeline.ResolvedStep, ok bool, p *pipeline.Pipeline) {
				if dryRun || p == nil {
					return
				}
				narrowed := len(only) > 0 || len(skip) > 0
				if err := recordResumeState(statePath, ran, ok, p.StoppedAt(), to, narrowed); err != nil {
					fmt.Fprintln(cmd.ErrOrStderr(), "warning: could not record the release's progress: "+err.Error())
				}
			}

			if dryBuild {
				// A dry-build only builds — no registry/forge side effects. Drop the
				// global hooks and captured vars so it can't trigger them (e.g. an OTP
				// prompt), and require an enabled build step so it actually does work.
				cfg.Hooks = nil
				cfg.Vars = nil
				if !hasEnabledStep(steps, "build") {
					return fmt.Errorf("nothing to dry-build: no enabled 'build' step in the release order")
				}
			}

			outRedirected := !term.IsTerminal(int(os.Stdout.Fd()))
			inRedirected := !term.IsTerminal(int(os.Stdin.Fd()))
			mode := pipeline.ResolveUIMode(ui, noUI, yes, outRedirected, inRedirected)

			masker := pipeline.NewSecretMasker()

			// The layered .env/.env.local < ambient environment (skipped by
			// --no-env) so release commands, captured variables, ${env.NAME}
			// interpolation, and forge releases all see tokens declared in a local
			// .env without exporting them.
			releaseEnv, err := loadReleaseEnv(ws.Root, noEnv)
			if err != nil {
				return err
			}
			runnerEnv := envstack.Environ(releaseEnv)

			// release native handler: forge releases (per package, or one combined). Output is
			// routed through the active reporter (so the live dashboard captures it
			// instead of writing raw to the terminal).
			fsel := forge.Selection{Forge: stepForge(cfg), URL: stepForgeURL(cfg)}
			if gitOnly {
				fsel.Forge = "none"
			}
			// A combined forge release whose tag or name needs one shared
			// version is checked now, before the pipeline publishes anything.
			if err := checkCombinedRelease(cmd.Context(), ws, steps); err != nil {
				cmd.SilenceUsage = true
				return err
			}
			// built is shared between the `build` and `release` handlers in a
			// single run: build produces dist/ and records each package's artifacts;
			// the forge step attaches the Attach:true ones to the release.
			built := map[string][]plugin.Artifact{}
			distDir := filepath.Join(ws.Root, "dist")

			// Shell strings run through the in-process portable shell by default
			// (cross-platform); "shell": "system" opts into the OS shell. argv
			// commands are unaffected either way. cfg.Shell was validated by
			// LoadConfig, so the error here cannot fire.
			shellMode, _ := pipeline.ShellMode(cfg.Shell)
			releaseRunner := shellrun.NewPortableRunner(runnerEnv)
			if shellMode == pipeline.ShellSystem {
				releaseRunner = shellrun.NewExecRunner(runnerEnv)
			}

			newPipeline := func(reporter pipeline.Reporter, prompter pipeline.Prompter) *pipeline.Pipeline {
				out := func(lines ...string) { reporter.CommandOutput(lines) }

				buildHandler := func() bool {
					pkgs, ecoOf, err := ws.Discover(cmd.Context())
					if err != nil {
						out("discover: " + err.Error())
						return false
					}
					for k := range built {
						delete(built, k) // fresh each run
					}
					for _, pkg := range pkgs {
						eco, ok := ws.Registry.Get(ecoOf[pkg.Name])
						if !ok {
							continue
						}
						// Resolve optional build-time signing secrets for this ecosystem
						// (off unless a `signing` block enables it); masked and passed to
						// the build so the tool self-signs (macOS CSC_*/APPLE_*). Windows
						// artifacts are signed later by the `sign` step.
						env, ok := resolveSigningEnv(cmd.Context(), ws.Config, ecoOf[pkg.Name], masker, unsigned, dryBuild, "build "+pkg.Name, out)
						if !ok {
							return false
						}
						// A --dry-build snapshot, and an --unsigned build, are unsigned:
						// the Electron and Tauri adapters would sign with whatever they
						// are handed, from the creds or from the build's environment.
						var signing *plugin.SigningCreds
						buildEnv := runnerEnv
						if dryBuild || unsigned {
							buildEnv = withoutSigningVars(runnerEnv, ws.Config, ecoOf[pkg.Name])
						} else if len(env) > 0 {
							signing = &plugin.SigningCreds{Env: env}
						}
						resp, err := eco.Artifacts(cmd.Context(), plugin.ArtifactsRequest{
							RepoRoot: ws.Root, Package: pkg, OutputDir: distDir, Snapshot: dryBuild,
							Unsigned: unsigned, Channels: channels, Env: buildEnv, Signing: signing,
						})
						if err != nil {
							out("build " + pkg.Name + ": " + err.Error())
							return false
						}
						if resp.Built {
							built[pkg.Name] = resp.Artifacts
						}
						if resp.Message != "" {
							out("build " + pkg.Name + ": " + resp.Message)
						}
					}
					return true
				}

				// signHandler is the post-build `sign` step: it applies each ecosystem's
				// configured signers (signing.signers) to that package's built artifacts,
				// matched by extension — e.g. Windows .exe/.msi via Azure Trusted Signing,
				// macOS .dmg/.app via an rcodesign/codesign command. Signed in place, so
				// the later `release` step attaches the signed files. Build-time signing
				// (the macOS CSC_*/APPLE_* path electron-builder/Tauri do via signing.env)
				// is separate. A no-op unless an ecosystem sets signing.signers; in
				// --dry-build it previews the signer commands without contacting any
				// signing service.
				signHandler := func() bool {
					_, ecoOf, err := ws.Discover(cmd.Context())
					if err != nil {
						out("discover: " + err.Error())
						return false
					}
					signedAny := false
					configured := false
					for name, arts := range built {
						sc := ws.Config.EcoConfig(ecoOf[name]).Signing
						if sc == nil || !sc.Enabled || len(sc.Signers) == 0 {
							continue
						}
						configured = true
						if unsigned {
							out("sign " + name + ": skipped (--unsigned)")
							continue
						}
						env, ok := resolveSigningEnv(cmd.Context(), ws.Config, ecoOf[name], masker, unsigned, dryBuild, "sign "+name, out)
						if !ok {
							return false
						}
						files, output, serr := sign.Apply(cmd.Context(), arts, sc.Signers, env, runnerEnv, dryBuild)
						for _, line := range strings.Split(strings.TrimRight(output, "\n"), "\n") {
							if line != "" {
								out("sign " + name + ": " + line)
							}
						}
						if serr != nil {
							out("sign " + name + ": " + serr.Error())
							return false
						}
						if len(files) > 0 {
							signedAny = true
							out(fmt.Sprintf("sign %s: signed %d artifact(s)", name, len(files)))
						}
					}
					if !signedAny && !unsigned {
						if configured {
							out("sign: signers configured but no matching artifacts")
						} else {
							out("sign: no signers configured (skipping; macOS build-time signing uses signing.env)")
						}
					}
					return true
				}

				releaseHandler := func() bool {
					pkgs, ecoOf, err := ws.Discover(cmd.Context())
					if err != nil {
						out("discover: " + err.Error())
						return false
					}
					var ok bool
					var msg string
					if ws.Config.ForgeRelease.Combined() {
						// One release for what the release commit released: the
						// packages the tag step tagged at HEAD.
						atHead, err := releasedAtHead(cmd.Context(), ws, pkgs, ecoOf)
						if err != nil {
							out("release: " + err.Error())
							return false
						}
						_, ok, msg = forge.Make(forge.Request{
							Packages: pkgs, Released: atHead, EcoOf: ecoOf,
							Attach: attachPaths(built), Config: ws.Config, Selection: fsel, RepoRoot: ws.Root,
							Run: execForgeRunner(cmd, runnerEnv), Report: out,
							EnsureTag: combinedTagEnsurer(cmd.Context(), ws.Root, gitutil.DefaultRemote(cmd.Context(), ws.Root)),
						})
					} else {
						ok, msg = forge.Run(pkgs, ecoOf, attachPaths(built), ws.Config, fsel, ws.Root, execForgeRunner(cmd, runnerEnv), out)
					}
					if msg != "" {
						out(msg)
					}
					return ok
				}

				issuesHandler := func() bool {
					ic := ws.Config.Issues
					if !ic.Enabled {
						out("issues: disabled (set issues.enabled to comment on / close resolved issues)")
						return true
					}
					pkgs, ecoOf, err := ws.Discover(cmd.Context())
					if err != nil {
						out("discover: " + err.Error())
						return false
					}
					// Label the release (fills the comment's {{version}} and the
					// dedupe marker) with the tags actually released.
					tags := make([]string, 0, len(pkgs))
					tagTemplate := ""
					var skipsTag func(string) bool
					if ws.Config != nil {
						tagTemplate = ws.Config.TagTemplate
						skipsTag = ws.Config.SkipsTag
					}
					solo := singleApp(pkgs)
					for _, p := range pkgs {
						if skipsTag != nil && skipsTag(p.Name) {
							continue
						}
						tags = append(tags, gitutil.RenderTag(tagTemplate, ecoOf[p.Name], p.Dir, p.Name, p.Version, solo))
					}
					sort.Strings(tags)
					messages, err := releasedCommitMessages(cmd, ws.Root)
					if err != nil {
						out("issues: " + err.Error())
						return false
					}
					ok, msg := forge.RunIssues(messages, fsel,
						forge.IssuesConfig{Comment: ic.Comment, Close: ic.Close},
						strings.Join(tags, ", "), ws.Root, execForgeRunner(cmd, runnerEnv), out)
					if msg != "" {
						out(msg)
					}
					return ok
				}

				relctx := &hostReleaseContext{
					discover:      func() ([]plugin.Package, map[string]string, error) { return ws.Discover(cmd.Context()) },
					nextVersions:  func() (map[string]string, error) { return plannedVersions(cmd.Context(), ws) },
					repoRoot:      ws.Root,
					forgeSel:      fsel,
					forgeRun:      execForgeRunner(cmd, runnerEnv),
					issueMessages: func() ([]string, error) { return releasedCommitMessages(cmd, ws.Root) },
					urlCache:      map[string]string{},
				}
				if ws.Config != nil {
					relctx.isIgnored = ws.Config.IsIgnored
					relctx.skipsTag = ws.Config.SkipsTag
					relctx.tagTemplate = ws.Config.TagTemplate
				}

				return pipeline.New(releaseRunner, reporter, masker, prompter, ws.Root,
					releaseEnv, map[string]pipeline.NativeHandler{"build": buildHandler, "sign": signHandler, "release": releaseHandler, "issues": issuesHandler},
					relctx).WithContext(cmd.Context())
			}

			fail := func() error {
				cmd.SilenceUsage = true
				cmd.SilenceErrors = true // the reporter already told the story
				return errors.New("release failed")
			}

			// Full TUI flow (interactive, rich, real run): the plan editor lets the
			// user toggle steps, then the live dashboard drives the run with inline
			// confirm gates. A dry-build only builds (nothing to gate), so it takes
			// the straight sequential path like --dry-run.
			if mode.Interactive && mode.Rich && !dryRun && !dryBuild {
				// Desktop apps build a matrix of target channels; offer them in the
				// editor alongside the steps so a release can be narrowed to one
				// installer without re-running with --channels.
				sel := channelSelection{all: buildableChannels(cmd.Context(), ws, hasEnabledStep(steps, "build")), picked: channels}
				chosen, pickedChannels, proceed := interactiveChooser{
					in: cmd.InOrStdin(), out: cmd.OutOrStdout(), masker: masker,
				}.ChooseWithChannels(steps, sel)
				if !proceed {
					fmt.Fprintln(cmd.OutOrStdout(), "Release cancelled.")
					return nil
				}
				if len(sel.all) > 0 {
					// buildHandler reads `channels` when the build step runs, so the
					// editor's picks apply to this run (empty = every channel).
					channels = pickedChannels
				}
				var ran *pipeline.Pipeline
				capture := func(r pipeline.Reporter, pr pipeline.Prompter) *pipeline.Pipeline {
					ran = newPipeline(r, pr)
					return ran
				}
				ok, err := runDashboard(chosen, cfg, cfg.Tool,
					cmd.InOrStdin(), cmd.OutOrStdout(), masker, capture)
				if err != nil {
					return err
				}
				record(chosen, ok, ran)
				if !ok {
					return fail()
				}
				return nil
			}

			// Sequential path (CI, --yes, piped, --no-ui, or --dry-run).
			var reporter pipeline.Reporter
			if mode.Rich {
				reporter = newRichReporter(cmd.OutOrStdout(), masker, cfg.Tool)
			} else {
				reporter = pipeline.NewPlainReporter(cmd.OutOrStdout(), masker, cfg.Tool)
			}
			var prompter pipeline.Prompter
			if mode.Interactive {
				prompter = ttyPrompter{}
			} else {
				// Non-interactive: --yes approves gates; otherwise a gate safely
				// stops the release rather than guessing.
				prompter = pipeline.FixedPrompter{Answer: yes}
			}
			pl := newPipeline(reporter, prompter)
			ok := pl.Run(steps, cfg, dryRun)
			record(steps, ok, pl)
			if !ok {
				return fail()
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.BoolVarP(&dryRun, "dry-run", "n", false, "preview the interpolated plan; only commands marked \"dryRun\" execute")
	f.BoolVar(&dryBuild, "dry-build", false, "build the release's artifacts locally (snapshot) and publish nothing — runs only the build step")
	f.BoolVar(&local, "local", false, "run the full release locally, skipping every network step (publish, push, release, issues) — nothing leaves the machine")
	f.BoolVar(&rehearse, "rehearse", false, "like --local, and also skip the git commit and tag — a full dry run that touches neither git history nor the network")
	f.StringSliceVar(&only, "only", nil, "run only these steps (comma-separated)")
	f.StringSliceVar(&skip, "skip", nil, "skip these steps (comma-separated)")
	f.StringSliceVar(&channels, "channels", nil, "build only these target channels, e.g. osx-arm64 (comma-separated; Velopack apps)")
	f.StringVar(&from, "from", "", "start at this step (resume point)")
	f.StringVar(&to, "to", "", "stop after this step")
	f.BoolVarP(&force, "force", "f", false, "with --from, skip steps the last (unfinished) release never ran")
	f.StringVar(&configPath, "config", "", "release config file (default: auto-detected, e.g. .changeset/release.jsonc)")
	f.BoolVarP(&yes, "yes", "y", false, "approve all confirm gates (non-interactive)")
	f.BoolVar(&gitOnly, "git-only", false, "skip forge (GitHub) releases; tags only")
	f.BoolVar(&unsigned, "unsigned", false, "build without signing on purpose, even where signing is configured (no signing secrets are read)")
	f.BoolVar(&ui, "ui", false, "force the rich reporter even when piped")
	f.BoolVar(&noUI, "no-ui", false, "force the plain reporter")
	// --dry-build, --dry-run, and the step-selection flags are three distinct
	// modes that don't compose: dry-run is plan-only, dry-build forces a build-only
	// plan, and --only/--skip/--from/--to hand-pick steps. Keep them exclusive so a
	// combination can't produce a confusing or no-op run.
	for _, mutex := range []string{"dry-run", "only", "skip", "from", "to"} {
		cmd.MarkFlagsMutuallyExclusive("dry-build", mutex)
	}
	// --local and --rehearse are real runs, so neither can combine with the
	// plan-only --dry-run or the build-only --dry-build. They deliberately *do*
	// compose with --only/--skip/--from/--to so a local rehearsal can be narrowed
	// or resumed.
	for _, mode := range []string{"local", "rehearse"} {
		cmd.MarkFlagsMutuallyExclusive(mode, "dry-run")
		cmd.MarkFlagsMutuallyExclusive(mode, "dry-build")
	}
	return cmd
}

// resolveReleaseConfig finds the release config across its allowed locations —
// .changeset/{release,shiprig}.{jsonc,json}, ./{release,shiprig}.{jsonc,json},
// a "shiprig"/"release" key in .rig.json, or the top level of SHIPRIG_CONFIG
// (SHIPRIG_CONFIG_DEFAULT filling in when there is none) — using the empty (defaults) config
// when none exists and erroring when more than one does (cfgfind never guesses).
func resolveReleaseConfig(root, changesetDir string) (*pipeline.Config, error) {
	src, err := cfgfind.Find(releaseConfigSpec(root, changesetDir))
	if err != nil {
		return nil, err
	}
	if src == nil {
		return &pipeline.Config{}, nil
	}
	return pipeline.ParseConfig(src.Data, src.BaseDir, src.Origin)
}

// releaseConfigHooks lets the shared `config` commands find and check the
// release config: `config path --json` parses what it reports.
var releaseConfigHooks = &commands.ReleaseConfig{
	Spec: releaseConfigSpec,
	Parse: func(src *cfgfind.Source) error {
		_, err := pipeline.ParseConfig(src.Data, src.BaseDir, src.Origin)
		return err
	},
}

// releaseConfigSpec is the cfgfind spec for the release/pipeline config, shared
// with doctor's config-layout check so both speak the same set of locations.
func releaseConfigSpec(root, changesetDir string) cfgfind.Spec {
	return cfgfind.Spec{
		Label: "release config",
		Probe: []cfgfind.DirNames{
			{Dir: changesetDir, Names: []string{"release", "shiprig"}},
			{Dir: root, Names: []string{"release", "shiprig"}},
		},
		// Or as a `release` key inside the changeset config file, so one
		// config.json can carry both configs (changeset at top level, pipeline
		// nested) — the mirror of the changeset resolver reading a `changeset`
		// key from the shiprig file.
		Keyed: []cfgfind.KeyedProbe{
			{Dir: changesetDir, Names: []string{"config", "changerig"}, Keys: []string{"release"}},
			{Dir: root, Names: []string{"changerig"}, Keys: []string{"release"}},
		},
		RigPath: filepath.Join(root, ".rig.json"),
		RigKeys: []string{"shiprig", "release"},
		// Or the top level of an environment variable in the shiprig.jsonc
		// shape, when it has a key besides `changeset` (the changeset half).
		Env:        []cfgfind.EnvProbe{{Var: config.EnvConfig, Except: []string{"changeset"}, BaseDir: root}},
		DefaultEnv: []cfgfind.EnvProbe{{Var: config.EnvConfigDefault, Except: []string{"changeset"}, BaseDir: root}},
		FlagHint:   "--config",
	}
}

// configUsesEcosystems reports whether any step opts into ecosystem targeting,
// so the release path only pays for discovery when it must.
func configUsesEcosystems(cfg *pipeline.Config) bool {
	for _, sc := range cfg.Steps {
		if sc != nil && len(sc.Ecosystems) > 0 {
			return true
		}
	}
	return false
}

// registryEcosystemIDs lists the valid ecosystem ids, for validating a step's
// `ecosystems` against typos.
func registryEcosystemIDs(ws *commands.Workspace) []string {
	all := ws.Registry.All()
	ids := make([]string, 0, len(all))
	for _, eco := range all {
		ids = append(ids, eco.Info().ID)
	}
	return ids
}

// distinctEcosystems returns the sorted distinct ecosystem ids present in the
// release. The result is non-nil even when empty, so ecosystem filtering stays
// active (every targeted step is skipped) for a release that touches nothing.
func distinctEcosystems(ecoOf map[string]string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, id := range ecoOf {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// checkCombinedRelease fails a release whose forgeRelease config is invalid,
// or whose combined release needs one shared version that the packages it
// will cover don't have. Only when the plan runs the forge `release` step.
//
// The set checked is the one the forge step will find tagged at HEAD, as this
// plan will leave it:
//   - with the version step, each package the plan bumps, at its new version;
//   - without it (`--only release`, `--from publish`), the packages already
//     tagged at HEAD, at the versions on disk;
//   - with the tag step, every other package whose tag at the version on disk
//     is on neither this clone nor the remote, since `shiprig tag` tags it.
func checkCombinedRelease(ctx context.Context, ws *commands.Workspace, steps []pipeline.ResolvedStep) error {
	fr := ws.Config.ForgeRelease
	if err := fr.Validate(); err != nil {
		return err
	}
	if !fr.Combined() || !hasEnabledStep(steps, "release") {
		return nil
	}
	rps, err := commands.ReleasePackages(ctx, ws)
	if err != nil {
		// Failing open here would let the version check first happen after
		// publish, when the forge step renders the tag.
		return fmt.Errorf("forgeRelease: planning the release to check its packages share a version: %w", err)
	}
	versionRuns := hasEnabledStep(steps, "version")
	tagRuns := hasEnabledStep(steps, "tag")
	atHead := map[string]bool{}
	if !versionRuns {
		// The version step would make a new commit; without it, HEAD is the
		// release commit and its tags count.
		tags, err := gitutil.TagsAt(ctx, ws.Root, "HEAD")
		if err != nil {
			return err
		}
		for _, t := range tags {
			atHead[t] = true
		}
	}
	remote := ""
	if tagRuns {
		remote = gitutil.DefaultRemote(ctx, ws.Root)
	}
	solo := len(rps) == 1
	var covered []plugin.Package
	for _, rp := range rps {
		if ws.Config.SkipsTag(rp.Name) {
			continue
		}
		if versionRuns && rp.Releasing() {
			covered = append(covered, plugin.Package{Name: rp.Name, Version: rp.Next})
			continue
		}
		tag := gitutil.RenderTag(ws.Config.TagTemplate, rp.Eco, rp.Dir, rp.Name, rp.Current, solo)
		switch {
		case atHead[tag]:
		case tagRuns && !gitutil.TagExists(ctx, ws.Root, tag) && (remote == "" || !gitutil.RemoteTagExists(ctx, ws.Root, remote, tag)):
		default:
			continue
		}
		covered = append(covered, plugin.Package{Name: rp.Name, Version: rp.Current})
	}
	version, err := forge.SharedVersion(covered, fr)
	if err != nil || len(covered) == 0 {
		return err
	}
	// The combined tag must not already sit on another commit, or the forge
	// step refuses it after publish. With the version step the release commit
	// doesn't exist yet, so any existing tag is an earlier release's.
	ctag, _ := fr.Render(version)
	if versionRuns {
		remote := gitutil.DefaultRemote(ctx, ws.Root)
		onRemote := false
		if remote != "" {
			var err error
			if _, onRemote, err = gitutil.RemoteTagCommit(ctx, ws.Root, remote, ctag); err != nil {
				return fmt.Errorf("looking up tag %s on %s: %w", ctag, remote, err)
			}
		}
		if onRemote || gitutil.TagExists(ctx, ws.Root, ctag) {
			return fmt.Errorf("the combined release's tag %s already exists, from an earlier release; "+
				"each release needs its own tag (use ${version} in forgeRelease.tag)", ctag)
		}
		return nil
	}
	_, _, err = ensureCombinedTag(ctx, ws.Root, gitutil.DefaultRemote(ctx, ws.Root), ctag, true)
	return err
}

// plannedVersions returns each releasing package's bumped version (name ->
// version), computed from the pending changesets — the same plan `shiprig
// status` renders. Packages with no change are absent. It is the source for
// ${version}/${tag}, so those reflect the version the release is moving *to*
// even before the version step writes it (and in --dry-run).
// nothingToVersion reports whether the release plan is empty, so the built-in
// version step can be skipped. A planning error is not "nothing": the step
// then runs and reports it.
func nothingToVersion(ctx context.Context, ws *commands.Workspace) bool {
	rps, err := commands.ReleasePackages(ctx, ws)
	if err != nil {
		return false
	}
	for _, rp := range rps {
		if rp.Releasing() {
			return false
		}
	}
	return true
}

func plannedVersions(ctx context.Context, ws *commands.Workspace) (map[string]string, error) {
	rps, err := commands.ReleasePackages(ctx, ws)
	if err != nil {
		return nil, err
	}
	next := make(map[string]string, len(rps))
	for _, rp := range rps {
		if rp.Next != "" {
			next[rp.Name] = rp.Next
		}
	}
	return next, nil
}

// hostReleaseContext implements pipeline.ReleaseContext from the workspace. It
// discovers the released packages once (lazily, on first variable reference) and
// exposes their versions, tags, and changelog notes; forge release URLs are
// fetched per package on demand (and cached); resolved issues come from the
// released commit messages.
//
// ${version}/${tag} reflect the *new* (bumped) version: it is computed from the
// pending changesets at first reference (the same plan `shiprig status` shows),
// not read back from the manifest, so it is correct even before the version step
// runs and in --dry-run. ${lastVersion} carries the pre-bump manifest value.
// ${releaseUrl} is only populated after the forge `release` step has run.
type hostReleaseContext struct {
	discover      func() ([]plugin.Package, map[string]string, error)
	nextVersions  func() (map[string]string, error) // package name -> bumped version, from the release plan
	tagTemplate   string                            // config.TagTemplate; "" uses the default name@version / module-path tag
	isIgnored     func(string) bool
	skipsTag      func(string) bool // no git tag: ${tag} renders empty
	repoRoot      string
	forgeSel      forge.Selection
	forgeRun      forge.Runner
	issueMessages func() ([]string, error)

	loaded bool
	pkgs   []pipeline.ReleasePackage

	urlCache map[string]string

	issuesLoaded bool
	issues       []pipeline.IssueRef
}

func (rc *hostReleaseContext) Packages() []pipeline.ReleasePackage {
	if rc.loaded {
		return rc.pkgs
	}
	rc.loaded = true

	pkgs, ecoOf, err := rc.discover()
	if err != nil {
		return nil // discovery errors surface via the handlers; variables resolve to empty
	}
	// Bumped versions from the release plan. Best-effort: on a planning error the
	// map is nil and each package falls back to its current manifest version, the
	// pre-change behavior.
	var nexts map[string]string
	if rc.nextVersions != nil {
		nexts, _ = rc.nextVersions()
	}
	solo := singleApp(pkgs)
	for _, p := range pkgs {
		if rc.isIgnored != nil && rc.isIgnored(p.Name) {
			continue
		}
		eco := ecoOf[p.Name]
		version := p.Version // the new version, defaulting to current when nothing bumps it
		if n, ok := nexts[p.Name]; ok && n != "" {
			version = n
		}
		tag := gitutil.RenderTag(rc.tagTemplate, eco, p.Dir, p.Name, version, solo)
		if rc.skipsTag != nil && rc.skipsTag(p.Name) {
			tag = ""
		}
		rc.pkgs = append(rc.pkgs, pipeline.ReleasePackage{
			Name:        p.Name,
			Key:         shortPackageKey(p.Name),
			Ecosystem:   eco,
			Version:     version,
			LastVersion: p.Version,
			Tag:         tag,
			Changelog:   forge.Notes(p, rc.repoRoot),
		})
	}
	return rc.pkgs
}

// ReleaseURL fetches the forge release URL for the addressed package's tag once,
// caching the result. "" until the forge release step has created the release
// (or when the forge has no URL command).
func (rc *hostReleaseContext) ReleaseURL(key string) string {
	if rc.forgeRun == nil {
		return ""
	}
	if url, ok := rc.urlCache[key]; ok {
		return url
	}
	url := ""
	for _, p := range rc.Packages() {
		if p.Key == key || p.Name == key {
			url = forge.ReleaseURL(rc.forgeSel, p.Tag, rc.repoRoot, rc.forgeRun)
			break
		}
	}
	rc.urlCache[key] = url
	return url
}

// Issues lists the forge issues the released commits reference. Branch is left
// empty: shiprig has no issue-branch scheme in the release flow, so ${issues}
// resolves but ${issueBranch} stays empty.
func (rc *hostReleaseContext) Issues() []pipeline.IssueRef {
	if rc.issuesLoaded {
		return rc.issues
	}
	rc.issuesLoaded = true
	if rc.issueMessages == nil {
		return nil
	}
	messages, err := rc.issueMessages()
	if err != nil {
		return nil
	}
	for _, n := range forge.ResolvedIssueNumbers(messages) {
		rc.issues = append(rc.issues, pipeline.IssueRef{Number: n})
	}
	return rc.issues
}

// shortPackageKey is the ${version.<key>} address: the last path segment of the
// manifest name ("@acme/web" -> "web", "acme/cli" -> "cli"). The full name still
// works as an exact alias, so collisions remain addressable.
func shortPackageKey(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 && i+1 < len(name) {
		return name[i+1:]
	}
	return name
}

// hasEnabledStep reports whether the resolved plan contains an enabled step with
// the given name.
func hasEnabledStep(steps []pipeline.ResolvedStep, name string) bool {
	for _, s := range steps {
		if s.Name == name && s.Enabled() {
			return true
		}
	}
	return false
}

// buildableChannels asks every discovered package which target channels its
// build would cover — a dry-run Artifacts call, so nothing is built and no
// version bump is required — and returns their union in discovery order. It is
// the plan editor's channel list; adapters without channels (most of them)
// report none, so a repo with no desktop app gets no picker at all. Any failure
// answers "no channels": the probe is a UI affordance, and a release must never
// die because it couldn't offer one.
func buildableChannels(ctx context.Context, ws *commands.Workspace, building bool) []string {
	if !building {
		return nil // the build step isn't running — nothing to narrow
	}
	pkgs, ecoOf, err := ws.Discover(ctx)
	if err != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, pkg := range pkgs {
		eco, ok := ws.Registry.Get(ecoOf[pkg.Name])
		if !ok {
			continue
		}
		resp, err := eco.Artifacts(ctx, plugin.ArtifactsRequest{
			RepoRoot: ws.Root, Package: pkg, DryRun: true,
		})
		if err != nil {
			continue
		}
		for _, ch := range resp.Channels {
			if !seen[ch] {
				seen[ch] = true
				out = append(out, ch)
			}
		}
	}
	return out
}

// stepForge reads the forge selection from the `release` step config.
func stepForge(cfg *pipeline.Config) string {
	if s, ok := cfg.Steps["release"]; ok && s != nil {
		return s.Forge
	}
	return ""
}

// stepForgeURL reads the self-hosted forge URL from the `release` step config.
func stepForgeURL(cfg *pipeline.Config) string {
	if s, ok := cfg.Steps["release"]; ok && s != nil {
		return s.ForgeURL
	}
	return ""
}

// releasedCommitMessages returns the subject+body of every commit in this
// release — the range since the previous release tag — for issue-ref scanning.
// The previous tag is the nearest one reachable from HEAD's parent (HEAD is the
// release commit, so HEAD^ is pre-release and its nearest tag is the prior
// release); when there is none (first release, shallow clone), the whole history
// is scanned.
func releasedCommitMessages(cmd *cobra.Command, root string) ([]string, error) {
	prev := ""
	if out, err := execForgeRunner(cmd, nil)(root, "git", "describe", "--tags", "--abbrev=0", "HEAD^"); err == nil {
		prev = strings.TrimSpace(out)
	}
	commits, err := gitutil.LogSince(cmd.Context(), root, prev)
	if err != nil {
		return nil, err
	}
	messages := make([]string, 0, len(commits))
	for _, c := range commits {
		messages = append(messages, c.Subject+"\n"+c.Body)
	}
	return messages, nil
}

// attachPaths flattens the build's artifacts into per-package file paths for the
// ones marked Attach (binaries/archives), dropping registry packages (.tgz/
// .nupkg/.crate) that ship to their registry rather than the forge release.
func attachPaths(built map[string][]plugin.Artifact) map[string][]string {
	out := map[string][]string{}
	for name, arts := range built {
		for _, a := range arts {
			if a.Attach {
				out[name] = append(out[name], a.Path)
			}
		}
	}
	return out
}

// resolveSigningEnv resolves an ecosystem's signing secret env, returning nil
// when signing is not configured/enabled. A secret that can't be read fails the
// step (ok=false) on a terminal as in CI: a release configured to sign never
// builds unsigned without being asked to. unsigned (--unsigned) is that ask —
// nothing is read and the build runs unsigned. A --dry-build (dryBuild) packs
// an unsigned snapshot that ships nowhere, so there an unreadable secret is
// reported and the rehearsal carries on. label prefixes the output (e.g.
// "build web" / "sign web").
func resolveSigningEnv(ctx context.Context, cfg *config.Config, eco string, masker *pipeline.SecretMasker, unsigned, dryBuild bool, label string, out func(...string)) (map[string]string, bool) {
	sc := cfg.EcoConfig(eco).Signing
	if sc == nil || !sc.Enabled || len(sc.Env) == 0 {
		return nil, true
	}
	if unsigned {
		out(label + ": signing is configured; building unsigned (--unsigned)")
		return nil, true
	}
	env, err := sign.ResolveEnv(ctx, sc.Env, masker)
	if err != nil {
		if dryBuild {
			out(label + ": " + err.Error() + " — the --dry-build snapshot carries on unsigned; a release would stop here")
			return nil, true
		}
		out(signingFailure(label, err)...)
		return nil, false
	}
	// Name where each secrets-manager value came from — never the value.
	if r := secrets.ReaderFrom(ctx); r != nil {
		keys := make([]string, 0, len(sc.Env))
		for k := range sc.Env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if _, name, ok := secrets.ParseRef(sc.Env[k]); ok {
				out(label + ": " + k + " ← " + r.Describe(name))
			}
		}
	}
	return env, true
}

// withoutSigningVars is env (KEY=value entries) without the variables eco's
// signing.env names, so a build meant to be unsigned can't pick them up from
// the shell or a .env file. env itself is not modified. Pure.
func withoutSigningVars(env []string, cfg *config.Config, eco string) []string {
	sc := cfg.EcoConfig(eco).Signing
	if sc == nil || len(sc.Env) == 0 {
		return env
	}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if !isSigningName(sc.Env, name, runtime.GOOS) {
			out = append(out, kv)
		}
	}
	return out
}

// isSigningName reports whether name is a signing.env key. Environment names
// are case-insensitive on Windows, so there a csc_link still matches CSC_LINK;
// elsewhere the match is exact. Pure.
func isSigningName(signing map[string]string, name, goos string) bool {
	if _, ok := signing[name]; ok {
		return true
	}
	if goos != "windows" {
		return false
	}
	for key := range signing {
		if strings.EqualFold(key, name) {
			return true
		}
	}
	return false
}

// signingFailure is what a release configured to sign says when a signing
// secret can't be read: which secret, why, how to supply it, and the
// deliberate way to build unsigned. It names the secret and its reference,
// never a value. Pure.
func signingFailure(label string, err error) []string {
	lines := []string{label + ": signing is configured, but " + err.Error() + " — not building unsigned"}
	fix := ""
	var se *sign.SecretError
	if errors.As(err, &se) {
		fix = signingSecretFix(se.Env, se.Ref)
	}
	if fix != "" {
		lines = append(lines, label+": fix: "+fix+"; or pass --unsigned to build unsigned on purpose")
	} else {
		lines = append(lines, label+": pass --unsigned to build unsigned on purpose")
	}
	return lines
}

// signingSecretFix says how to supply the signing variable envName from the
// reference ref, by the reference's kind. Pure.
func signingSecretFix(envName, ref string) string {
	ref = strings.TrimSpace(ref)
	if provider, name, ok := secrets.ParseRef(ref); ok {
		if provider == "doppler" {
			return "run `doppler login`, and check that " + name + " is set in the release config"
		}
		return "check that " + name + " is set in " + provider
	}
	switch {
	case strings.HasPrefix(ref, "env:"):
		name := strings.TrimPrefix(ref, "env:")
		return "set " + name + " in the environment or .env.local"
	case strings.HasPrefix(ref, "op://"):
		return "sign in with `op signin`, and check that " + ref + " exists"
	case strings.HasPrefix(ref, "cmd:"):
		return "check that the command " + envName + " names prints the secret"
	}
	return ""
}

// ttyPrompter asks a confirm gate on the terminal.
type ttyPrompter struct{}

func (ttyPrompter) Confirm(message string) bool {
	ok := false
	err := huh.NewConfirm().Title(message).Value(&ok).WithTheme(brand.Theme(brand.AccentShip)).Run()
	if err != nil {
		return false // treat an aborted prompt as a decline
	}
	return ok
}

// execForgeRunner adapts os/exec to the forge.Runner seam, running each command
// with env as its environment (the layered .env/.env.local < ambient stack; nil
// inherits the ambient process environment) so forge releases see the same
// tokens as the rest of the pipeline.
func execForgeRunner(cmd *cobra.Command, env []string) forge.Runner {
	return func(dir, name string, args ...string) (string, error) {
		c := gitexec.Program(cmd.Context(), name, args...)
		c.Dir = dir
		gitexec.SetEnv(c, env) // nil inherits the current process environment
		out, err := c.CombinedOutput()
		return string(out), err
	}
}

// requireStackAwareTool refuses a stackspace release whose built-in `version`
// step would run a tool that does not know what a stackspace is. Only
// rigsmith's own engines leave a member's manifest alone; `npx changeset`
// would stamp every one it found, and the plan's skipped tag and push would
// then be guarding a history already changed. A version step given its own
// `run` or `script` is the user's, and passes.
func requireStackAwareTool(cfg *pipeline.Config) error {
	if step := cfg.Steps["version"]; step != nil && (step.Run != nil || step.Script != nil) {
		return nil
	}
	if stackAwareTool(cfg.Tool) {
		return nil
	}
	return fmt.Errorf("stackspace: the version step would run %q, which does not know a member's manifest is not this repository's to write — set \"tool\" to shiprig or changerig, or give the version step its own \"run\"", cfg.Tool)
}

// stackAwareTool reports whether a `tool` setting names one of rigsmith's own
// engines, invoked directly (not through npx and the like).
func stackAwareTool(tool string) bool {
	fields := strings.Fields(tool)
	if len(fields) == 0 {
		return false
	}
	// A Windows path may be configured from any platform, so both separators
	// count, whatever this host uses.
	name := strings.ToLower(path.Base(strings.ReplaceAll(fields[0], `\`, "/")))
	name = strings.TrimSuffix(name, ".exe")
	name = strings.TrimSuffix(name, "-dev")
	switch name {
	case "shiprig", "changerig", "changeset":
		return true
	}
	return false
}
