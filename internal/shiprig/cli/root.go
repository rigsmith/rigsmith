// Package cli defines shiprig's command surface. shiprig is the release front
// door: it re-exposes the full changeset lifecycle (init/add/status/version/info)
// from the shared changerig/commands package and adds the release-orchestration
// verbs (publish, tag, pre) on top.
package cli

import (
	"context"
	"os"

	"github.com/rigsmith/rigsmith/core/brand"
	"github.com/rigsmith/rigsmith/core/fang"
	"github.com/rigsmith/rigsmith/core/secrets"
	"github.com/rigsmith/rigsmith/core/selfupdate"
	"github.com/rigsmith/rigsmith/internal/changerig/commands"
	rigconfig "github.com/rigsmith/rigsmith/internal/rig/config"
	"github.com/spf13/cobra"
)

// Execute builds the command tree and runs it through fang.
// version is stamped at release time via
// -ldflags "-X github.com/rigsmith/rigsmith/internal/shiprig/cli.version=...".
// It lives here rather than in cmd/shiprig because this is where fang is
// called, the same way rig keeps its own. Without it a released binary falls
// through to fang's source-build description and reports itself as unversioned.
var version = "dev"

func Execute(ctx context.Context) error {
	root := newRootCmd()
	// Bare, interactive `shiprig` (no verb/flag) lands on the menu. Routing
	// through the registered `ui` subcommand — which already carries the release
	// menu items — keeps the menu title resolving to "shiprig" (via
	// cmd.Root().Name()) and preserves cobra's unknown-command errors.
	if len(os.Args) == 1 && commands.Interactive() {
		root.SetArgs([]string{"ui"})
	}
	return fang.Execute(ctx, root, fang.WithVersion(version), fang.WithColorSchemeFunc(brand.ColorSchemeFunc(brand.AccentShip)), fang.WithBanner(brand.ShipBanner))
}

// NewRootCmd returns shiprig's full command tree without the bare-TTY menu
// routing, for consistency checks (core/cliguard) and tests.
func NewRootCmd() *cobra.Command { return newRootCmd() }

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "shiprig",
		Short:         "Uniform changeset → version → publish, across every ecosystem",
		Long:          "shipRig manages the whole release: it captures changesets, versions packages\nwith the shared engine (the same one changeRig uses), and publishes via the\nnative package managers. One front door for .NET, Node, Go, and Rust.",
		SilenceUsage:  true,
		SilenceErrors: false,
		// Publishing credentials can come from a secrets manager's release
		// config (.rig.json "doppler": {…}); every verb's context carries the
		// reader, so a doppler:NAME reference in a publish auth, a signing env
		// or a release var resolves wherever it is read.
		PersistentPreRunE: attachSecretsReader,
	}
	root.PersistentFlags().BoolVar(&noEnv, "no-env", false, "skip .env/.env.local loading for this run")

	add := commands.NewAddCmd()
	// With args/flags, or off a TTY, bare `shiprig` stays the release front door's
	// `status` ("what would I ship?") — the answer CI and pipes rely on. status
	// orients in every source mode and offers source-aware setup in an
	// uninitialized repo rather than erroring.
	status := commands.NewStatusCmd()
	// BareRunE softens only the no-verb, no-flags case in an unconfigured
	// directory: orientation and exit 0, matching `rig` and `clauderig`.
	// `shiprig status` invoked by name — what a CI gate should call — is
	// unchanged and still exits non-zero.
	root.RunE = commands.BareRunE(status.RunE)
	root.Args = status.Args
	root.Flags().AddFlagSet(status.Flags())

	root.AddCommand(
		newInitCmd(),
		add,
		commands.NewStatusCmd(),
		commands.NewVersionCmd(),
		commands.NewInfoCmd(),
		commands.NewConfigCmd(releaseConfigHooks),
		commands.NewUICmd(releaseMenuItems()...),
		commands.NewPreCmd(),
		newPackagesCmd(),
		newPublishCmd(),
		newTagCmd(),
		newPublishPlanCmd(),
		newPackCmd(),
		newReleaseCmd(),
		newForgeReleaseCmd(),
		newDoctorCmd(),
		selfupdate.NewCmd(selfupdate.Options{Tool: "shiprig", Version: version}),
	)
	return root
}

// attachSecretsReader puts the repo's release-config Reader in cmd's context.
// A `.rig.json` provider block that does not validate fails the command: a
// broken block would otherwise read as "not configured" and send a release to
// the keychain fallback without a word.
func attachSecretsReader(cmd *cobra.Command, _ []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return nil
	}
	root, err := commands.FindRoot(cwd)
	if err != nil {
		return nil
	}
	// rig layers ~/.rig.json under the repo's file, and a repo with no block
	// of its own inherits the global one; shiprig reads the same way, with
	// the same strict loader rig decides a run's secrets with.
	setup, err := secrets.LoadLayered(root, rigconfig.GlobalPath())
	if err != nil {
		return err
	}
	if setup != nil {
		cmd.SetContext(secrets.WithReader(cmd.Context(), secrets.NewReader(setup, secrets.Release, root)))
	}
	return nil
}

// releaseMenuItems are shiprig's own verbs, contributed to the shared changeset
// menu so the release tool's menu reflects its full surface — not just the
// lifecycle it inherits from changerig. They sit after Version (the natural
// release order: version → publish → tag → run the pipeline).
func releaseMenuItems() []commands.MenuItem {
	return []commands.MenuItem{
		{Label: "Packages", Desc: "show packages to build; include/exclude them", Build: newPackagesCmd},
		{Label: "Publish plan", Desc: "show what a publish would release, asking each registry", Build: newPublishPlanCmd},
		{Label: "Pack", Desc: "build the packages a publish would push into a directory", Build: newPackCmd},
		{Label: "Publish", Desc: "publish built packages to their registries", Build: newPublishCmd},
		{Label: "Tag", Desc: "create git tags for released versions (push them with `git push --follow-tags`)", Build: newTagCmd},
		{Label: "Release", Desc: "run the full release pipeline", Build: newReleaseCmd},
		{Label: "Forge release", Desc: "create the forge release(s) for what is tagged at HEAD", Build: newForgeReleaseCmd},
		{Label: "Doctor", Desc: "check the release setup", Build: newDoctorCmd},
	}
}
