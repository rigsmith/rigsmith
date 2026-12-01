package cfgfind

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func spec(root string) Spec {
	cs := filepath.Join(root, ".changeset")
	return Spec{
		Label: "release config",
		Probe: []DirNames{
			{Dir: cs, Names: []string{"release", "shiprig"}},
			{Dir: root, Names: []string{"release", "shiprig"}},
		},
		RigPath: filepath.Join(root, ".rig.json"),
		RigKeys: []string{"shiprig", "release"},
	}
}

func TestFind_NoneUsesDefaults(t *testing.T) {
	src, err := Find(spec(t.TempDir()))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if src != nil {
		t.Fatalf("want nil source (use defaults), got %+v", src)
	}
}

func TestFind_SingleFile(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".changeset"), "release.jsonc", `{"tool":"shiprig"}`)

	src, err := Find(spec(root))
	if err != nil {
		t.Fatal(err)
	}
	if src == nil || !strings.Contains(string(src.Data), "shiprig") {
		t.Fatalf("want the release.jsonc contents, got %+v", src)
	}
	if src.BaseDir != filepath.Join(root, ".changeset") {
		t.Errorf("BaseDir = %q, want the .changeset dir", src.BaseDir)
	}
}

func TestFind_RigKeyInline(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".rig.json", `{
		// a comment, since .rig.json is JSONC
		"shiprig": { "tool": "shiprig" }
	}`)

	src, err := Find(spec(root))
	if err != nil {
		t.Fatal(err)
	}
	if src == nil || !strings.Contains(string(src.Data), `"tool"`) {
		t.Fatalf("want the inline shiprig key, got %+v", src)
	}
	if src.BaseDir != root {
		t.Errorf("BaseDir = %q, want repo root for an inline key", src.BaseDir)
	}
}

// keyedSpec resolves the release config either as a whole file or as a `release`
// key inside config.{jsonc,json} — the unified-file scenario.
func keyedSpec(root string) Spec {
	cs := filepath.Join(root, ".changeset")
	s := spec(root)
	s.Keyed = []KeyedProbe{
		{Dir: cs, Names: []string{"config", "changerig"}, Keys: []string{"release"}},
	}
	return s
}

func TestFind_KeyedInsideOtherFile(t *testing.T) {
	root := t.TempDir()
	cs := filepath.Join(root, ".changeset")
	write(t, cs, "config.json", `{
		"versioning": { "source": "commits" },
		"release": { "tool": "shiprig" }
	}`)

	src, err := Find(keyedSpec(root))
	if err != nil {
		t.Fatal(err)
	}
	if src == nil || !strings.Contains(string(src.Data), `"tool"`) {
		t.Fatalf("want the embedded release key, got %+v", src)
	}
	if src.Path != "" {
		t.Errorf("Path = %q, want empty for a keyed source", src.Path)
	}
	if src.File != filepath.Join(cs, "config.json") {
		t.Errorf("File = %q, want the containing config.json", src.File)
	}
}

func TestFind_KeyedAbsentLeavesWholeFile(t *testing.T) {
	// A config.json with no `release` key must not produce a release candidate,
	// so a standalone release.jsonc resolves cleanly (existing two-file setup).
	root := t.TempDir()
	cs := filepath.Join(root, ".changeset")
	write(t, cs, "config.json", `{ "versioning": { "source": "commits" } }`)
	write(t, cs, "release.jsonc", `{ "tool": "shiprig" }`)

	src, err := Find(keyedSpec(root))
	if err != nil {
		t.Fatalf("two-file setup should resolve cleanly: %v", err)
	}
	if src == nil || src.Path != filepath.Join(cs, "release.jsonc") {
		t.Fatalf("want the standalone release.jsonc, got %+v", src)
	}
}

func TestFind_KeyedAndWholeFileIsAmbiguous(t *testing.T) {
	root := t.TempDir()
	cs := filepath.Join(root, ".changeset")
	write(t, cs, "config.json", `{ "release": { "tool": "a" } }`)
	write(t, cs, "release.jsonc", `{ "tool": "b" }`)

	_, err := Find(keyedSpec(root))
	if err == nil || !strings.Contains(err.Error(), "multiple") {
		t.Fatalf("defining release twice should be a loud error, got %v", err)
	}
}

func TestFind_RigKeyNullSkipped(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".rig.json", `{"shiprig": null, "release": null}`)
	src, err := Find(spec(root))
	if err != nil || src != nil {
		t.Fatalf("null keys should not count: src=%+v err=%v", src, err)
	}
}

func TestFind_AmbiguousAcrossFiles(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".changeset"), "release.jsonc", `{}`)
	write(t, root, "shiprig.json", `{}`)

	_, err := Find(spec(root))
	if err == nil {
		t.Fatal("two config files should be ambiguous")
	}
	for _, want := range []string{"multiple release config", "release.jsonc", "shiprig.json"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err, want)
		}
	}
}

func TestFind_AmbiguousJsonAndJsonc(t *testing.T) {
	root := t.TempDir()
	cs := filepath.Join(root, ".changeset")
	write(t, cs, "release.json", `{}`)
	write(t, cs, "release.jsonc", `{}`)

	if _, err := Find(spec(root)); err == nil {
		t.Fatal("release.json + release.jsonc should be ambiguous, not silently picked")
	}
}

func TestFind_UnreadableFileSurfacesError(t *testing.T) {
	root := t.TempDir()
	// A directory where a config file is expected: os.ReadFile fails with a
	// non-NotExist error, which must surface rather than be skipped.
	if err := os.MkdirAll(filepath.Join(root, ".changeset", "release.jsonc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Find(spec(root)); err == nil {
		t.Fatal("an unreadable config path should surface an error, not fall back to defaults")
	}
}

func TestFind_MalformedRigJSONSurfacesError(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".rig.json", `{ not: valid json `)
	_, err := Find(spec(root))
	if err == nil || !strings.Contains(err.Error(), ".rig.json") {
		t.Fatalf("a malformed .rig.json should surface a parse error naming it: %v", err)
	}
}

func TestFind_AmbiguityHintIsOptional(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".changeset"), "release.jsonc", `{}`)
	write(t, root, "shiprig.json", `{}`)

	s := spec(root)
	s.FlagHint = "--config"
	if _, err := Find(s); err == nil || !strings.Contains(err.Error(), "--config") {
		t.Fatalf("FlagHint should appear in the message: %v", err)
	}
	s.FlagHint = ""
	if _, err := Find(s); err == nil || strings.Contains(err.Error(), "--config") {
		t.Fatalf("no FlagHint → no --config in the message: %v", err)
	}
}

func TestFind_AmbiguousFileAndRigKey(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".changeset"), "release.jsonc", `{}`)
	write(t, root, ".rig.json", `{"shiprig": {}}`)

	_, err := Find(spec(root))
	if err == nil || !strings.Contains(err.Error(), ".rig.json") {
		t.Fatalf("a file + a .rig.json key should be ambiguous and name both: %v", err)
	}
}

// A config file that is a dangling symlink is there but unreadable: loud,
// never "use defaults".
func TestFind_DanglingSymlinkSurfacesError(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".changeset"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, ".changeset", "release.jsonc")
	if err := os.Symlink(filepath.Join(root, "nowhere.jsonc"), link); err != nil {
		t.Skipf("symlinks unavailable here: %v", err)
	}
	if _, err := Find(spec(root)); err == nil || !strings.Contains(err.Error(), "release.jsonc") {
		t.Fatalf("a dangling config symlink should surface an error naming it, got %v", err)
	}
	// The same for a keyed file: a dangling .rig.json is not "no .rig.json".
	other := t.TempDir()
	if err := os.Symlink(filepath.Join(other, "gone.json"), filepath.Join(other, ".rig.json")); err != nil {
		t.Skipf("symlinks unavailable here: %v", err)
	}
	if _, err := Find(spec(other)); err == nil || !strings.Contains(err.Error(), ".rig.json") {
		t.Fatalf("a dangling .rig.json symlink should surface an error naming it, got %v", err)
	}
}

// envSpec is spec plus an environment source and an environment fallback.
func envSpec(root string) Spec {
	s := spec(root)
	s.Env = []EnvProbe{{Var: "CFGFIND_TEST_CONFIG", Except: []string{"changeset"}, BaseDir: root}}
	s.DefaultEnv = []EnvProbe{{Var: "CFGFIND_TEST_DEFAULT", Except: []string{"changeset"}, BaseDir: root}}
	return s
}

// A set variable is the config, with its name as the origin and the root as
// the base for relative refs; an unset or blank one is not a source.
func TestFind_EnvIsASource(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CFGFIND_TEST_CONFIG", `{"tool":"env", /* JSONC */ }`)

	src, err := Find(envSpec(root))
	if err != nil {
		t.Fatal(err)
	}
	if src == nil || !strings.Contains(string(src.Data), `"env"`) {
		t.Fatalf("want the variable's value, got %+v", src)
	}
	if src.Env != "CFGFIND_TEST_CONFIG" || src.Origin != "CFGFIND_TEST_CONFIG" || src.Path != "" || src.File != "" {
		t.Errorf("source = %+v, want an env source with no file", src)
	}
	if src.BaseDir != root {
		t.Errorf("BaseDir = %q, want %q", src.BaseDir, root)
	}

	t.Setenv("CFGFIND_TEST_CONFIG", "  \n")
	if src, err := Find(envSpec(root)); err != nil || src != nil {
		t.Fatalf("a blank variable should not be a source: src=%+v err=%v", src, err)
	}
}

// The variable counts toward "at most one": with a file as well, the error
// names both.
func TestFind_EnvConflictsWithAFile(t *testing.T) {
	for _, where := range []string{"file", "rig key"} {
		t.Run(where, func(t *testing.T) {
			root := t.TempDir()
			if where == "file" {
				write(t, root, "shiprig.json", `{}`)
			} else {
				write(t, root, ".rig.json", `{"release":{}}`)
			}
			t.Setenv("CFGFIND_TEST_CONFIG", `{"tool":"env"}`)

			_, err := Find(envSpec(root))
			if err == nil {
				t.Fatal("want a conflict error")
			}
			for _, want := range []string{"multiple", "CFGFIND_TEST_CONFIG", filepath.Join(root, map[string]string{"file": "shiprig.json", "rig key": ".rig.json"}[where])} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q should name %q", err, want)
				}
			}
		})
	}
}

// A value that isn't a JSON object is loud, and names the variable.
func TestFind_EnvParseErrorNamesTheVariable(t *testing.T) {
	for _, name := range []string{"CFGFIND_TEST_CONFIG", "CFGFIND_TEST_DEFAULT"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, `{"tool":`)
			_, err := Find(envSpec(t.TempDir()))
			if err == nil || !strings.Contains(err.Error(), "parsing "+name) {
				t.Fatalf("err = %v, want a parse error naming %s", err, name)
			}
		})
	}
}

// The fallback applies only when nothing else exists, and never conflicts.
func TestFind_DefaultEnvOnlyWhenNothingElse(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CFGFIND_TEST_DEFAULT", `{"tool":"fallback"}`)

	src, err := Find(envSpec(root))
	if err != nil || src == nil || src.Env != "CFGFIND_TEST_DEFAULT" || src.Origin != "CFGFIND_TEST_DEFAULT" {
		t.Fatalf("alone, the fallback should be used: src=%+v err=%v", src, err)
	}

	t.Setenv("CFGFIND_TEST_CONFIG", `{"tool":"env"}`)
	src, err = Find(envSpec(root))
	if err != nil || src == nil || src.Env != "CFGFIND_TEST_CONFIG" {
		t.Fatalf("the variable should win over the fallback without conflict: src=%+v err=%v", src, err)
	}

	t.Setenv("CFGFIND_TEST_CONFIG", "")
	write(t, root, "release.json", `{"tool":"file"}`)
	src, err = Find(envSpec(root))
	if err != nil || src == nil || src.Path != filepath.Join(root, "release.json") {
		t.Fatalf("a file should win over the fallback without conflict: src=%+v err=%v", src, err)
	}

	// Not even read when it isn't needed: a broken fallback doesn't fail a repo
	// that has its own config.
	t.Setenv("CFGFIND_TEST_DEFAULT", `not json`)
	if _, err := Find(envSpec(root)); err != nil {
		t.Fatalf("an unused fallback should not be parsed: %v", err)
	}
}

// With Keys, the config is a key inside the value, as a KeyedProbe reads one
// inside a file; a value without the key is no source.
func TestFind_EnvKeyed(t *testing.T) {
	root := t.TempDir()
	s := spec(root)
	s.Env = []EnvProbe{{Var: "CFGFIND_TEST_CONFIG", Keys: []string{"changeset"}, BaseDir: root}}

	t.Setenv("CFGFIND_TEST_CONFIG", `{"steps":{}, "changeset":{"baseBranch":"trunk"}}`)
	src, err := Find(s)
	if err != nil || src == nil {
		t.Fatalf("want the keyed value: src=%+v err=%v", src, err)
	}
	if string(src.Data) != `{"baseBranch":"trunk"}` || src.Env != "CFGFIND_TEST_CONFIG" || src.Origin != `CFGFIND_TEST_CONFIG ("changeset" key)` {
		t.Errorf("source = %+v (data %s)", src, src.Data)
	}

	t.Setenv("CFGFIND_TEST_CONFIG", `{"steps":{}}`)
	if src, err := Find(s); err != nil || src != nil {
		t.Fatalf("without the key there is no source: src=%+v err=%v", src, err)
	}
}

// Without Keys, the value is a source only when it has a key of its own: one
// holding just "$schema" and the excepted (other tool's) key is not, so it
// can't conflict with this tool's files.
func TestFind_EnvWholeValueNeedsAKeyOfItsOwn(t *testing.T) {
	root := t.TempDir()
	write(t, root, "release.json", `{"tool":"file"}`)
	for _, val := range []string{`{}`, `{"$schema":"x"}`, `{"$schema":"x", "changeset":{"baseBranch":"main"}}`} {
		t.Setenv("CFGFIND_TEST_CONFIG", val)
		src, err := Find(envSpec(root))
		if err != nil || src == nil || src.Env != "" {
			t.Errorf("%s: want the file, no conflict: src=%+v err=%v", val, src, err)
		}
	}
	t.Setenv("CFGFIND_TEST_CONFIG", `{"changeset":{}, "steps":{}}`)
	if _, err := Find(envSpec(root)); err == nil {
		t.Error("a key of its own makes it a source, which conflicts with the file")
	}
}

// AbsentAsEmpty makes a value without the key an empty config, not no source;
// a value with the key is still that key.
func TestFind_EnvAbsentAsEmpty(t *testing.T) {
	root := t.TempDir()
	s := spec(root)
	s.DefaultEnv = []EnvProbe{{Var: "CFGFIND_TEST_DEFAULT", Keys: []string{"changeset"}, AbsentAsEmpty: true, BaseDir: root}}

	t.Setenv("CFGFIND_TEST_DEFAULT", `{"steps":{}}`)
	src, err := Find(s)
	if err != nil || src == nil || string(src.Data) != "{}" || src.Origin != "CFGFIND_TEST_DEFAULT" {
		t.Fatalf("want an empty config from the variable: src=%+v err=%v", src, err)
	}
	t.Setenv("CFGFIND_TEST_DEFAULT", `{"changeset":{"baseBranch":"trunk"}}`)
	if src, err := Find(s); err != nil || src == nil || string(src.Data) != `{"baseBranch":"trunk"}` {
		t.Fatalf("want the key's value: src=%+v err=%v", src, err)
	}
}
