// Package commands holds the changeset lifecycle commands — init, add, status,
// version, info — as a reusable library. The `changerig` binary exposes exactly
// these; the `shiprig` release tool imports the same builders and layers its
// orchestration verbs (publish/tag/pre) on top, so the two tools can never
// diverge on what a changeset or a version run means.
package commands

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rigsmith/rigsmith/core/cfgfind"
	"github.com/rigsmith/rigsmith/core/changelog"
	"github.com/rigsmith/rigsmith/core/config"
	"github.com/rigsmith/rigsmith/core/ecosystem"
	"github.com/rigsmith/rigsmith/core/plugin"
	"github.com/rigsmith/rigsmith/core/semver"
	"github.com/rigsmith/rigsmith/core/stackspace"
	"github.com/rigsmith/rigsmith/core/versionstate"
)

// Workspace is the resolved context for a command invocation.
type Workspace struct {
	Root         string
	ChangesetDir string
	Config       *config.Config
	Registry     *plugin.Registry
	// Stackspace is set when the repo is a rig stackspace: upstream repos fused
	// in under prefixes, which are their upstreams' to write and not this
	// repository's. nil for an ordinary repo.
	Stackspace *stackspace.Stackspace
	// computed names the packages discovery found with no version in the
	// tree — a number computed at build time (MinVer, a CI stamp). Their
	// manifests are never stamped: the version lives in the record beside the
	// changesets, and a `<Version>` inserted into such a project would fight
	// the tool that owns it. Filled by Discover.
	computed map[string]bool
	// ecoOf maps each discovered package to its ecosystem id, as Discover
	// last returned it.
	ecoOf map[string]string
	// since, when set (NarrowSince), limits what the run plans from to what a
	// branch adds since a ref: loading changesets and graduating a
	// prerelease's both read it.
	since *sinceScope
	// configEnv names the environment variable the config came from
	// (SHIPRIG_CONFIG or SHIPRIG_CONFIG_DEFAULT), "" for a file or defaults.
	configEnv string
}

// Stamps reports whether `version` may write a version into pkg's manifest:
// stamping is on in the config, the package carries a version in its tree
// to begin with, and the manifest (and the shared version file it may defer
// to) is this repository's own — not a stackspace member's, whose files leave
// in pull requests to an upstream that never asked for the bump.
func (w *Workspace) Stamps(pkg plugin.Package) bool {
	if w.Config != nil && !w.Config.StampEnabled() {
		return false
	}
	if w.computed[pkg.Name] {
		return false
	}
	if w.Stackspace == nil {
		return true
	}
	if w.Stackspace.Owns(pkg.ManifestPath) {
		return false
	}
	return pkg.VersionFile == "" || !w.Stackspace.Owns(pkg.VersionFile)
}

// MemberOf names the stackspace member pkg belongs to, or "" when the package
// is the repository's own (always "" outside a stackspace).
func (w *Workspace) MemberOf(pkg plugin.Package) string {
	return w.Stackspace.MemberOf(pkg.ManifestPath)
}

// ChangelogFor returns the absolute path of the CHANGELOG.md that pkg's
// release notes go to, and the section title when that file is shared: a
// stackspace member's directory is its upstream's, so its notes go to the
// stackspace root as one section per member, and a package of the
// stackspace's own that lives at the root shares that file too. section is
// "" for a package with a file of its own.
func (w *Workspace) ChangelogFor(pkg plugin.Package) (path, section string) {
	root := filepath.Join(w.Root, changelog.FileName)
	path = filepath.Join(filepath.Dir(filepath.Join(w.Root, pkg.ManifestPath)), changelog.FileName)
	if w.MemberOf(pkg) != "" {
		path = root
	}
	if w.Stackspace != nil && path == root {
		section = pkg.DisplayName
		if section == "" {
			section = pkg.Name
		}
	}
	return path, section
}

// FindRoot walks up from start to the directory containing a .changeset folder,
// falling back to the nearest .git, then start itself.
func FindRoot(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	gitFallback := ""
	for {
		if info, err := os.Stat(filepath.Join(dir, ".changeset")); err == nil && info.IsDir() {
			return dir, nil
		}
		if gitFallback == "" {
			if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
				gitFallback = dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	if gitFallback != "" {
		return gitFallback, nil
	}
	return filepath.Abs(start)
}

// Open resolves the workspace from the current working directory.
func Open() (*Workspace, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	root, err := FindRoot(cwd)
	if err != nil {
		return nil, err
	}
	changesetDir := filepath.Join(root, ".changeset")

	cfg := config.Default()
	var configEnv string
	if c, src, err := config.LoadSource(changesetDir); err == nil {
		cfg, configEnv = c, src.Env
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("loading config: %w", err)
	}
	// A stackspace changes what a release may write; a manifest that is there
	// but unreadable must not read as "not a stackspace".
	stack, err := stackspace.Find(root)
	if err != nil {
		return nil, fmt.Errorf("loading the stack manifest: %w", err)
	}

	return &Workspace{
		Root:         root,
		ChangesetDir: changesetDir,
		Config:       cfg,
		Registry:     ecosystem.Default(),
		Stackspace:   stack,
		configEnv:    configEnv,
	}, nil
}

// Initialized reports whether the repo has a changeset config in any of its
// allowed locations (a .changeset file, a root file, or a .rig.json key) — not
// just the canonical .changeset/config.json. An ambiguous setup counts as
// initialized (the next command surfaces the conflict).
func (w *Workspace) Initialized() bool {
	src, err := cfgfind.Find(config.Spec(w.ChangesetDir))
	return err != nil || src != nil
}

// discovered is one package paired with the id of the ecosystem that found it,
// kept during discovery so overlay reconciliation can drop a base package by its
// (ecosystem, directory) identity before the name-keyed ecoOf map is built.
type discovered struct {
	pkg   plugin.Package
	ecoID string
}

// duplicateNames refuses two packages under one name. Changesets, the plan,
// and every command after discovery identify a package by its name alone, so
// a second one would silently borrow the first's ecosystem, bump and
// changelog, or vanish. It runs after overlay reconciliation, which folds a
// base package into the overlay that owns the same directory.
func duplicateNames(found []discovered) error {
	byName := map[string][]discovered{}
	var order []string
	for _, d := range found {
		if _, ok := byName[d.pkg.Name]; !ok {
			order = append(order, d.pkg.Name)
		}
		byName[d.pkg.Name] = append(byName[d.pkg.Name], d)
	}
	var dups []string
	for _, name := range order {
		ds := byName[name]
		if len(ds) < 2 {
			continue
		}
		where := make([]string, 0, len(ds))
		for _, d := range ds {
			loc := d.pkg.ManifestPath
			if loc == "" {
				loc = d.pkg.Dir
			}
			where = append(where, d.ecoID+" "+filepath.ToSlash(loc))
		}
		dups = append(dups, fmt.Sprintf("%q (%s)", name, strings.Join(where, ", ")))
	}
	if len(dups) == 0 {
		return nil
	}
	return fmt.Errorf("more than one package is named %s: changesets name packages by name, so each name must be unique; "+
		"rename one, or narrow discovery so only one is found (`paths`, an ecosystem's `sourcePath`, or a regex ecosystem's `packages` list) — "+
		"`ignore` can't separate them, since it matches by name too", strings.Join(dups, "; "))
}

// Discover enumerates packages across every ecosystem that applies to the repo,
// returning the packages and a name→ecosystem-id map. Discovery is narrowed to
// the top-level config.Paths roots; a per-ecosystem `sourcePath` block overrides
// those for that ecosystem only. With neither, the whole repo is scanned (minus
// the usual ignores, .gitignored files, and packages under a testdata directory).
//
// Overlay ecosystems (EcosystemInfo.Overlays — e.g. Tauri over cargo, Electron
// over node) reuse a base ecosystem's manifest but own the release. After every
// adapter has run, reconcileOverlays drops each base package whose directory an
// overlay also claimed, so a desktop app is owned and released once — by the
// overlay — rather than appearing twice.
func (w *Workspace) Discover(ctx context.Context) ([]plugin.Package, map[string]string, error) {
	var found []discovered
	// The same package found again through overlapping roots is one package:
	// it has the same manifest. Two manifests are two packages, even under one
	// name (see duplicateNames).
	seen := map[string]bool{}

	for _, eco := range w.Registry.All() {
		ok, err := eco.Detect(ctx, w.Root)
		if err != nil {
			return nil, nil, fmt.Errorf("detect %s: %w", eco.Info().ID, err)
		}
		if !ok {
			continue
		}
		// A per-ecosystem sourcePath narrows just this ecosystem; otherwise the
		// top-level paths (or "." for the whole repo) apply.
		roots := w.Config.Paths
		if sp := w.Config.EcoConfig(eco.Info().ID).SourcePath; sp != "" {
			roots = []string{sp}
		}
		if len(roots) == 0 {
			roots = []string{"."}
		}
		for _, root := range roots {
			resp, err := eco.Discover(ctx, plugin.DiscoverRequest{RepoRoot: w.Root, SourcePath: root})
			if err != nil {
				return nil, nil, fmt.Errorf("discover %s: %w", eco.Info().ID, err)
			}
			for _, p := range resp.Packages {
				if slices.Contains(strings.Split(filepath.ToSlash(p.Dir), "/"), "testdata") {
					continue
				}
				where := p.ManifestPath
				if where == "" {
					where = p.Dir
				}
				key := eco.Info().ID + "\x00" + filepath.ToSlash(where)
				if seen[key] {
					continue
				}
				seen[key] = true
				found = append(found, discovered{pkg: p, ecoID: eco.Info().ID})
			}
		}
	}

	found = w.reconcileOverlays(found)
	if err := duplicateNames(found); err != nil {
		return nil, nil, err
	}

	// Where the manifest is not the version's home, the record beside the
	// changesets is: a package with no number in the tree (computed at build
	// time), and one whose manifest the release does not stamp (a stackspace
	// member, stamping off), both read their current version from there.
	recorded, err := versionstate.Read(w.ChangesetDir)
	if err != nil {
		return nil, nil, fmt.Errorf("reading %s: %w", filepath.Join(w.ChangesetDir, versionstate.FileName), err)
	}

	all := make([]plugin.Package, 0, len(found))
	ecoOf := map[string]string{}
	w.computed = map[string]bool{}
	for _, d := range found {
		if d.pkg.Version == "" {
			w.computed[d.pkg.Name] = true
		}
		// The record wins over the manifest when the manifest is not the
		// version's home — and also when it is but the record is newer: a
		// one-off `--no-stamp` release left the manifest behind, and the next
		// stamped run bumps from the release that happened, not the one the
		// file remembers (and then reconciles the record away).
		if v := recorded.Get(d.pkg.Name); v != "" && (d.pkg.Version == "" || !w.Stamps(d.pkg) || newerVersion(v, d.pkg.Version)) {
			d.pkg.Version = v
		}
		all = append(all, d.pkg)
		ecoOf[d.pkg.Name] = d.ecoID
	}
	var private []string
	for _, p := range all {
		if p.Private {
			private = append(private, p.Name)
		}
	}
	w.Config.MarkPrivate(private)
	w.ecoOf = ecoOf
	return all, ecoOf, nil
}

// newerVersion reports whether a is a later semver than b; an unparseable
// side never wins.
func newerVersion(a, b string) bool {
	av, aok := semver.Parse(a)
	bv, bok := semver.Parse(b)
	return aok && bok && semver.Compare(av, bv) > 0
}

// ComputedVersion reports whether name's version is computed at build time —
// discovery found none in the tree — so a release records it rather than
// stamping it.
func (w *Workspace) ComputedVersion(name string) bool { return w.computed[name] }

// reconcileOverlays drops base-ecosystem packages that an overlay ecosystem has
// claimed by directory. For every discovered package whose ecosystem declares
// Overlays, the (baseID, dir) pairs it covers are recorded; any package from one
// of those base ecosystems sharing the directory is then removed and the overlay
// survives, so the unit is released once.
//
// Before dropping a base package, its intra-repo dependency edges are handed to
// the claiming overlay (when the overlay computed none of its own). The overlay
// is the same unit the base discovered — same dir, same name — so those edges are
// genuinely its dependencies; transferring them keeps the version cascade intact
// (a workspace-lib bump still patch-bumps the desktop app the overlay owns).
// Adapters without overlay relationships leave the set untouched.
func (w *Workspace) reconcileOverlays(found []discovered) []discovered {
	type claim struct{ baseID, dir string }
	// Map each claimed (baseID, dir) to the index of the overlay package claiming
	// it, so a dropped base can pass its dependency edges to that overlay.
	claimedBy := map[claim]int{}
	for i, d := range found {
		eco, ok := w.Registry.Get(d.ecoID)
		if !ok {
			continue
		}
		for _, baseID := range eco.Info().Overlays {
			claimedBy[claim{baseID: baseID, dir: d.pkg.Dir}] = i
		}
	}
	if len(claimedBy) == 0 {
		return found
	}

	// Transfer dependency edges from each claimed base to its overlay first
	// (separate pass, so the result is independent of registration order).
	for _, d := range found {
		if oi, taken := claimedBy[claim{baseID: d.ecoID, dir: d.pkg.Dir}]; taken {
			if len(found[oi].pkg.Dependencies) == 0 {
				found[oi].pkg.Dependencies = d.pkg.Dependencies
			}
		}
	}

	kept := make([]discovered, 0, len(found))
	for _, d := range found {
		if _, taken := claimedBy[claim{baseID: d.ecoID, dir: d.pkg.Dir}]; taken {
			continue // a base package an overlay took over
		}
		kept = append(kept, d)
	}
	return kept
}

// EcosystemFor returns the adapter with the given id.
func (w *Workspace) EcosystemFor(ecoID string) (plugin.Ecosystem, bool) {
	return w.Registry.Get(ecoID)
}
