// Package config models the shared .changeset/config.json schema. It mirrors the
// @changesets config so a polyglot repo keeps a single file both this tool and
// the JS @changesets tool understand. Ecosystem-specific knobs are nested under
// per-ecosystem keys (e.g. "dotnet", "node", "go") so foreign tools ignore them.
//
// Ported from net-changesets' Shared/ChangesetConfig.cs + DotnetConfig.cs, with
// the .NET-specific `dotnet` block generalized into a per-ecosystem map.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/rigsmith/rigsmith/core/auth"
	"github.com/rigsmith/rigsmith/core/cfgfind"
	"github.com/rigsmith/rigsmith/core/changeset"
	"github.com/rigsmith/rigsmith/core/jsonc"
)

// UpdateInternalDependencies controls how far dependents of a changed package
// are bumped.
type UpdateInternalDependencies string

const (
	UpdatePatch UpdateInternalDependencies = "patch"
	UpdateMinor UpdateInternalDependencies = "minor"
)

// VersionStrategy controls how a bump is written when a version is shared (e.g.
// a Directory.Build.props or a workspace-root version).
type VersionStrategy string

const (
	// Lockstep bumps the shared value, moving every inheritor together.
	Lockstep VersionStrategy = "lockstep"
	// Independent writes an inline version per package.
	Independent VersionStrategy = "independent"
)

// VersioningSource selects where a version run reads its release intent from.
type VersioningSource string

const (
	// SourceChangesets (default, also "") consumes on-disk changeset files.
	SourceChangesets VersioningSource = "changesets"
	// SourceCommits synthesizes changesets from conventional commits since the
	// last release.
	SourceCommits VersioningSource = "commits"
	// SourceBoth unions on-disk changesets with commit-derived ones.
	SourceBoth VersioningSource = "both"
)

// ParseSource normalizes a user-supplied source string to a VersioningSource,
// reporting whether it was a known value. An empty string maps to the default
// (changesets) and is reported valid, so a blank flag is a no-op.
func ParseSource(s string) (VersioningSource, bool) {
	switch VersioningSource(strings.TrimSpace(s)) {
	case "", SourceChangesets:
		return SourceChangesets, true
	case SourceCommits:
		return SourceCommits, true
	case SourceBoth:
		return SourceBoth, true
	default:
		return SourceChangesets, false
	}
}

// Versioning configures commit-based versioning (knope-style). The zero value
// is changeset mode, so existing repos are unaffected.
type Versioning struct {
	// Source is "changesets" (default), "commits", or "both".
	Source VersioningSource `json:"source,omitempty"`
	// Scopes optionally maps a conventional-commit scope to a package name, so
	// `feat(core): …` attributes to the package aliased "core" regardless of
	// which files it touched. A commit whose scope is absent from this map falls
	// back to path-based attribution.
	Scopes map[string]string `json:"scopes,omitempty"`
	// InitialRelease controls the changelog for a package's FIRST release — the
	// one with no prior release tag, where commit mode would otherwise log the
	// entire history. The zero value preserves that full-history behavior.
	InitialRelease InitialRelease `json:"initialRelease,omitempty"`
	// Stamp, when false, keeps `version` from writing the new versions into the
	// manifests: it still computes them, cascades, consumes the changesets and
	// writes the changelogs, and records the numbers in .changeset/versions.json
	// for the build to read (${version.<pkg>} in the release pipeline). For a
	// tree whose manifests are not this repository's to write — a stackspace's
	// members — or one whose versions are computed at build time. Absent means
	// true, the historical behavior.
	Stamp *bool `json:"stamp,omitempty"`
	// Record, when true, keeps a release record in .changeset/versions.json:
	// `version` writes the version every package it releases lands at, stamped
	// or not, and `doctor` checks manifests and tags against it
	// (release-please's manifest). Absent means false: canon @changesets keeps
	// no record.
	Record bool `json:"record,omitempty"`
	// BumpMinorPreMajor, when true, releases a major bump on a package below
	// 1.0.0 as a minor (0.3.0 → 0.4.0, not 1.0.0), as release-please's
	// `bump-minor-pre-major` does: before 1.0 a breaking change moves the
	// minor. Going to 1.0.0 is then an explicit `--release-as 1.0.0` (or
	// `releaseAs`). Absent means false: canon @changesets takes a major on
	// 0.x to 1.0.0.
	BumpMinorPreMajor bool `json:"bumpMinorPreMajor,omitempty"`
}

// StampEnabled reports whether `version` writes versions into manifests
// (`versioning.stamp`; absent is true).
func (c *Config) StampEnabled() bool {
	return c.Versioning.Stamp == nil || *c.Versioning.Stamp
}

// InitialRelease tunes how a package's first release (no prior tag) renders
// under commit-based versioning. Enabling Collapse replaces the full history
// with a single Summary line at a fixed Bump, so a first release isn't a dump
// of every commit ever made.
type InitialRelease struct {
	// Collapse, when true, condenses a first release's whole history into one
	// changelog line instead of one line per commit.
	Collapse bool `json:"collapse,omitempty"`
	// Summary is that single line's text (default "Initial release").
	Summary string `json:"summary,omitempty"`
	// Bump is the version bump for the collapsed first release: "major",
	// "minor" (default), or "patch".
	Bump string `json:"bump,omitempty"`
}

// InitialReleaseSummary is the configured collapsed-first-release line, or the
// default when unset.
func (c *Config) InitialReleaseSummary() string {
	if s := strings.TrimSpace(c.Versioning.InitialRelease.Summary); s != "" {
		return s
	}
	return "Initial release"
}

// InitialReleaseBump is the configured first-release bump, defaulting to minor
// (and falling back to minor for an unrecognized value).
func (c *Config) InitialReleaseBump() changeset.Bump {
	if b, ok := changeset.ParseBump(c.Versioning.InitialRelease.Bump); ok {
		return b
	}
	return changeset.BumpMinor
}

// CommitSource returns the normalized versioning source, defaulting an empty
// value to changeset mode.
func (c *Config) CommitSource() VersioningSource {
	switch c.Versioning.Source {
	case SourceCommits:
		return SourceCommits
	case SourceBoth:
		return SourceBoth
	default:
		return SourceChangesets
	}
}

// UsesCommits reports whether the run reads release intent from commits (either
// "commits" or "both").
func (c *Config) UsesCommits() bool {
	s := c.CommitSource()
	return s == SourceCommits || s == SourceBoth
}

// UsesChangesets reports whether the run reads on-disk changeset files (either
// "changesets" or "both").
func (c *Config) UsesChangesets() bool {
	s := c.CommitSource()
	return s == SourceChangesets || s == SourceBoth
}

// Contributors configures the trailing "❤️ Contributors" changelog section.
type Contributors struct {
	// Enabled turns the section on. Off (the zero value) means no section.
	Enabled bool `json:"enabled,omitempty"`
	// ExcludeBots drops authors whose login/name looks like a bot (`*[bot]`).
	// A pointer so an unset value defaults to true; set it to false to keep bots.
	ExcludeBots *bool `json:"excludeBots,omitempty"`
	// Exclude is a list of author logins, names, or emails to omit (glob `*`
	// supported, same matcher as `ignore`). Lets a maintainer keep their own name
	// off every release.
	Exclude []string `json:"exclude,omitempty"`
	// Section overrides the section heading. Empty uses the default
	// "❤️ Contributors", mirroring how `changelogGroups` set their own headings.
	Section string `json:"section,omitempty"`
}

// DefaultContributorsSection is the heading used when none is configured.
const DefaultContributorsSection = "❤️ Contributors"

// SectionHeading returns the configured contributors heading, or the default.
func (c Contributors) SectionHeading() string {
	if s := strings.TrimSpace(c.Section); s != "" {
		return s
	}
	return DefaultContributorsSection
}

// ExcludesBots reports whether bot authors should be dropped (default true).
func (c Contributors) ExcludesBots() bool {
	return c.ExcludeBots == nil || *c.ExcludeBots
}

// IsContributorExcluded reports whether an author should be omitted from the
// Contributors section, and from changelog-github's "Thanks" — by the bot
// filter (when on) or any `exclude` pattern,
// matched against the login, name, and email (email is matched but never shown).
func (c Contributors) IsContributorExcluded(login, name, email string) bool {
	if c.ExcludesBots() && (looksLikeBot(login) || looksLikeBot(name)) {
		return true
	}
	for _, pat := range c.Exclude {
		for _, field := range []string{login, name, email} {
			if field != "" && ignoreGlobMatch(pat, field) {
				return true
			}
		}
	}
	return false
}

// looksLikeBot matches the conventional GitHub bot suffix, e.g. `renovate[bot]`.
func looksLikeBot(s string) bool {
	return strings.HasSuffix(s, "[bot]")
}

// Snapshot holds snapshot-release settings (shared @changesets key).
type Snapshot struct {
	UseCalculatedVersion bool   `json:"useCalculatedVersion,omitempty"`
	PrereleaseTemplate   string `json:"prereleaseTemplate,omitempty"`
}

// Config is the parsed .changeset/config.json.
//
// Changelog is kept as json.RawMessage because @changesets allows three shapes:
// false, a string name, or a [name, options] tuple. The changelog package
// interprets it. Format is likewise raw (false | "native" | "prettier" | ...).
type Config struct {
	BaseBranch                 string                     `json:"baseBranch,omitempty"`
	Access                     string                     `json:"access,omitempty"`
	Ignore                     []string                   `json:"ignore,omitempty"`
	Fixed                      [][]string                 `json:"fixed,omitempty"`
	Linked                     [][]string                 `json:"linked,omitempty"`
	UpdateInternalDependencies UpdateInternalDependencies `json:"updateInternalDependencies,omitempty"`
	Snapshot                   Snapshot                   `json:"snapshot,omitempty"`

	// PrivatePackages is @changesets' `privatePackages`: whether private
	// packages are versioned and tagged. Unset means neither (v3's default), and
	// such a package is treated as ignored — see MarkPrivate.
	PrivatePackages *PrivatePackages `json:"privatePackages,omitempty"`
	// private holds the private packages MarkPrivate found; unversioned is
	// the subset this config does not version. Runtime-only.
	private     map[string]bool
	unversioned map[string]bool

	// VersionStrategy controls how a shared version (e.g. a Directory.Build.props
	// <Version>) is written: "lockstep" (default, also "") moves every inheritor
	// together; "independent" writes an inline version per package, so each
	// versions on its own changesets. Overridable per run with `version --independent`,
	// or per ecosystem with a `versionStrategy` in that ecosystem's block.
	VersionStrategy VersionStrategy `json:"versionStrategy,omitempty"`

	// PerPackageStrategy optionally overrides VersionStrategy for individual
	// packages (keyed by package name). The version/status commands populate it
	// from the per-ecosystem `versionStrategy` blocks before planning; nil means
	// "use VersionStrategy for every package". Runtime-only, never serialized.
	PerPackageStrategy map[string]VersionStrategy `json:"-"`

	// InitialReleases are the packages a run releases for the first time at
	// the version already on disk (`version --release-as <pkg>=<current>`),
	// keyed by name. The planner releases each at that version and cascades
	// nothing from it: its version doesn't move, so nothing depending on it
	// has a range to leave. Runtime-only, never serialized.
	InitialReleases map[string]string `json:"-"`

	// TagTemplate overrides the git tag name for a release. Empty (the default)
	// uses the canonical tag: `<name>@<version>` for a multi-package repo, the
	// module-path `dir/vX.Y.Z` for Go, and — for a single-app repo (exactly one
	// discovered package, non-Go) — the bare `vX.Y.Z`, since there is no sibling
	// name to disambiguate. Set it to e.g. "v${version}" to force that convention
	// anywhere, or to any other shape. Supported placeholders: ${version} and
	// ${name}. Honored consistently by the tag, publish, forge-release, and ${tag}
	// variable paths so the release attaches to the tag that was pushed.
	TagTemplate string `json:"tagTemplate,omitempty"`

	// Format, Changelog, and Commit are raw because their JSON shape is polymorphic.
	Format    json.RawMessage `json:"format,omitempty"`
	Changelog json.RawMessage `json:"changelog,omitempty"`
	Commit    json.RawMessage `json:"commit,omitempty"`

	// ChangelogGroups maps conventional-commit types to a changelog section and
	// the version bump they imply. Configurable; empty falls back to the built-in
	// conventional defaults (see DefaultChangelogGroups).
	ChangelogGroups []ChangelogGroup `json:"changelogGroups,omitempty"`
	// ChangelogScopes is the order scopes appear within a changelog section:
	// the tools this repo wants read first. Scopes left out follow, in
	// alphabetical order; unscoped entries always come last.
	ChangelogScopes []string `json:"changelogScopes,omitempty"`

	// Paths optionally narrows package discovery to these repo-relative roots
	// (globs allowed). Empty means scan the whole repo (minus the usual ignores
	// and .gitignored files).
	Paths []string `json:"paths,omitempty"`

	// Versioning selects where release intent comes from: on-disk changesets
	// (default), conventional commits, or both. Absent/zero is changeset mode —
	// the historical behavior.
	Versioning Versioning `json:"versioning,omitempty"`

	// Contributors configures the changelogen-style "Contributors" section.
	// Absent/disabled means no section (the historical behavior).
	Contributors Contributors `json:"contributors,omitempty"`

	// Issues configures the release `issues` step — commenting on / closing the
	// issues a release resolves. Absent/disabled means the step is a no-op.
	Issues Issues `json:"issues,omitempty"`

	// ForgeRelease shapes the forge releases shiprig makes (`shiprig release`'s
	// release step and `shiprig forge-release`). Absent is one release per
	// package, the historical behavior. It lives here rather than in the release
	// pipeline's config so CI that only reads .changeset/config.json sees it too.
	ForgeRelease ForgeRelease `json:"forgeRelease,omitempty"`

	// Ecosystems holds per-ecosystem config blocks (dotnet/node/go/...), kept raw
	// so each ecosystem adapter decodes its own settings. This generalizes the
	// C# tool's single `dotnet` block.
	Ecosystems map[string]json.RawMessage `json:"-"`

	// raw preserves every top-level key so ecosystem blocks and unknown keys
	// survive a load/inspect cycle.
	raw map[string]json.RawMessage
}

// Default returns a Config with the same defaults as the C# tool.
func Default() *Config {
	return &Config{
		BaseBranch:                 "main",
		Access:                     "restricted",
		Ignore:                     []string{},
		Fixed:                      [][]string{},
		Linked:                     [][]string{},
		UpdateInternalDependencies: UpdatePatch,
		// PrereleaseTemplate left empty by default: the empty-template path joins the
		// non-empty parts ({tag}-{datetime}, or just {datetime} with no tag), which
		// avoids a leading dash when no tag is given. Matches @changesets.
		Snapshot:   Snapshot{},
		Ecosystems: map[string]json.RawMessage{},
		raw:        map[string]json.RawMessage{},
	}
}

// ChangelogGroup maps a conventional-commit type to a changelog section heading
// and the version bump it implies.
type ChangelogGroup struct {
	Type    string `json:"type"`    // "feat", "fix", "perf", ...
	Section string `json:"section"` // "🚀 Enhancements"
	Bump    string `json:"bump"`    // "major" | "minor" | "patch"
}

// DefaultChangelogGroups is the built-in conventional-commit grouping, styled
// after changelogen. A breaking change (a `!` on the type) always maps to major
// and the "Breaking Changes" section regardless of the base type.
var DefaultChangelogGroups = []ChangelogGroup{
	{Type: "feat", Section: "🚀 Enhancements", Bump: "minor"},
	{Type: "fix", Section: "🩹 Fixes", Bump: "patch"},
	{Type: "perf", Section: "🔥 Performance", Bump: "patch"},
	{Type: "refactor", Section: "💅 Refactors", Bump: "patch"},
	{Type: "docs", Section: "📖 Documentation", Bump: "patch"},
	{Type: "build", Section: "📦 Build", Bump: "patch"},
	{Type: "test", Section: "✅ Tests", Bump: "patch"},
	{Type: "chore", Section: "🏡 Chore", Bump: "patch"},
}

// BreakingGroup is the section/bump used for a breaking change (type suffixed `!`).
var BreakingGroup = ChangelogGroup{Type: "breaking", Section: "💥 Breaking Changes", Bump: "major"}

// Groups returns the configured changelog groups, or the conventional defaults.
func (c *Config) Groups() []ChangelogGroup {
	if len(c.ChangelogGroups) > 0 {
		return c.ChangelogGroups
	}
	return DefaultChangelogGroups
}

// Scopes returns the configured scope order, empty when the repo has not asked
// for one — in which case scopes sort alphabetically.
func (c *Config) Scopes() []string { return c.ChangelogScopes }

// Known top-level keys that are NOT per-ecosystem blocks.
var sharedKeys = map[string]bool{
	"$schema": true, "baseBranch": true, "access": true, "ignore": true,
	"fixed": true, "linked": true, "updateInternalDependencies": true,
	"changelogScopes": true,
	"snapshot":        true, "format": true, "changelog": true, "commit": true,
	"privatePackages": true, "changelogGroups": true, "paths": true,
	"versioning": true, "contributors": true, "issues": true,
	"forgeRelease": true,
	// Cross-tool keys, ignored by changerig: a `release` key carries the shiprig
	// pipeline in a unified file; a `changeset` key carries this config in a
	// release-primary file. Listed here so they're not mis-read as ecosystem
	// blocks.
	"release": true, "changeset": true,
}

// Issues configures the release `issues` step. A reference like `#123` in the
// released commit range can be commented on and/or closed (when introduced with
// a closing keyword like "fixes #123"). Forge-native for now (GitHub); Jira is a
// planned follow-up.
type Issues struct {
	// Enabled turns the step on; when false the step is a no-op.
	Enabled bool `json:"enabled,omitempty"`
	// Comment is the comment body template posted on each referenced issue;
	// `{{version}}` expands to the released versions. Empty ⇒ no comment.
	Comment string `json:"comment,omitempty"`
	// Close closes issues referenced with a closing keyword.
	Close bool `json:"close,omitempty"`
}

// Forge release modes.
const (
	ForgeReleasePerPackage = "per-package"
	ForgeReleaseCombined   = "combined"
)

// ForgeRelease configures how forge releases are cut. Mode "per-package" (the
// default) makes one release per released package, tagged with its own tag.
// Mode "combined" makes ONE release for everything released at the release
// commit, under Tag and Name. Both are templates whose only placeholder is
// ${version}, the version the released packages share.
type ForgeRelease struct {
	Mode string `json:"mode,omitempty"`
	// Name is the combined release's title; empty uses the rendered tag.
	Name string `json:"name,omitempty"`
	// Tag is the combined release's git tag; empty is "v${version}".
	Tag string `json:"tag,omitempty"`
}

// DefaultForgeReleaseTag is the combined release's tag when none is set.
const DefaultForgeReleaseTag = "v${version}"

// Validate reports a mode it does not know, so a typo is loud rather than read
// as the per-package default, and, in combined mode, a template with a
// placeholder other than ${version} or a tag that can't be a git tag. It runs
// before anything is published, so a bad template stops a release up front
// rather than after the registries have it.
func (f ForgeRelease) Validate() error {
	switch f.Mode {
	case "", ForgeReleasePerPackage:
		return nil
	case ForgeReleaseCombined:
	default:
		return fmt.Errorf("forgeRelease.mode %q: want %q or %q", f.Mode, ForgeReleasePerPackage, ForgeReleaseCombined)
	}
	for _, field := range []struct{ name, value string }{{"tag", f.Tag}, {"name", f.Name}} {
		for _, m := range placeholderPattern.FindAllStringSubmatch(field.value, -1) {
			if m[1] != "version" {
				return fmt.Errorf("forgeRelease.%s %q: unknown placeholder ${%s}; the only one is ${version}", field.name, field.value, m[1])
			}
		}
	}
	if tag, _ := f.Render("1.2.3"); !validTagName(tag) {
		return fmt.Errorf("forgeRelease.tag %q: renders %q, which is not a valid git tag name", f.TagTemplate(), tag)
	}
	return nil
}

var placeholderPattern = regexp.MustCompile(`\$\{([^}]*)\}`)

// validTagName applies git's ref-name rules (git check-ref-format) to a tag.
func validTagName(tag string) bool {
	if tag == "" || tag == "@" || strings.Contains(tag, "..") || strings.Contains(tag, "@{") ||
		strings.Contains(tag, "//") || strings.HasPrefix(tag, "-") || strings.HasPrefix(tag, "/") ||
		strings.HasSuffix(tag, "/") || strings.HasSuffix(tag, ".") || strings.HasSuffix(tag, ".lock") {
		return false
	}
	for _, r := range tag {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(" ~^:?*[\\", r) {
			return false
		}
	}
	for _, part := range strings.Split(tag, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

// Combined reports whether one release per version is configured.
func (f ForgeRelease) Combined() bool { return f.Mode == ForgeReleaseCombined }

// TagTemplate is the configured tag template, or the default.
func (f ForgeRelease) TagTemplate() string {
	if t := strings.TrimSpace(f.Tag); t != "" {
		return t
	}
	return DefaultForgeReleaseTag
}

// UsesVersion reports whether the tag or name template needs the shared
// version, which then has to exist.
func (f ForgeRelease) UsesVersion() bool {
	return strings.Contains(f.TagTemplate(), "${version}") || strings.Contains(f.Name, "${version}")
}

// Render returns the combined release's tag and name for version.
func (f ForgeRelease) Render(version string) (tag, name string) {
	r := strings.NewReplacer("${version}", version)
	tag = r.Replace(f.TagTemplate())
	name = tag
	if strings.TrimSpace(f.Name) != "" {
		name = r.Replace(f.Name)
	}
	return tag, name
}

// Parse decodes config bytes, applying defaults and bucketing unknown
// object-valued keys as ecosystem blocks. Comments and trailing commas are
// tolerated (JSONC), keeping .changeset/config.json consistent with the other
// rigsmith config files (.rig.json, release.jsonc).
func Parse(data []byte) (*Config, error) {
	cfg := Default()

	// Strip JSONC (comments/trailing commas) once, then decode the cleaned bytes
	// twice: into the typed config and into the raw map (for ecosystem blocks).
	clean := jsonc.Strip(data)
	if err := json.Unmarshal(clean, cfg); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	// Re-decode into the raw map to capture ecosystem blocks + unknown keys.
	if err := json.Unmarshal(clean, &cfg.raw); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	for k, v := range cfg.raw {
		if sharedKeys[k] {
			continue
		}
		// Treat any non-shared key as an ecosystem block. Adapters look themselves
		// up by id; foreign keys are simply ignored by everyone.
		cfg.Ecosystems[k] = v
	}
	return cfg, nil
}

// Load resolves and parses the changeset config for the repo whose changeset
// dir is changesetDir. The config may live at .changeset/{config,changerig}.{jsonc,json},
// ./changerig.{jsonc,json}, a "changerig"/"changeset" key in .rig.json, or
// the SHIPRIG_CONFIG variable — at most one (SHIPRIG_CONFIG_DEFAULT fills in
// when there is none). None returns fs.ErrNotExist (callers fall back to defaults); more
// than one is an error naming each, so a misconfiguration is loud, not guessed.
func Load(changesetDir string) (*Config, error) {
	cfg, _, err := LoadSource(changesetDir)
	return cfg, err
}

// LoadSource is Load, also returning the source the config was resolved from.
func LoadSource(changesetDir string) (*Config, *cfgfind.Source, error) {
	src, err := cfgfind.Find(Spec(changesetDir))
	if err != nil {
		return nil, nil, err
	}
	if src == nil {
		return nil, nil, fs.ErrNotExist
	}
	cfg, err := ParseResolved(src)
	if err != nil {
		return nil, nil, err
	}
	return cfg, src, nil
}

// ParseResolved parses a resolved source, naming it in the error when it is an
// environment variable.
func ParseResolved(src *cfgfind.Source) (*Config, error) {
	cfg, err := Parse(src.Data)
	if err != nil && src.Env != "" {
		// A file's name is in the user's hands already; a variable's isn't.
		return nil, fmt.Errorf("%s: %w", src.Origin, err)
	}
	return cfg, err
}

// Spec is the changeset config's allowed locations — for the resolver and the
// `config` command (which targets the resolved file). root is the parent of
// changesetDir (always <root>/.changeset).
func Spec(changesetDir string) cfgfind.Spec {
	root := filepath.Dir(changesetDir)
	return cfgfind.Spec{
		Label: "changeset config",
		Probe: []cfgfind.DirNames{
			{Dir: changesetDir, Names: []string{"config", "changerig"}},
			{Dir: root, Names: []string{"changerig"}},
		},
		// Or as a `changeset` key inside the release/shiprig file, so one
		// shiprig.jsonc can carry both configs (pipeline at top level, changeset
		// nested) — the mirror of the release resolver reading a `release` key
		// from the changeset file.
		Keyed: []cfgfind.KeyedProbe{
			{Dir: changesetDir, Names: []string{"shiprig", "release"}, Keys: []string{"changeset"}},
			{Dir: root, Names: []string{"shiprig", "release"}, Keys: []string{"changeset"}},
		},
		RigPath: filepath.Join(root, ".rig.json"),
		RigKeys: []string{"changerig", "changeset"},
		// Or under the `changeset` key of an environment variable in the
		// shiprig.jsonc shape, for a CI wrapper (shiprig-action) with settings
		// from its workflow file: SHIPRIG_CONFIG is one more source, and
		// SHIPRIG_CONFIG_DEFAULT applies only when there is none — as an empty
		// config even without the key, so setting it at all means "configured".
		Env:        []cfgfind.EnvProbe{{Var: EnvConfig, Keys: []string{"changeset"}, BaseDir: root}},
		DefaultEnv: []cfgfind.EnvProbe{{Var: EnvConfigDefault, Keys: []string{"changeset"}, BaseDir: root, AbsentAsEmpty: true}},
	}
}

// The environment variables that may carry shiprig's config inline, in the
// unified shiprig.jsonc shape: the release pipeline at the top level, the
// changeset config under a `changeset` key.
const (
	EnvConfig        = "SHIPRIG_CONFIG"
	EnvConfigDefault = "SHIPRIG_CONFIG_DEFAULT"
)

// ChangelogSpec interprets the polymorphic `changelog` config value and returns
// the generator id: false/null/absent → "default"; a string → that string; a
// [name, options] tuple → name. Options handling is the generator's concern.
// @changesets' own default module, "@changesets/cli/changelog" (what
// `changeset init` writes), is the built-in default too: it's a module name,
// not a command to run.
func (c *Config) ChangelogSpec() string {
	if spec := c.changelogSpec(); spec != canonDefaultChangelog {
		return spec
	}
	return "default"
}

// canonDefaultChangelog is @changesets' default changelog module.
const canonDefaultChangelog = "@changesets/cli/changelog"

func (c *Config) changelogSpec() string {
	raw := bytesTrim(c.Changelog)
	if len(raw) == 0 || string(raw) == "false" || string(raw) == "null" {
		return "default"
	}
	// String form.
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if s == "" {
			return "default"
		}
		return s
	}
	// [name, options] tuple.
	var tuple []json.RawMessage
	if err := json.Unmarshal(raw, &tuple); err == nil && len(tuple) > 0 {
		var name string
		if json.Unmarshal(tuple[0], &name) == nil && name != "" {
			return name
		}
	}
	return "default"
}

// ChangelogOptions returns the options object of a `[name, options]`
// `changelog` tuple, verbatim, for the generator to interpret (as @changesets
// hands it to getReleaseLine); nil for any other shape, or a null options
// element.
func (c *Config) ChangelogOptions() json.RawMessage {
	var tuple []json.RawMessage
	if err := json.Unmarshal(bytesTrim(c.Changelog), &tuple); err != nil || len(tuple) < 2 {
		return nil
	}
	if opts := bytesTrim(tuple[1]); len(opts) > 0 && string(opts) != "null" {
		return opts
	}
	return nil
}

// CommitEnabled interprets the polymorphic `commit` value (mirroring
// @changesets): false/null/absent → false; true → true; a [resolver, options]
// tuple → true (the run auto-commits; rigsmith uses its default message, the
// custom-resolver options are not consulted). Any other shape is false.
func (c *Config) CommitEnabled() bool {
	raw := bytesTrim(c.Commit)
	switch {
	case len(raw) == 0, string(raw) == "false", string(raw) == "null":
		return false
	case string(raw) == "true":
		return true
	case raw[0] == '[':
		// [resolver, options] — a configured resolver means "commit".
		var tuple []json.RawMessage
		if err := json.Unmarshal(raw, &tuple); err == nil && len(tuple) > 0 {
			return true
		}
	}
	return false
}

// FormatCommand returns the custom formatter command when `format` is an
// array of strings — the escape hatch for tools the built-in table doesn't
// know: `"format": ["myfmt", "--write"]` runs that argv with the touched
// changelog paths appended, exactly as written (no package-manager wrapping —
// spell out `["pnpm", "exec", ...]` if that's what you want). ok=false for
// every other shape, including arrays holding non-strings.
func (c *Config) FormatCommand() (argv []string, ok bool) {
	raw := bytesTrim(c.Format)
	if len(raw) == 0 || raw[0] != '[' {
		return nil, false
	}
	if err := json.Unmarshal(raw, &argv); err != nil || len(argv) == 0 || argv[0] == "" {
		return nil, false
	}
	return argv, true
}

// FormatSpec interprets the polymorphic `format` value and returns the
// formatter name: false/null/absent/"" → "" (disabled); a string → itself;
// true → "true" (mirroring the C# converter — it lands on the
// unknown-formatter warning path rather than silently enabling anything).
// The array form is FormatCommand's; it resolves to "" here.
func (c *Config) FormatSpec() string {
	raw := bytesTrim(c.Format)
	switch {
	case len(raw) == 0, string(raw) == "false", string(raw) == "null":
		return ""
	case string(raw) == "true":
		return "true"
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return ""
}

func bytesTrim(b []byte) []byte {
	i, j := 0, len(b)
	for i < j && (b[i] == ' ' || b[i] == '\t' || b[i] == '\n' || b[i] == '\r') {
		i++
	}
	for j > i && (b[j-1] == ' ' || b[j-1] == '\t' || b[j-1] == '\n' || b[j-1] == '\r') {
		j--
	}
	return b[i:j]
}

// PrivatePackages is the `privatePackages` config. @changesets also accepts a
// bare `false`, meaning neither.
type PrivatePackages struct {
	Version bool `json:"version"`
	Tag     bool `json:"tag"`
}

// UnmarshalJSON accepts `false` as well as the object form. A bare `true` is
// an error, as in @changesets: it is not clear which of the two it means.
func (p *PrivatePackages) UnmarshalJSON(b []byte) error {
	var flag bool
	if err := json.Unmarshal(b, &flag); err == nil {
		if flag {
			return errors.New(`privatePackages: true is not valid; use false or { "version": …, "tag": … }`)
		}
		*p = PrivatePackages{}
		return nil
	}
	type plain PrivatePackages
	return json.Unmarshal(b, (*plain)(p))
}

// VersionsPrivate reports whether private packages are versioned.
func (c *Config) VersionsPrivate() bool {
	return c.PrivatePackages != nil && c.PrivatePackages.Version
}

// MarkPrivate records the private packages among names. Unless the config
// versions them, IsIgnored then reports them ignored, which is exactly how
// @changesets v3 treats them: never released, a changeset naming one is kept,
// a changeset mixing one with a public package is an error, and a dependent's
// range is still rewritten.
func (c *Config) MarkPrivate(private []string) {
	c.private, c.unversioned = map[string]bool{}, map[string]bool{}
	for _, name := range private {
		c.private[name] = true
		if !c.VersionsPrivate() {
			c.unversioned[name] = true
		}
	}
}

// SkipsTag reports whether name gets no git tag (and so no forge release):
// an ignored package, or a private one unless `privatePackages.tag` is set.
func (c *Config) SkipsTag(name string) bool {
	if c.IsIgnored(name) {
		return true
	}
	return c.private[name] && (c.PrivatePackages == nil || !c.PrivatePackages.Tag)
}

// IsIgnored reports whether the package name matches the `ignore` config (by
// exact name or a '*' glob, e.g. "*Bench" / "Acme.*"), or is a private package
// the config does not version (MarkPrivate). Ignored packages are never
// released, tagged, or published — though their manifest dependency ranges are
// still rewritten (a "none" release).
func (c *Config) IsIgnored(name string) bool {
	return c.unversioned[name] || c.MatchesIgnore(name)
}

// MatchesIgnore reports whether name matches the `ignore` list itself, by
// exact name or glob; unlike IsIgnored, not a private package left out by
// `privatePackages.version`, which no `ignore` entry names.
func (c *Config) MatchesIgnore(name string) bool {
	for _, pat := range c.Ignore {
		if ignoreGlobMatch(pat, name) {
			return true
		}
	}
	return false
}

// ignoreGlobMatch is a minimal glob supporting '*'.
func ignoreGlobMatch(pattern, name string) bool {
	if pattern == name {
		return true
	}
	if !strings.Contains(pattern, "*") {
		return false
	}
	parts := strings.Split(pattern, "*")
	pos := 0
	for i, part := range parts {
		if part == "" {
			continue
		}
		idx := strings.Index(name[pos:], part)
		if idx < 0 {
			return false
		}
		if i == 0 && idx != 0 {
			return false // anchored prefix
		}
		pos += idx + len(part)
	}
	if last := parts[len(parts)-1]; last != "" && !strings.HasSuffix(name, last) {
		return false // anchored suffix
	}
	return true
}

// EcosystemConfig is the generalized per-ecosystem block (keyed by an
// adapter's id: "dotnet"/"node"/"go"/"cargo"), the polyglot replacement for
// net-changesets' single `dotnet` block. Production code reads these via
// EcoConfig: discovery honors SourcePath, publish honors PackageSource, and the
// planner honors VersionStrategy. Unknown keys in a block are ignored.
type EcosystemConfig struct {
	// SourcePath narrows this ecosystem's discovery to a repo-relative root,
	// overriding the top-level `paths` for this ecosystem only (net's
	// `dotnet.sourcePath`).
	SourcePath string `json:"sourcePath,omitempty"`
	// PackageSource overrides the publish feed/registry for this ecosystem
	// (net's `dotnet.packageSource`); empty falls back to the built-in default.
	PackageSource string `json:"packageSource,omitempty"`
	// Auth resolves this ecosystem's registry credential at publish time, as a
	// secret reference: "op://…" (1Password, via `op read`), "env:NAME" (an
	// environment variable), or "cmd:…" (a shell command whose stdout is the
	// token). Empty falls back to the ambient credential the package manager
	// already uses (~/.npmrc, etc.).
	Auth string `json:"auth,omitempty"`
	// OIDC controls trusted publishing via the CI's OIDC identity: "auto"
	// (default — use OIDC when a CI OIDC context is present and no explicit Auth
	// ref is set, else fall back) or "off" (never). Honored by the npm, cargo,
	// and dotnet ecosystems.
	OIDC string `json:"oidc,omitempty"`
	// Provenance controls npm provenance attestation, whatever the publish
	// authenticates with: "auto" (default — attest when running in GitHub
	// Actions with an id-token available), "always" (attest or fail) or "off".
	// Honored by the npm ecosystem.
	Provenance string `json:"provenance,omitempty"`
	// User is the registry account/subject an OIDC exchange requires for some
	// registries — NuGet keys its trusted-publishing token to the policy
	// creator's username — and, for dotnet, the account name sent with the
	// credential when a private feed asks for one on a read. Unused by
	// npm/crates. "env:NAME" reads it from the environment, as `auth` does; read
	// it through EcoUser, which resolves that.
	User string `json:"user,omitempty"`
	// PublishDirs are repo-relative globs naming package directories that do not
	// exist until a build has produced them — binary wrappers generated from
	// release artifacts, rather than sources anyone checked in. Discovery walks
	// the tree and so cannot see them; these are published anyway.
	//
	// They are published, never versioned: whatever generated the directory
	// already stamped the version, and the cascade has no business rewriting a
	// build output. A glob matching nothing is not an error — before the build
	// that writes them, that is the correct state, and a publish that ran too
	// early should say "nothing to publish" rather than fail.
	//
	// Honored by node today, where each match must hold a package.json.
	PublishDirs []string `json:"publishDirs,omitempty"`
	// VersionStrategy overrides the top-level VersionStrategy for this
	// ecosystem's packages (net's `dotnet.versionStrategy`); empty inherits it.
	VersionStrategy VersionStrategy `json:"versionStrategy,omitempty"`
	// Signing configures optional code-signing/notarization for ecosystems that
	// build signed installers (tauri, electron). Absent or disabled means builds
	// are unsigned and need no secrets — the default.
	Signing *SigningConfig `json:"signing,omitempty"`
}

// SigningConfig is the optional `signing` block of a desktop ecosystem. It is
// off unless Enabled is true; when enabled, Env maps the environment variables
// the build tool reads (e.g. APPLE_ID, CSC_LINK, TAURI_SIGNING_PRIVATE_KEY) to a
// secret reference resolved at build time ("op://…", "env:NAME", "cmd:…", or
// "doppler:NAME") —
// the same reference forms as the per-ecosystem `auth` key. Secrets are resolved
// just-in-time and masked; nothing is read unless Enabled.
type SigningConfig struct {
	Enabled bool              `json:"enabled"`
	Env     map[string]string `json:"env,omitempty"`
	// Signers are the post-build signing rules the `sign` step applies to this
	// ecosystem's produced artifacts, matched by file extension — platform-
	// agnostic: a .exe/.msi rule for Windows, a .dmg/.app rule for macOS, etc.
	// Empty means the sign step skips this ecosystem. (Build-time signing — the
	// macOS CSC_*/APPLE_* path electron-builder/Tauri do during packaging — still
	// rides Env; Signers are the separate post-build pass.) Any credentials a
	// signer needs are supplied through Env (e.g. AZURE_* as op://… refs),
	// resolved and masked.
	Signers []Signer `json:"signers,omitempty"`
}

// Signer is one post-build signing rule: it runs over the produced artifacts
// whose extension is in Extensions. The default Tool is "command" (run Command
// once per file, "{file}" → the artifact path), which drives any signer —
// signtool, AzureSignTool, rcodesign, codesign, etc. Tool "azure-trusted-signing"
// is a built-in preset for the dotnet `sign` CLI.
type Signer struct {
	// Extensions this signer matches (case-insensitive, leading dot), e.g.
	// [".exe", ".msi"] or [".dmg", ".app"]. Empty matches nothing.
	Extensions []string `json:"extensions"`
	// Tool selects the signer: "command" (default) runs Command; "azure-trusted-signing"
	// drives the dotnet `sign` CLI from the Azure coordinates below.
	Tool string `json:"tool,omitempty"`
	// Command is an argv run once per matching file with "{file}" replaced by the
	// artifact path. Required (and only used) when Tool is "command".
	Command []string `json:"command,omitempty"`
	// Azure Trusted Signing coordinates (non-secret), used when Tool is
	// azure-trusted-signing.
	Endpoint     string `json:"endpoint,omitempty"`           // e.g. https://wus2.codesigning.azure.net
	Account      string `json:"account,omitempty"`            // Trusted Signing account name
	CertProfile  string `json:"certificateProfile,omitempty"` // certificate profile name
	TimestampURL string `json:"timestampUrl,omitempty"`       // default http://timestamp.acs.microsoft.com
}

// EcoConfig decodes the per-ecosystem block for id into an EcosystemConfig,
// returning the zero value when the block is absent or malformed (config is
// best-effort: a bad block degrades to defaults rather than failing a run).
func (c *Config) EcoConfig(id string) EcosystemConfig {
	var ec EcosystemConfig
	_, _ = c.Ecosystem(id, &ec)
	return ec
}

// EcoUser returns the ecosystem block's `user`, with an "env:NAME" value read
// from the environment — a workflow passes the account name from a secret that
// way. An unset or empty variable is an error naming the key, never an empty
// user sent in its place.
func (c *Config) EcoUser(id string) (string, error) {
	user, err := auth.ResolveEnvValue(strings.TrimSpace(c.EcoConfig(id).User))
	if err != nil {
		return "", fmt.Errorf("%s.user %w", id, err)
	}
	return user, nil
}

// EcoProvenance returns the ecosystem block's `provenance` setting, checked:
// "auto", "always", "off", or "" when unset. EcoConfig can't be trusted with
// it — it drops a decode error, so `"provenance": false` would come back as
// "" and be read as auto, attesting in CI after being told not to. Anything
// but one of the three strings is a config error.
func (c *Config) EcoProvenance(id string) (string, error) {
	var block struct {
		Provenance json.RawMessage `json:"provenance"`
	}
	raw, ok := c.Ecosystems[id]
	if !ok {
		return "", nil
	}
	if err := json.Unmarshal(raw, &block); err != nil {
		return "", fmt.Errorf("config: ecosystem %q: %w", id, err)
	}
	if len(block.Provenance) == 0 || string(block.Provenance) == "null" {
		return "", nil
	}
	var mode string
	if err := json.Unmarshal(block.Provenance, &mode); err == nil {
		switch mode {
		case "auto", "always", "off":
			return mode, nil
		}
	}
	return "", fmt.Errorf("config: %s.provenance is %s: want \"auto\", \"always\" or \"off\"", id, string(block.Provenance))
}

// EcoStrategy returns the per-ecosystem versionStrategy override for id, or ""
// when the block does not set one (the caller falls back to VersionStrategy).
func (c *Config) EcoStrategy(id string) VersionStrategy {
	return c.EcoConfig(id).VersionStrategy
}

// StrategyByPackage builds the planner's PerPackageStrategy map from the
// per-ecosystem versionStrategy blocks. ecoOf maps each package name to its
// ecosystem id; packages whose ecosystem sets no override are omitted (they
// inherit the top-level VersionStrategy).
func (c *Config) StrategyByPackage(ecoOf map[string]string) map[string]VersionStrategy {
	out := map[string]VersionStrategy{}
	for name, id := range ecoOf {
		if s := c.EcoStrategy(id); s != "" {
			out[name] = s
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Ecosystem decodes the named ecosystem block into dst. Returns false if the
// block is absent (dst is left at its defaults).
func (c *Config) Ecosystem(id string, dst any) (bool, error) {
	raw, ok := c.Ecosystems[id]
	if !ok {
		return false, nil
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return false, fmt.Errorf("config: ecosystem %q: %w", id, err)
	}
	return true, nil
}
