package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rigsmith/rigsmith/core/config"
	"github.com/rigsmith/rigsmith/core/doctor"
	"github.com/rigsmith/rigsmith/internal/changerig/commands"
)

// envWorkspace is a workspace root with an empty .changeset dir and neither
// variable set; files maps root-relative paths to contents.
func envWorkspace(t *testing.T, files map[string]string) (root, cs string) {
	t.Helper()
	t.Setenv(config.EnvConfig, "")
	t.Setenv(config.EnvConfigDefault, "")
	root = t.TempDir()
	cs = filepath.Join(root, ".changeset")
	if err := os.MkdirAll(cs, 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, body := range files {
		if err := os.WriteFile(filepath.Join(root, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root, cs
}

// SHIPRIG_CONFIG's top level is the release config, its step-script files
// resolved against the workspace root.
func TestReleaseConfigFromShiprigConfig(t *testing.T) {
	root, cs := envWorkspace(t, map[string]string{"build.tengo": "// build"})
	t.Setenv(config.EnvConfig, `{
  "tool": "env",
  "steps": { "build": { "script": { "file": "build.tengo" } } },
  "changeset": { "baseBranch": "main" },
}`)
	cfg, err := resolveReleaseConfig(root, cs)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Tool != "env" || cfg.Steps["build"].Script.Code != "// build" {
		t.Errorf("tool=%q build script=%+v", cfg.Tool, cfg.Steps["build"].Script)
	}
}

// Each half conflicts only with its own kind: a changeset-only value leaves a
// repo release.jsonc alone, while top-level keys conflict with it, naming both.
func TestShiprigConfigReleaseHalfConflicts(t *testing.T) {
	root, cs := envWorkspace(t, map[string]string{".changeset/release.jsonc": `{"tool":"file"}`})

	t.Setenv(config.EnvConfig, `{"$schema": "x", "changeset": {}}`)
	if cfg, err := resolveReleaseConfig(root, cs); err != nil || cfg.Tool != "file" {
		t.Fatalf("a changeset-only value should not touch the release config: cfg=%+v err=%v", cfg, err)
	}

	t.Setenv(config.EnvConfig, `{"tool": "env"}`)
	_, err := resolveReleaseConfig(root, cs)
	if err == nil || !strings.Contains(err.Error(), "multiple release config") ||
		!strings.Contains(err.Error(), config.EnvConfig) || !strings.Contains(err.Error(), filepath.Join(cs, "release.jsonc")) {
		t.Fatalf("want a conflict naming %s and the file, got %v", config.EnvConfig, err)
	}
}

// A release half that doesn't parse names the variable.
func TestShiprigConfigReleaseParseError(t *testing.T) {
	root, cs := envWorkspace(t, nil)
	t.Setenv(config.EnvConfig, `{"tool": 5}`)
	if _, err := resolveReleaseConfig(root, cs); err == nil || !strings.Contains(err.Error(), config.EnvConfig) {
		t.Fatalf("err = %v, want it to name %s", err, config.EnvConfig)
	}
}

// SHIPRIG_CONFIG_DEFAULT's release half applies only when it has keys and
// nothing else configures the release, and never conflicts.
func TestShiprigConfigDefaultReleaseHalf(t *testing.T) {
	root, cs := envWorkspace(t, nil)
	t.Setenv(config.EnvConfigDefault, `{"tool": "fallback"}`)
	if cfg, err := resolveReleaseConfig(root, cs); err != nil || cfg.Tool != "fallback" {
		t.Fatalf("alone, the fallback applies: cfg=%+v err=%v", cfg, err)
	}

	if err := os.WriteFile(filepath.Join(root, "shiprig.jsonc"), []byte(`{"tool":"file"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg, err := resolveReleaseConfig(root, cs); err != nil || cfg.Tool != "file" {
		t.Fatalf("the repo's file wins without conflict: cfg=%+v err=%v", cfg, err)
	}
}

func configPathJSON(t *testing.T, root string) (string, error) {
	t.Helper()
	t.Chdir(root)
	var out bytes.Buffer
	cmd := commands.NewConfigCmd(releaseConfigSpec)
	cmd.SilenceUsage = true // as the real roots do, so a failure leaves stdout empty
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"path", "--json"})
	err := cmd.Execute()
	return strings.TrimSpace(out.String()), err
}

// `config path --json` names each half's source — a file, a variable, or null
// — and fails on a conflict, which is what the action's probe relies on.
func TestConfigPathJSON(t *testing.T) {
	root, cs := envWorkspace(t, nil)

	if out, err := configPathJSON(t, root); err != nil || out != `{"changeset":null,"release":null}` {
		t.Errorf("no config: %s, %v", out, err)
	}

	t.Setenv(config.EnvConfigDefault, `{}`)
	if out, err := configPathJSON(t, root); err != nil || out != `{"changeset":"SHIPRIG_CONFIG_DEFAULT","release":null}` {
		t.Errorf("default {}: %s, %v", out, err)
	}

	t.Setenv(config.EnvConfig, `{"tool": "env", "changeset": {}}`)
	if out, err := configPathJSON(t, root); err != nil || out != `{"changeset":"SHIPRIG_CONFIG","release":"SHIPRIG_CONFIG"}` {
		t.Errorf("both halves: %s, %v", out, err)
	}

	t.Setenv(config.EnvConfig, `{"changeset": {}}`)
	release := filepath.Join(cs, "release.jsonc")
	if err := os.WriteFile(release, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	want := `{"changeset":"SHIPRIG_CONFIG","release":"` + release + `"}`
	if out, err := configPathJSON(t, root); err != nil || out != want {
		t.Errorf("changeset half + release file: %s, %v; want %s", out, err, want)
	}

	t.Setenv(config.EnvConfig, `{"tool": "env"}`)
	if out, err := configPathJSON(t, root); err == nil || out != "" {
		t.Errorf("conflict: %q, %v; want an error and nothing on stdout", out, err)
	}

	t.Setenv(config.EnvConfig, `{"tool":`)
	if _, err := configPathJSON(t, root); err == nil || !strings.Contains(err.Error(), config.EnvConfig) {
		t.Errorf("parse error: %v, want it to name %s", err, config.EnvConfig)
	}
}

// doctor's config-layout check is about the repo's files: a config from the
// environment is neither merged nor reported.
func TestConfigLayoutIgnoresEnvSources(t *testing.T) {
	root, cs := envWorkspace(t, map[string]string{".changeset/release.jsonc": `{}`})
	t.Setenv(config.EnvConfig, `{"changeset": {}}`)
	res := configLayoutCheck(&commands.Workspace{Root: root, ChangesetDir: cs})
	if res.Status != doctor.OK || res.Fix != nil {
		t.Errorf("result = %+v, want OK with nothing to merge", res)
	}
}
