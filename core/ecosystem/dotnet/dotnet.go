// Package dotnet implements the .NET ecosystem adapter: it discovers .csproj
// projects, resolves their version (inline or from a shared Directory.Build.props),
// and stamps new versions back into the owning file format-preservingly.
//
// It is a faithful port of net-changesets' CsProjectsRepository +
// ProjectVersionResolver. Like the C# original it parses with regex rather than a
// strict XML reader (namespace-agnostic, format-preserving on write), since the
// only goal is reading/rewriting a handful of well-known elements.
package dotnet

import (
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/rigsmith/rigsmith/core/cmderr"
	"github.com/rigsmith/rigsmith/core/plugin"
	"github.com/rigsmith/rigsmith/core/walkutil"
)

// Adapter is the in-process .NET ecosystem adapter.
type Adapter struct{}

// New returns a .NET adapter.
func New() *Adapter { return &Adapter{} }

var _ plugin.Ecosystem = (*Adapter)(nil)

// propsFileName is the shared props file MSBuild walks ancestors for.
const propsFileName = "Directory.Build.props"

// packagesPropsFileName is the Central Package Management file. A package every
// project takes — MinVer, say — is declared once there as a
// GlobalPackageReference, and no csproj mentions it. Unlike Directory.Build.props
// only the NEAREST one is read: restore imports the first it finds walking up,
// and an outer one is seen only if the nearer file imports it itself.
const packagesPropsFileName = "Directory.Packages.props"

// Element-matching regexes. They are namespace-agnostic and tolerate attributes
// (e.g. Condition) on the element, matching the C# Descendants().LocalName scan.
var (
	versionRe       = regexp.MustCompile(`(?s)(<Version>)(.*?)(</Version>)`)
	versionPrefixRe = regexp.MustCompile(`(?s)(<VersionPrefix>)(.*?)(</VersionPrefix>)`)
	packageIDRe     = regexp.MustCompile(`(?s)<PackageId>(.*?)</PackageId>`)
	isPackableRe    = regexp.MustCompile(`(?s)<IsPackable[^>]*>(.*?)</IsPackable>`)
	// Properties that exist only to describe a NuGet package, and an item marked
	// to go into one. Deliberately none of Title/Authors/Description/Copyright/
	// RepositoryUrl: those are assembly metadata and SourceLink too, and a
	// project that never packs carries them quite legitimately.
	packageMetadataRe = regexp.MustCompile(`<Package(?:ProjectUrl|LicenseExpression|LicenseFile|LicenseUrl|Icon|IconUrl|ReadmeFile|Tags|ReleaseNotes|Description|RequireLicenseAcceptance)\s*>` +
		`|\bPack\s*=\s*"[Tt]rue"`)
	// Microsoft.NET.Test.Sdk marks a project as a test project (IsTestProject),
	// and NuGet's pack targets default a test project's IsPackable to false.
	// Read from the csproj only, where `dotnet new` and every test template
	// put it, and only where it is unconditional: see unconditionalTestSdk.
	testSdkRe = regexp.MustCompile(`<PackageReference[^>]*\bInclude\s*=\s*"Microsoft\.NET\.Test\.Sdk"`)
	// A project whose version is MinVer's to compute says so in one of two
	// ways: the package reference — a PackageReference in the project, or a
	// GlobalPackageReference in a Directory.Packages.props under Central
	// Package Management — or any of the MinVer* properties that tune it
	// (MinVerTagPrefix, MinVerMinimumMajorMinor, …) in a props file.
	minVerRe         = regexp.MustCompile(`<(?:Global)?PackageReference[^>]*\bInclude\s*=\s*"MinVer"|<MinVer[A-Za-z]*[\s>]`)
	projectRefRe     = regexp.MustCompile(`<ProjectReference[^>]*\bInclude\s*=\s*"([^"]*)"`)
	packageRefRe     = regexp.MustCompile(`<PackageReference[^>]*\bInclude\s*=\s*"([^"]*)"`)
	propertyGroupRe  = regexp.MustCompile(`<PropertyGroup[^>]*>`)
	itemGroupRe      = regexp.MustCompile(`<ItemGroup[^>]*>`)
	conditionAttrRe  = regexp.MustCompile(`\bCondition\s*=`)
	conditionValueRe = regexp.MustCompile(`(?s)\bCondition\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	// One MSBuild string predicate on a well-known project property, in the
	// spellings a props file actually uses: the property on its own, wrapped in
	// [System.String]::Copy(...), and with or without a .Replace() normalising
	// separators first.
	pathPredicateRe = regexp.MustCompile(
		`^\$\(\s*(?:\[System\.String\]::Copy\(\s*\$\()?\s*(MSBuildProjectDirectory|MSBuildProjectName)\s*\)?\s*\)?` +
			`(?:\.Replace\((?:'[^']*'|"[^"]*")\s*,\s*(?:'[^']*'|"[^"]*")\))?` +
			`\.(Contains|StartsWith|EndsWith)\(\s*(?:'([^']*)'|"([^"]*)")\s*\)\s*\)$`)
	// An <Import> whose Project names Directory.Packages.props outright. The
	// other way to write it, GetPathOfFileAbove, resolves into a property first
	// and is looked for by name; see importsPackagesPropsAbove.
	packagesImportRe = regexp.MustCompile(`<Import[^>]*\bProject\s*=\s*"[^"]*Directory\.Packages\.props"`)
	// The same for Directory.Build.props, which walks up the same way.
	buildPropsImportRe = regexp.MustCompile(`<Import[^>]*\bProject\s*=\s*"[^"]*Directory\.Build\.props"`)
)

// versionElement records which element holds a project's bumpable number.
type versionElement int

const (
	elemVersion versionElement = iota
	elemVersionPrefix
)

func (e versionElement) tag() string {
	if e == elemVersionPrefix {
		return "VersionPrefix"
	}
	return "Version"
}

// Info returns the .NET adapter's identity and capabilities.
func (a *Adapter) Info() plugin.EcosystemInfo {
	return plugin.EcosystemInfo{
		APIVersion:       plugin.APIVersion,
		ID:               "dotnet",
		DisplayName:      ".NET",
		Capabilities:     []string{plugin.MethodDiscover, plugin.MethodSetVersion, plugin.MethodPublish, plugin.MethodArtifacts, plugin.CapabilityArtifactsProperties, plugin.MethodReleaseInit, plugin.MethodLocalOverlay},
		ManifestPatterns: []string{"*.csproj"},
		DevCommands: map[string][]string{
			plugin.VerbBuild:  {"dotnet", "build"},
			plugin.VerbTest:   {"dotnet", "test"},
			plugin.VerbRun:    {"dotnet", "run"},
			plugin.VerbFormat: {"dotnet", "format"},
			// Roslyn analyzers (e.g. SonarAnalyzer.CSharp, Meziantou.Analyzer)
			// have no standalone CLI; `dotnet format analyzers` runs whatever
			// analyzers the project references. --verify-no-changes makes it a
			// non-mutating check that exits non-zero on findings.
			plugin.VerbLint:     {"dotnet", "format", "analyzers", "--verify-no-changes"},
			plugin.VerbCoverage: {"dotnet", "test", "--collect:XPlat Code Coverage"},
			plugin.VerbInstall:  {"dotnet", "restore"},
			// Frozen restore: --locked-mode fails if it would change packages.lock.json.
			plugin.VerbCI:        {"dotnet", "restore", "--locked-mode"},
			plugin.VerbAdd:       {"dotnet", "add", "package"},
			plugin.VerbUninstall: {"dotnet", "remove", "package"},
			plugin.VerbOutdated:  {"dotnet", "list", "package", "--outdated"},
			plugin.VerbClean:     {"dotnet", "clean"},
			plugin.VerbGlobal:    {"dotnet", "tool", "install", "--global"},
			plugin.VerbDlx:       {"dnx"},
		},
	}
}

// ProjectFileExts are the MSBuild project files a .NET project is found by.
// C# is not the only .NET language, and a repo of F# or VB projects is a .NET
// repo by every other measure.
var ProjectFileExts = []string{".csproj", ".fsproj", ".vbproj"}

// IsProjectFile reports whether name is an MSBuild project file.
//
// Exported because rig's own .NET discovery needs the identical answer: this
// predicate decides whether a repo is .NET at all (Detect, below), and that runs
// as a GATE before discovery. Any disagreement between the two is silent — the
// repo is simply reported as having no projects.
func IsProjectFile(name string) bool {
	for _, ext := range ProjectFileExts {
		if len(name) >= len(ext) && strings.EqualFold(name[len(name)-len(ext):], ext) {
			return true
		}
	}
	return false
}

// SkippedScanDirs are the directories .NET discovery never descends into: build
// output and dependency trees, which hold copies of project files.
//
// `vendor` is deliberately ABSENT, unlike the shared walkutil skip set: a
// vendored *.csproj is a first-class build input in .NET and solutions routinely
// list them, so skipping it would make a repo whose only project is vendored
// look like no .NET repo at all.
var SkippedScanDirs = []string{"bin", "obj", ".git", "node_modules"}

// Detect reports whether any MSBuild project exists under root.
//
// Deliberately not walkutil.Walk: that skips `vendor` for every ecosystem, which
// is right for Go and wrong here (see SkippedScanDirs). Since Detect gates
// whether rig's .NET discovery runs at all, a false negative here hides the
// whole repo — an F#-only or vendored-only project set would report no projects
// rather than the ones it has.
func (a *Adapter) Detect(ctx context.Context, root string) (bool, error) {
	found := false
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return nil // unreadable subtree — detection is best-effort
		}
		if d.IsDir() {
			for _, skip := range SkippedScanDirs {
				if strings.EqualFold(d.Name(), skip) {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if IsProjectFile(d.Name()) {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found, err
}

// Discover walks SourcePath (relative to RepoRoot; default ".") and returns one
// Package per .csproj that declares a version somewhere up its ancestry.
func (a *Adapter) Discover(ctx context.Context, req plugin.DiscoverRequest) (plugin.DiscoverResponse, error) {
	root := req.RepoRoot
	source := req.SourcePath
	if source == "" {
		source = "."
	}
	scanRoot := filepath.Join(root, source)

	var resp plugin.DiscoverResponse
	err := walkutil.Walk(scanRoot, func(path string, d fs.DirEntry) error {
		if !strings.HasSuffix(path, ".csproj") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(content)

		// Resolve the version: inline first, else from an ancestor props file. A
		// project with no version anywhere is skipped (matches the C# original) —
		// unless it is packable all the same, its number computed at build time
		// (MinVer from git tags, a CI-stamped build), or the caller asked for
		// identity rather than release readiness. Either way it comes back with
		// an empty Version: the release records the number it computes for such
		// a package beside the changesets, since the tree holds none.
		resolved, ok := resolveVersion(path, text)
		if !ok {
			if !req.IncludeUnversioned && !packable(path, text) {
				return nil
			}
			resolved = resolvedVersion{}
		} else if !req.IncludeUnversioned && neverPacks(path, text) {
			// A version in the tree is not a package: a test project or sample
			// under a shared Directory.Build.props inherits the release's number
			// like everything else, and says IsPackable false to stay out of it.
			return nil
		}

		name := packageID(text)
		if name == "" {
			name = strings.TrimSuffix(filepath.Base(path), ".csproj")
		}

		pkg := plugin.Package{
			Name:         name,
			Version:      resolved.version,
			Dir:          relTo(root, filepath.Dir(path)),
			ManifestPath: relTo(root, path),
			Dependencies: projectReferences(text),
		}
		if req.IncludeRegistrySiblings {
			pkg.Dependencies = append(pkg.Dependencies, packageReferences(text)...)
		}
		// When the version comes from a shared props file the package's VersionFile
		// differs from its manifest — this is what drives lockstep grouping.
		if resolved.shared {
			pkg.VersionFile = relTo(root, resolved.filePath)
		}
		resp.Packages = append(resp.Packages, pkg)
		return nil
	})
	return resp, err
}

// SetVersion stamps NewVersion into the package's version file (VersionFile when
// set, else ManifestPath), format-preserving. If the element is absent, it is
// inserted into the first <PropertyGroup>.
func (a *Adapter) SetVersion(ctx context.Context, req plugin.SetVersionRequest) error {
	target := req.Package.VersionFile
	if target == "" {
		target = req.Package.ManifestPath
	}
	path := filepath.Join(req.RepoRoot, target)

	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(content)

	// Pick the element already present (Version wins over VersionPrefix, like MSBuild).
	// Scoped to <PropertyGroup> for the same reason as fromText: an <ItemGroup> item's
	// <Version> metadata is not the project's version and must not decide this.
	elem := elemVersion
	if findInPropertyGroup(text, versionRe) == nil && findInPropertyGroup(text, versionPrefixRe) != nil {
		elem = elemVersionPrefix
	}

	updated, err := writeVersion(text, elem, req.NewVersion)
	if err != nil {
		return err
	}
	return os.WriteFile(path, []byte(updated), 0o644)
}

// Publish packs the project and pushes the resulting .nupkg to a NuGet feed.
//
// Idempotency rides on `dotnet nuget push --skip-duplicate`: a version already
// present on the feed is a no-op on the server's side and a zero exit here, so no
// separate registry query is needed. The exit code does not distinguish "pushed"
// from "skipped duplicate", so the output does: an HTTP feed answers a duplicate
// with 409 and NuGet prints "Package '…' already exists at feed '…'." where a
// real push prints "Your package was pushed." (--force-english-output keeps that
// wording independent of the machine's language). A duplicate is reported as
// Skipped, "already on" the feed: reporting it as pushed is how a run that
// re-pushed the last release read as a new one.
//
// Credentials: the API key comes from the NUGET_API_KEY env var when set; when it
// is unset we still run, letting `dotnet` fall back to stored feed credentials.
func (a *Adapter) Publish(ctx context.Context, req plugin.PublishRequest) (plugin.PublishResponse, error) {
	if req.Package.Private {
		return plugin.PublishResponse{Skipped: true, Message: "private"}, nil
	}

	source := req.PackageSource
	if source == "" {
		source = DefaultSource
	}
	// What the messages show: the source with any password in its URL
	// masked. The push itself still gets source as given.
	shown := sourceForDisplay(source)

	// Dry-run packs nothing and pushes nothing, so `--dry-run` needs no
	// toolchain — uniform with the other adapters. It names the push command it
	// would run, source included: a source that doesn't resolve shows here,
	// before a real release fails on it.
	if req.DryRun {
		nupkg := req.ArtifactPath
		verb := "push"
		if nupkg == "" {
			nupkg = req.Package.Name + "." + req.Package.Version + ".nupkg"
			verb = "pack+push"
		}
		return plugin.PublishResponse{
			Published: false,
			Message: fmt.Sprintf("dry-run: would %s %s@%s to %s: dotnet %s",
				verb, req.Package.Name, req.Package.Version, shown, strings.Join(pushArgs(nupkg, shown), " ")),
		}, nil
	}

	// A .nupkg `shiprig pack` built is pushed as it is.
	nupkg := req.ArtifactPath
	if nupkg == "" {
		// Pack into a throwaway directory so the .nupkg never lands in the work tree.
		tmpDir, err := os.MkdirTemp("", "rigsmith-nupkg-*")
		if err != nil {
			return plugin.PublishResponse{}, fmt.Errorf("dotnet publish: mkdir temp: %w", err)
		}
		defer os.RemoveAll(tmpDir)

		manifest := filepath.Join(req.RepoRoot, req.Package.ManifestPath)
		if _, _, err := packRunner(ctx, "", "dotnet", packArgs(manifest, tmpDir, req.Package.Version, nil)...); err != nil {
			return plugin.PublishResponse{}, fmt.Errorf("dotnet pack: %w", err)
		}

		// The PackageId is req.Package.Name and the version is req.Package.Version, so
		// the produced artifact is deterministically named.
		nupkg = filepath.Join(tmpDir, req.Package.Name+"."+req.Package.Version+".nupkg")
	}

	// Resolve the API key. An engine-resolved secret ref or an OIDC-minted key
	// wins; otherwise fall back to NUGET_API_KEY (and, if that is empty, to
	// dotnet's stored feed credentials — the pre-auth-seam behaviour).
	key, authNote, err := nugetAPIKey(ctx, req)
	if err != nil {
		return plugin.PublishResponse{}, fmt.Errorf("dotnet nuget push: %w", err)
	}

	args := pushArgs(nupkg, source)
	if key != "" {
		args = append(args, "--api-key", key)
	}
	stdout, stderr, err := pushRunner(ctx, "", "dotnet", args...)
	if err != nil {
		// dotnet nuget push takes the key, and the source with any credentials
		// in its URL, on argv, so redact both from the error (which echoes the
		// command) before surfacing. The source goes first: a key that also
		// occurs in the URL would otherwise break the match on the whole source.
		return plugin.PublishResponse{}, fmt.Errorf("dotnet nuget push: %s", redact(redactSource(err.Error(), source, shown), key))
	}
	if pushedDuplicate(stdout + stderr) {
		return plugin.PublishResponse{
			Skipped: true,
			Message: fmt.Sprintf("already on %s: nothing pushed", shown) + authNote,
		}, nil
	}

	return plugin.PublishResponse{
		Published: true,
		Message:   fmt.Sprintf("pushed %s@%s to %s", req.Package.Name, req.Package.Version, shown) + authNote,
	}, nil
}

// DefaultSource is where a package is pushed when no packageSource is
// configured: nuget.org's v3 service index, by URL. A source name ("nuget",
// "nuget.org") resolves only on a machine whose NuGet.config registers it under
// that name, and a CI runner often doesn't.
const DefaultSource = "https://api.nuget.org/v3/index.json"

// sourceForDisplay masks the password a source URL may carry
// (https://user:token@…), with the feed code's redactURL, for a message. A
// source name, a folder path or a URL without a password is returned as it is.
func sourceForDisplay(source string) string {
	u, err := url.Parse(source)
	if err != nil || u.User == nil {
		return source
	}
	if _, hasPassword := u.User.Password(); !hasPassword {
		return source
	}
	return redactURL(source)
}

// redactSource replaces source with shown (its sourceForDisplay form) in text,
// then masks the URL's password wherever else it appears, in case the tool
// printed the source in a form of its own: both as written in the URL
// (percent-encoded) and decoded. A source with no password is left as it is.
func redactSource(text, source, shown string) string {
	if shown == source {
		return text
	}
	text = strings.ReplaceAll(text, source, shown)
	if u, err := url.Parse(source); err == nil && u.User != nil {
		if password, ok := u.User.Password(); ok {
			if _, encoded, found := strings.Cut(u.User.String(), ":"); found {
				text = redact(text, encoded)
			}
			text = redact(text, password)
		}
	}
	return text
}

// pushArgs is the `dotnet nuget push` command line for a package, less the API
// key, which Publish appends when it has one.
func pushArgs(nupkg, source string) []string {
	return []string{"nuget", "push", nupkg, "--source", source, "--skip-duplicate", "--force-english-output"}
}

// pushedDuplicate reports whether `dotnet nuget push --skip-duplicate` found the
// version already on the feed rather than pushing it. Measured against a feed
// answering 409: NuGet logs "Conflict …" then "Package '…' already exists at
// feed '…'." and exits 0, without its "Your package was pushed." line. A local
// folder feed can log both lines for a package it did not add, so "already
// exists at feed" alone decides it.
func pushedDuplicate(output string) bool {
	return strings.Contains(output, "already exists at feed")
}

// nugetAPIKey resolves the API key for a push and a short note describing how it
// was obtained. Precedence: an engine-resolved secret ref → an OIDC-minted key
// → NUGET_API_KEY → "" (let dotnet use stored feed credentials).
func nugetAPIKey(ctx context.Context, req plugin.PublishRequest) (key, note string, err error) {
	switch {
	case req.Auth != nil && req.Auth.Token != "":
		note = ""
		if req.Auth.Method == "secret-ref" {
			note = " (auth via secret reference)"
		}
		return req.Auth.Token, note, nil
	case req.OIDC:
		key, err = nugetOIDCKey(ctx, req.OIDCUser)
		if err != nil {
			return "", "", err
		}
		return key, " (auth via OIDC trusted publishing)", nil
	default:
		return os.Getenv("NUGET_API_KEY"), "", nil
	}
}

// redact replaces secret in text with a placeholder (no-op for empty secrets).
func redact(text, secret string) string {
	if strings.TrimSpace(secret) == "" {
		return text
	}
	return strings.ReplaceAll(text, secret, "***")
}

// Artifacts builds the NuGet package (`dotnet pack`) into req.OutputDir. The
// .nupkg is a registry artifact, so it is not attached to the GitHub release by
// default (Attach: false) — it ships to NuGet via Publish.
func (a *Adapter) Artifacts(ctx context.Context, req plugin.ArtifactsRequest) (plugin.ArtifactsResponse, error) {
	if err := req.CheckProperties(a.Info()); err != nil {
		return plugin.ArtifactsResponse{}, err
	}
	for name := range req.Properties {
		if !propertyNameRe.MatchString(name) {
			return plugin.ArtifactsResponse{}, fmt.Errorf("dotnet pack: invalid property name %q", name)
		}
		if (strings.EqualFold(name, "Version") || strings.EqualFold(name, "PackageVersion")) && req.Package.Version != "" {
			return plugin.ArtifactsResponse{}, fmt.Errorf("dotnet pack: Properties must not override Package.Version")
		}
	}
	if req.Package.Private {
		return plugin.ArtifactsResponse{Skipped: true, Message: "private"}, nil
	}
	spec := req.Package.Name + "@" + req.Package.Version
	if req.DryRun {
		return plugin.ArtifactsResponse{Message: fmt.Sprintf("dry-run: would dotnet pack %s", spec)}, nil
	}
	if err := os.MkdirAll(req.OutputDir, 0o755); err != nil {
		return plugin.ArtifactsResponse{}, fmt.Errorf("dotnet pack: mkdir %s: %w", req.OutputDir, err)
	}
	manifest := filepath.Join(req.RepoRoot, req.Package.ManifestPath)
	if _, _, err := packRunner(ctx, req.RepoRoot, "dotnet", packArgs(manifest, req.OutputDir, req.Package.Version, req.Properties)...); err != nil {
		return plugin.ArtifactsResponse{}, fmt.Errorf("dotnet pack: %w", err)
	}
	// dotnet pack names the package <PackageId>.<version>.nupkg; PackageId is the
	// adapter's Name unless Properties supplied an id override. This is a
	// prediction; callers using overrides must observe the output directory.
	nupkg := filepath.Join(req.OutputDir, req.Package.Name+"."+req.Package.Version+".nupkg")
	return plugin.ArtifactsResponse{
		Built:     true,
		Artifacts: []plugin.Artifact{{Path: nupkg, Kind: plugin.ArtifactPackage, Attach: false}},
		Message:   "packed " + spec,
	}, nil
}

// ReleaseInit declares .NET's release prerequisites. With OIDC trusted
// publishing in play (the default), no NUGET_API_KEY is required — instead we
// point the operator at the one-time Trusted Publisher setup, which shiprig
// cannot do for them, and remind them OIDC needs a username. With OIDC off, it
// falls back to declaring NUGET_API_KEY. dotnet pack produces the .nupkg
// natively, so there is no build-config file to scaffold.
func (a *Adapter) ReleaseInit(ctx context.Context, req plugin.ReleaseInitRequest) (plugin.ReleaseInitResponse, error) {
	if req.OIDC {
		return plugin.ReleaseInitResponse{
			Notes: []string{
				"publishes to NuGet.org via OIDC trusted publishing — no NUGET_API_KEY needed",
				"one-time: create a Trusted Publishing policy (nuget.org → account → Trusted Publishing) and set `dotnet.user`, or the NUGET_USER environment variable, to its creator's username",
				"CI must grant `id-token: write`",
				"to use a key instead, set dotnet.oidc=\"off\" and provide NUGET_API_KEY (or dotnet.auth)",
			},
		}, nil
	}
	return plugin.ReleaseInitResponse{
		Tokens: []plugin.TokenSpec{{
			EnvVar: "NUGET_API_KEY",
			For:    "dotnet nuget push",
			URL:    "https://www.nuget.org/account/apikeys",
		}},
		Notes: []string{"publishes to NuGet (set dotnet.oidc + dotnet.user to enable tokenless OIDC publishing)"},
	}, nil
}

// runCmd runs name+args (optionally in dir, "" for the current directory) and
// returns captured stdout/stderr. On a non-zero exit the error wraps whichever
// stream carried the diagnosis (see failureDetail).
func runCmd(ctx context.Context, dir, name string, args ...string) (stdout, stderr string, err error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	var outBuf, errBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err = cmd.Run()
	stdout, stderr = outBuf.String(), errBuf.String()
	if err != nil {
		err = fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, cmderr.Detail(stdout, stderr))
	}
	return stdout, stderr, err
}

// packRunner runs `dotnet pack`; a variable so tests can see the arguments
// without a toolchain.
var packRunner = runCmd

// pushRunner runs `dotnet nuget push`; a variable so tests can see what is
// pushed without a feed.
var pushRunner = runCmd

// packArgs is the `dotnet pack` command line for a project, packing into
// outDir. The version is passed explicitly: the .nupkg is looked for under the
// name the version implies, and a project whose number is computed at build
// time (MinVer from git tags, a CI stamp) would otherwise pack under whatever
// it computed — a file that is not there. A global property on the command
// line is one no target can override, so the release's number wins even
// there; for a project stamped in its manifest it merely repeats the file.
func packArgs(manifest, outDir, version string, properties map[string]string) []string {
	args := []string{"pack", manifest, "-c", "Release", "-o", outDir}
	if version != "" {
		args = append(args, "-p:Version="+version)
	}
	keys := make([]string, 0, len(properties))
	for name := range properties {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	for _, name := range keys {
		args = append(args, "-p:"+name+"="+escapePropertyValue(properties[name]))
	}
	return args
}

var propertyNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)

// exec.Command passes each property as one argv entry on every OS; shell
// quoting would become part of the value. MSBuild still parses separators and
// expressions inside that entry, so escape its metacharacters as literal data.
func escapePropertyValue(value string) string {
	return strings.NewReplacer(
		"%", "%25", ";", "%3B", ",", "%2C", "\"", "%22", "'", "%27",
		"$", "%24", "@", "%40", "(", "%28", ")", "%29", "*", "%2A", "?", "%3F",
	).Replace(value)
}

// resolvedVersion is where a project's version lives and its current value.
type resolvedVersion struct {
	version  string
	filePath string
	element  versionElement
	shared   bool
}

// resolveVersion reads the inline version from a csproj, then falls back to the
// nearest ancestor Directory.Build.props.
func resolveVersion(csprojPath, csprojText string) (resolvedVersion, bool) {
	if rv, ok := fromText(csprojText, csprojPath, false); ok {
		return rv, true
	}
	for _, props := range ancestorPropsFiles(csprojPath) {
		content, err := os.ReadFile(props)
		if err != nil {
			continue
		}
		if rv, ok := fromText(string(content), props, true); ok {
			return rv, true
		}
	}
	return resolvedVersion{}, false
}

// fromText extracts <Version> (preferred) or <VersionPrefix> from a document's text.
//
// Only elements inside a <PropertyGroup> count. MSBuild item metadata is written
// with the same element syntax, so a custom item can legitimately carry its own
// <Version> — Avalite's icon-pack items declare the pack's version that way:
//
//	<ItemGroup>
//	  <IconPack Include="lucide">
//	    <Version>0.2.0</Version>   <-- the icon pack, NOT the project
//
// A document-wide scan reported that as the project's version, and the matching
// write path would then have rewritten the pack's metadata on the next bump.
func fromText(text, filePath string, shared bool) (resolvedVersion, bool) {
	if m := findInPropertyGroup(text, versionRe); m != nil {
		if v := strings.TrimSpace(text[m[4]:m[5]]); v != "" {
			return resolvedVersion{version: v, filePath: filePath, element: elemVersion, shared: shared}, true
		}
	}
	if m := findInPropertyGroup(text, versionPrefixRe); m != nil {
		if v := strings.TrimSpace(text[m[4]:m[5]]); v != "" {
			return resolvedVersion{version: v, filePath: filePath, element: elemVersionPrefix, shared: shared}, true
		}
	}
	return resolvedVersion{}, false
}

// packable reports whether a project with no version in the tree still
// produces a package: it says so (`IsPackable` true, or a `PackageId`, which
// nobody declares for a project that never packs), or it hands its version to
// MinVer — referenced in the project itself, declared globally in the nearest
// Directory.Packages.props, or tuned in a Directory.Build.props.
//
// `IsPackable` is read the way MSBuild assigns it, as far as text allows. The
// files are taken in import order — outermost Directory.Build.props first,
// down to the nearest, the csproj last — and of the UNCONDITIONAL assignments
// (neither the element nor its PropertyGroup carries a Condition) the last one
// wins, as it does in an evaluation. Conditions are not evaluated, so a
// conditional assignment is handled by tolerance instead: a conditional `true`
// anywhere makes the project packable, a conditional `false` is ignored. A
// shared props file commonly sets false for everything and true again under
// `Condition="…Contains('/src/')"`, and the cost of guessing wrong there is
// asymmetric — a false positive is a package listed with no version, a false
// negative is a real package silently left out. So: packable when the last
// unconditional value is true or any conditional one is; not packable when the
// last unconditional value is false and no conditional true exists, whatever
// else is declared; with no `IsPackable` at all, `PackageId` and MinVer decide.
//
// Comments are stripped before any of this is read, so an `IsPackable` or a
// MinVer reference someone commented out does not count as live. The stripping
// stays here, on copies: findInPropertyGroup's offsets are what SetVersion
// splices the new number in at, and stripping would shift them.
func packable(csprojPath, csprojText string) bool {
	texts := projectTexts(csprojPath, csprojText)
	if value, declared := isPackableValue(csprojPath, texts); declared {
		return value
	}
	if unconditionalTestSdk(texts[len(texts)-1]) {
		return false
	}
	for _, text := range texts {
		if packageID(text) != "" || minVerRe.MatchString(text) {
			return true
		}
	}
	// A project that describes the package it produces — its licence, icon,
	// readme, tags — is one, whatever it leaves unsaid about versions. Read from
	// the project itself and not its ancestors: a shared props file carrying
	// repo-wide licence and author metadata says nothing about which of the
	// projects beneath it pack, and reading it as if it did would sweep in the
	// tests sitting alongside them.
	if packageMetadataRe.MatchString(texts[len(texts)-1]) {
		return true
	}
	// Only the nearest Directory.Packages.props is auto-imported; an outer one
	// is shadowed unless the nearer file imports it, so the walk continues
	// upward only while each file says it does.
	for _, props := range ancestorFiles(csprojPath, packagesPropsFileName) {
		content, err := os.ReadFile(props)
		if err != nil {
			break
		}
		text := stripXMLComments(string(content))
		if minVerRe.MatchString(text) {
			return true
		}
		if !importsPackagesPropsAbove(text) {
			break
		}
	}
	return false
}

// neverPacks reports whether a project says it produces no package: its
// IsPackable, read as packable reads it, comes out false, or it is a test
// project left at the SDK's default. It is the opposite of packable only where
// the project says something — a versioned project that is silent about
// packing is still a package, as it always was.
func neverPacks(csprojPath, csprojText string) bool {
	texts := projectTexts(csprojPath, csprojText)
	if value, declared := isPackableValue(csprojPath, texts); declared {
		return !value
	}
	return unconditionalTestSdk(texts[len(texts)-1])
}

// unconditionalTestSdk reports whether a project references
// Microsoft.NET.Test.Sdk with no Condition on the PackageReference or on its
// ItemGroup it is in. A conditional reference decides nothing, since
// conditions are not evaluated here: the project falls through to the other
// rules, and stays a package if they say so, as it did before this rule. The
// text must already have had its comments stripped.
func unconditionalTestSdk(text string) bool {
	for _, m := range testSdkRe.FindAllStringIndex(text, -1) {
		tagEnd := strings.IndexByte(text[m[0]:], '>')
		if tagEnd < 0 {
			tagEnd = len(text) - m[0]
		}
		if conditionAttrRe.MatchString(text[m[0] : m[0]+tagEnd]) {
			continue
		}
		// A PackageReference lives in an ItemGroup, so the last one opened
		// before it is the one it is in.
		if open := itemGroupRe.FindAllString(text[:m[0]], -1); len(open) > 0 && conditionAttrRe.MatchString(open[len(open)-1]) {
			continue
		}
		return true
	}
	return false
}

// projectTexts is the text of each file a project's properties come from, in
// import order — outermost Directory.Build.props first, the csproj last — with
// comments stripped. MSBuild imports only the NEAREST Directory.Build.props; an
// outer one applies only where the file below it imports it, so the walk goes
// up only while each file says it does, as it does for Directory.Packages.props.
func projectTexts(csprojPath, csprojText string) []string {
	var chain []string // nearest first
	for _, props := range ancestorPropsFiles(csprojPath) {
		content, err := os.ReadFile(props)
		if err != nil {
			break
		}
		text := stripXMLComments(string(content))
		chain = append(chain, text)
		if !importsFileAbove(text, propsFileName, buildPropsImportRe) {
			break
		}
	}
	texts := make([]string, 0, len(chain)+1)
	for i := len(chain) - 1; i >= 0; i-- {
		texts = append(texts, chain[i])
	}
	return append(texts, stripXMLComments(csprojText))
}

// isPackableValue is what the IsPackable assignments in texts make of the
// project, by the rule packable documents: true when the last unconditional
// assignment is true or any undecidable one is, false when the last
// unconditional one is false and nothing tolerates it back. declared is false
// when no assignment applies at all.
func isPackableValue(csprojPath string, texts []string) (value, declared bool) {
	var last *bool
	conditionalTrue := false
	for _, text := range texts {
		for _, a := range isPackableAssignments(text) {
			applies, undecided := a.decide(csprojPath)
			if undecided {
				conditionalTrue = conditionalTrue || a.value
				continue
			}
			if !applies {
				continue
			}
			v := a.value
			last = &v
		}
	}
	if conditionalTrue || (last != nil && *last) {
		return true, true
	}
	if last != nil {
		return false, true
	}
	return false, false
}

// importsPackagesPropsAbove reports whether a Directory.Packages.props imports
// the one above it, which is what stops it shadowing an outer file. Detected
// textually, the way continuesWalkUp does for targets: an <Import> whose
// Project names Directory.Packages.props outright, or a
// GetPathOfFileAbove('Directory.Packages.props', …) — usually resolved into a
// property on the line above — together with an <Import>. Where the import
// actually points is not resolved; the next Directory.Packages.props up the
// tree is taken to be the one it means, which is what GetPathOfFileAbove finds
// and what a hand-written `..\Directory.Packages.props` nearly always is. The
// text must already have had its comments stripped.
func importsPackagesPropsAbove(text string) bool {
	return importsFileAbove(text, packagesPropsFileName, packagesImportRe)
}

// importsFileAbove reports whether text imports the file called name from
// further up the tree, by the rule importsPackagesPropsAbove documents:
// importRe (an <Import> naming the file outright) or GetPathOfFileAbove of the
// file together with an <Import>.
func importsFileAbove(text, name string, importRe *regexp.Regexp) bool {
	if importRe.MatchString(text) {
		return true
	}
	if !strings.Contains(text, "GetPathOfFileAbove('"+name+"'") &&
		!strings.Contains(text, `GetPathOfFileAbove("`+name+`"`) {
		return false
	}
	return strings.Contains(text, "<Import")
}

// conditionAttr returns the value of a Condition attribute on a tag.
func conditionAttr(tag string) (string, bool) {
	m := conditionValueRe.FindStringSubmatch(tag)
	if m == nil {
		return "", false
	}
	if m[1] != "" {
		return m[1], true
	}
	return m[2], true
}

// decideCondition evaluates the one family of MSBuild conditions that decides
// whether a project packs and is answerable from the project's path alone:
// a test on MSBuildProjectDirectory or MSBuildProjectName. It is what a shared
// props file uses to say "everything under src/ packs, nothing else does", so
// evaluating it is the difference between listing a repo's two libraries and
// listing its tests and benchmarks alongside them.
//
// Only a single predicate is read, optionally negated. Anything else — a
// comparison, a compound of several, a reference to a property whose value is
// not known here — is left undecided for the caller to be tolerant about.
func decideCondition(cond, csprojPath string) (result bool, ok bool) {
	cond = strings.TrimSpace(cond)
	negated := false
	for strings.HasPrefix(cond, "!") {
		negated = !negated
		cond = strings.TrimSpace(cond[1:])
	}
	m := pathPredicateRe.FindStringSubmatch(cond)
	if m == nil {
		return false, false
	}
	// The whole condition must be the predicate; a compound is not decided here.
	if m[0] != cond {
		return false, false
	}
	subject := m[1]
	method := m[2]
	arg := m[3]
	if arg == "" {
		arg = m[4]
	}

	var value string
	switch subject {
	case "MSBuildProjectDirectory":
		value = filepath.Dir(csprojPath)
	case "MSBuildProjectName":
		value = strings.TrimSuffix(filepath.Base(csprojPath), filepath.Ext(csprojPath))
	default:
		return false, false
	}
	// MSBuild compares the platform's separators; a props file normalises with
	// .Replace('\\','/') so the same rule reads on both. Compare in one form.
	value = filepath.ToSlash(value)
	arg = strings.ReplaceAll(arg, "\\", "/")

	switch method {
	case "Contains":
		result = strings.Contains(value, arg)
	case "StartsWith":
		result = strings.HasPrefix(value, arg)
	case "EndsWith":
		result = strings.HasSuffix(value, arg)
	default:
		return false, false
	}
	if negated {
		result = !result
	}
	return result, true
}

// decide resolves an assignment's conditions against the project path. Several
// conditions (one on the element, one on its group) must all hold, so one that
// is decidably false settles the assignment as not happening — no matter what
// the others are, or which order they were read in. undecided is reported only
// where nothing settles it that way and a condition could not be read.
func (a isPackableAssignment) decide(csprojPath string) (applies bool, undecided bool) {
	sawUndecided := false
	for _, c := range a.conditions {
		result, ok := decideCondition(c, csprojPath)
		if !ok {
			sawUndecided = true
			continue
		}
		if !result {
			// Decidably false settles it whatever the others say, and whichever
			// order they were read in: the assignment cannot happen.
			return false, false
		}
	}
	if sawUndecided {
		return false, true
	}
	return true, false
}

// isPackableAssignment is one <IsPackable> element inside a PropertyGroup:
// its boolean value, and the Conditions on the element and on its group — the
// text of each, so a condition that turns out to be decidable can be decided
// rather than merely noted.
type isPackableAssignment struct {
	value      bool
	conditions []string
}

// isPackableAssignments lists the <IsPackable> assignments in a document, in
// order. One whose value is neither true nor false (a property reference, say)
// is left out.
func isPackableAssignments(text string) []isPackableAssignment {
	groups := propertyGroups(text)
	var out []isPackableAssignment
	for _, m := range isPackableRe.FindAllStringSubmatchIndex(text, -1) {
		for _, g := range groups {
			if m[0] < g.inner[0] || m[1] > g.inner[1] {
				continue
			}
			if v := strings.ToLower(strings.TrimSpace(text[m[2]:m[3]])); v == "true" || v == "false" {
				// The element's own open tag runs from the match start to the
				// start of its value.
				elementTag := text[m[0]:m[2]]
				groupTag := text[g.open[0]:g.open[1]]
				var conditions []string
				for _, tag := range []string{elementTag, groupTag} {
					if c, ok := conditionAttr(tag); ok {
						conditions = append(conditions, c)
					}
				}
				out = append(out, isPackableAssignment{value: v == "true", conditions: conditions})
			}
			break
		}
	}
	return out
}

// propertyGroup locates one <PropertyGroup> block: the [start,end) byte range
// of its open tag, and of the INNER text between the tags.
type propertyGroup struct {
	open, inner [2]int
}

// propertyGroups returns each <PropertyGroup> block in the document.
// PropertyGroups do not nest, so pairing each open tag with the next close tag
// is exact.
func propertyGroups(text string) []propertyGroup {
	var groups []propertyGroup
	for _, open := range propertyGroupRe.FindAllStringIndex(text, -1) {
		// A self-closing <PropertyGroup ... /> contains nothing.
		if open[1] >= 2 && text[open[1]-2] == '/' {
			continue
		}
		rest := text[open[1]:]
		end := strings.Index(rest, "</PropertyGroup>")
		if end < 0 {
			// Unterminated (truncated or malformed file): treat the remainder as the
			// group rather than dropping properties that really are inside one.
			groups = append(groups, propertyGroup{open: [2]int{open[0], open[1]}, inner: [2]int{open[1], len(text)}})
			break
		}
		groups = append(groups, propertyGroup{open: [2]int{open[0], open[1]}, inner: [2]int{open[1], open[1] + end}})
	}
	return groups
}

// propertyGroupSpans returns the [start,end) byte range of the INNER text of each
// <PropertyGroup> block.
func propertyGroupSpans(text string) [][2]int {
	groups := propertyGroups(text)
	spans := make([][2]int, 0, len(groups))
	for _, g := range groups {
		spans = append(spans, g.inner)
	}
	return spans
}

// findInPropertyGroup returns FindStringSubmatchIndex for the first match of re
// lying inside a <PropertyGroup>, or nil when there is none. Read and write share
// it so they always target the same element.
func findInPropertyGroup(text string, re *regexp.Regexp) []int {
	if all := findAllInPropertyGroups(text, re); len(all) > 0 {
		return all[0]
	}
	return nil
}

// findAllInPropertyGroups returns FindStringSubmatchIndex for every match of re
// lying inside a <PropertyGroup>, in document order. A property set in several
// groups — once unconditionally, once again under a Condition — shows up once
// per group.
func findAllInPropertyGroups(text string, re *regexp.Regexp) [][]int {
	spans := propertyGroupSpans(text)
	var out [][]int
	for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
		for _, s := range spans {
			if m[0] >= s[0] && m[1] <= s[1] {
				out = append(out, m)
				break
			}
		}
	}
	return out
}

// ancestorPropsFiles yields existing Directory.Build.props files walking up from
// the csproj's directory, nearest first.
func ancestorPropsFiles(csprojPath string) []string {
	return ancestorFiles(csprojPath, propsFileName)
}

// ancestorFiles yields the existing files called name walking up from the
// csproj's directory to the filesystem root, nearest first — the walk MSBuild
// makes for Directory.Build.props and Directory.Packages.props alike.
func ancestorFiles(csprojPath, name string) []string {
	var out []string
	dir := filepath.Dir(csprojPath)
	for {
		candidate := filepath.Join(dir, name)
		if fi, err := os.Stat(candidate); err == nil && !fi.IsDir() {
			out = append(out, candidate)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return out
}

// packageID returns the <PackageId> value, or "" when absent.
func packageID(text string) string {
	if m := packageIDRe.FindStringSubmatch(text); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// projectReferences extracts the intra-repo dependencies from <ProjectReference
// Include="..."/> elements. .NET project references carry no version range, so
// Range is empty (the cascade treats rangeless deps as always-patch-bump).
func projectReferences(text string) []plugin.Dependency {
	var deps []plugin.Dependency
	for _, m := range projectRefRe.FindAllStringSubmatch(text, -1) {
		include := strings.ReplaceAll(m[1], `\`, "/")
		name := strings.TrimSuffix(filepath.Base(include), ".csproj")
		if name == "" {
			continue
		}
		deps = append(deps, plugin.Dependency{Name: name, Kind: plugin.DepNormal, ProjectPath: include})
	}
	return deps
}

// packageReferences extracts <PackageReference Include="..."/> names, marked as
// reached through the registry.
//
// Most of these are ordinary third-party packages and mean nothing to this repo.
// The caller keeps only the ones naming a package this repo also produces — a
// sibling consumed the way an outside consumer would — which is invisible in a
// ProjectReference-only view and is precisely what a local overlay redirects.
//
// The Include is the package identity, not a path, so unlike a ProjectReference
// there is no file name to strip and no chance of splitting it at a dot.
func packageReferences(text string) []plugin.Dependency {
	var deps []plugin.Dependency
	for _, m := range packageRefRe.FindAllStringSubmatch(text, -1) {
		name := strings.TrimSpace(m[1])
		if name == "" {
			continue
		}
		deps = append(deps, plugin.Dependency{Name: name, Kind: plugin.DepNormal, ViaRegistry: true})
	}
	return deps
}

// writeVersion replaces the element value in place, or inserts the element into
// the first <PropertyGroup> when it is absent.
func writeVersion(text string, elem versionElement, newVersion string) (string, error) {
	tag := elem.tag()
	re := versionRe
	if elem == elemVersionPrefix {
		re = versionPrefixRe
	}
	// Replace only the FIRST matching element INSIDE A PROPERTYGROUP — the same one
	// fromText reads. Two reasons for each half:
	//   • First: a project can declare several <Version> elements under different
	//     <PropertyGroup Condition="..."> blocks; rewriting every one would collapse
	//     the per-condition versions into a single value.
	//   • PropertyGroup-scoped: <ItemGroup> item metadata uses the same element
	//     syntax, so an unscoped match could rewrite a custom item's <Version>
	//     (Avalite's icon packs declare one) and leave the project untouched.
	if loc := findInPropertyGroup(text, re); loc != nil {
		// Group 2 (the value) spans [loc[4], loc[5]); splice literally so the new
		// version is not subject to `$` expansion.
		return text[:loc[4]] + newVersion + text[loc[5]:], nil
	}

	// Absent (an independent override in a project that inherited its version):
	// add it to the first PropertyGroup.
	loc := propertyGroupRe.FindStringIndex(text)
	if loc == nil {
		// No PropertyGroup to attach to; leave the file untouched rather than
		// corrupting it.
		return text, nil
	}
	newline := "\n"
	if strings.Contains(text, "\r\n") {
		newline = "\r\n"
	}
	addition := newline + "    <" + tag + ">" + newVersion + "</" + tag + ">"
	return text[:loc[1]] + addition + text[loc[1]:], nil
}

// relTo returns path relative to root, falling back to path on error.
func relTo(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return rel
}
