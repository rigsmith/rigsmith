package cmdtest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rigsmith/rigsmith/core/changeset"
)

func TestAddResolvedBumps(t *testing.T) {
	for _, tc := range []struct {
		name, typ, override, want string
	}{
		{"custom", "FIX", "", "minor"},
		{"auto", "fix", "auto", "minor"},
		{"unknown", "other", "", "patch"},
		{"explicit", "fix", "major", "major"},
		{"none", "fix", "none", "none"},
		{"breaking override", "feat!", "patch", "patch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := newWorkspace(t)
			cfg := filepath.Join(dir, ".changeset", "config.json")
			writeFile(t, cfg, `{"changelogGroups":[{"type":"fix","section":"Repairs","bump":"minor"}]}`)
			code, out := runChangerig(t, dir, "add", "-t", tc.typ, "--bump", tc.override, "-m", "Repair", "-p", "pkg-a")
			assertExitZero(t, code, out)
			raw := readFile(t, changesetFiles(t, dir)[0])
			assertContains(t, raw, `"pkg-a": `+tc.want)
			assertNotContains(t, raw, ": auto")
			// A subsequent mapping change must not reinterpret the recorded intent.
			writeFile(t, cfg, "{}")
			code, out = runChangerig(t, dir, "status", "--output", "plan.json")
			assertExitZero(t, code, out)
			assertContains(t, readFile(t, filepath.Join(dir, "plan.json")), `"type": "`+tc.want+`"`)
		})
	}
}

func TestFrontmatterReleaseParity(t *testing.T) {
	dir := tempDir(t)
	writeNpmWorkspace(t, dir, map[string]string{"lib": "0.3.0", "app": "1.2.0"})
	writeFile(t, filepath.Join(dir, ".changeset", "config.json"), `{
		"versioning":{"bumpMinorPreMajor":true},
		"changelogGroups":[{"type":"repair","section":"Repairs","bump":"minor"}]
	}`)
	gitInit(t, dir)
	code, out := runShiprig(t, dir, "add", "-p", "lib", "-p", "app", "-m", "feat(api)!: Drop the old API")
	assertExitZero(t, code, out)
	path := changesetFiles(t, dir)[0]
	raw := readFile(t, path)
	assertContains(t, raw, `"lib": major`)
	assertContains(t, raw, `"app": major`)
	code, out = runChangerig(t, dir, "doctor")
	assertExitZero(t, code, out)
	assertContains(t, out, "every pending changeset names a releasable package")

	other := filepath.Join(dir, ".changeset", "repair.md")
	writeFile(t, other, changeset.RenderScoped([]changeset.Release{
		{Name: "app", Bump: changeset.BumpMinor}, {Name: "lib", Bump: changeset.BumpPatch},
	}, "Fix the preview", "repair", "previews", false))
	preview := func() (string, string) {
		t.Helper()
		code, out := runShiprig(t, dir, "status", "--output", "plan.json")
		assertExitZero(t, code, out)
		code, out = runChangerig(t, dir, "version", "--dry-run", "--changelog")
		assertExitZero(t, code, out)
		return readFile(t, filepath.Join(dir, "plan.json")), out
	}
	plan, log := preview()
	for _, want := range []string{"0.4.0", "2.0.0", "Breaking Changes", "api", "Repairs", "previews"} {
		assertContains(t, log, want)
	}
	legacy := "---\ntype: feat!\nscope: api\n\"lib\"\n\"app\"\n---\n\nDrop the old API"
	writeFile(t, path, legacy)
	writeFile(t, other, "---\ntype: repair\nscope: previews\napp: auto\nlib: patch\n---\n\nFix the preview")
	oldPlan, oldLog := preview()
	if oldPlan != plan || oldLog != log {
		t.Errorf("legacy:\n%s\n%s\nnew:\n%s\n%s", oldPlan, oldLog, plan, log)
	}
	if readFile(t, path) != legacy {
		t.Error("preview rewrote a pending changeset")
	}
}

// Opt in to fetching the published parsers. The binaries and normal Go tests
// need neither npm nor Node. The install and its manifest live in t.TempDir.
func TestUpstreamChangesetsParse(t *testing.T) {
	if os.Getenv("RIG_CHANGESETS_INTEROP") != "1" {
		t.Skip("set RIG_CHANGESETS_INTEROP=1 to check against npm")
	}
	dir := newWorkspace(t)
	code, out := runChangerig(t, dir, "add", "-p", "pkg-a", "-m", "fix(previews): Fixed a crash")
	assertExitZero(t, code, out)
	typed := changesetFiles(t, dir)[0]
	code, out = runChangerig(t, dir, "add", "-p", "pkg-a", "--bump", "patch", "--scope", "-", "-m", "Plain")
	assertExitZero(t, code, out)
	files := changesetFiles(t, dir)
	plain := files[0]
	if plain == typed {
		plain = files[1]
	}
	tools := tempDir(t)
	code, out = run(t, "npm", tools, "install", "--prefix", tools, "--ignore-scripts", "--no-audit", "--no-fund",
		"@changesets/parse@1.1.0", "older@npm:@changesets/parse@1.0.0")
	assertExitZero(t, code, out)
	code, out = run(t, "node", tools, "--input-type=module", "--eval", `
		import assert from "node:assert/strict";
		import { readFileSync } from "node:fs";
		import { parseChangesetFile as parse } from "@changesets/parse";
		import { parseChangesetFile as older } from "older";
		const [typed, plain] = process.argv.slice(1).map(path => readFileSync(path, "utf8"));
		const releases = [{ name: "pkg-a", type: "patch" }];
		assert.deepEqual(parse(typed), { releases, summary: "Fixed a crash", metadata: { type: "fix", scope: "previews" } });
		assert.throws(() => older(typed));
		for (const read of [parse, older]) assert.deepEqual(read(plain), { releases, summary: "Plain" });
	`, typed, plain)
	assertExitZero(t, code, out)
}
