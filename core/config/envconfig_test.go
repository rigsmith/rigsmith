package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// SHIPRIG_CONFIG's `changeset` key is the changeset config when it's the only
// one, JSONC and all.
func TestLoadFromShiprigConfig(t *testing.T) {
	cs := filepath.Join(t.TempDir(), ".changeset")
	t.Setenv(EnvConfig, `{
  // from the workflow
  "steps": {},
  "changeset": { "baseBranch": "trunk", },
}`)
	c, err := Load(cs)
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseBranch != "trunk" {
		t.Errorf("baseBranch = %q, want trunk", c.BaseBranch)
	}
}

// Without the `changeset` key SHIPRIG_CONFIG carries no changeset config.
func TestShiprigConfigWithoutChangesetKey(t *testing.T) {
	cs := filepath.Join(t.TempDir(), ".changeset")
	t.Setenv(EnvConfig, `{"steps": {}}`)
	if _, err := Load(cs); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want fs.ErrNotExist", err)
	}
}

// SHIPRIG_CONFIG alongside a changeset config in any of the file locations is
// an error naming both — it is one more source, not an override.
func TestShiprigConfigConflictsWithEveryFileLocation(t *testing.T) {
	locations := map[string]string{
		".changeset/config.json":    `{}`,
		".changeset/config.jsonc":   `{}`,
		".changeset/changerig.json": `{}`,
		"changerig.jsonc":           `{}`,
		".changeset/shiprig.jsonc":  `{"changeset":{}}`,
		".changeset/release.json":   `{"changeset":{}}`,
		"shiprig.jsonc":             `{"changeset":{}}`,
		"release.json":              `{"changeset":{}}`,
		".rig.json (changerig key)": `{"changerig":{}}`,
		".rig.json (changeset key)": `{"changeset":{}}`,
	}
	for loc, body := range locations {
		t.Run(loc, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, strings.Fields(loc)[0])
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv(EnvConfig, `{"changeset":{}}`)
			t.Setenv(EnvConfigDefault, `{}`) // never a party to the conflict

			_, err := Load(filepath.Join(root, ".changeset"))
			if err == nil {
				t.Fatal("want a conflict")
			}
			msg := err.Error()
			if !strings.Contains(msg, "multiple changeset config sources") || !strings.Contains(msg, EnvConfig) || !strings.Contains(msg, path) {
				t.Errorf("error should name %s and %s:\n%s", EnvConfig, path, msg)
			}
			if strings.Contains(msg, EnvConfigDefault) {
				t.Errorf("the fallback should not be named in the conflict:\n%s", msg)
			}
		})
	}
}

// Parse errors name the variable: a value that isn't JSON, and one that is but
// isn't a changeset config.
func TestShiprigConfigErrorsNameTheVariable(t *testing.T) {
	cs := filepath.Join(t.TempDir(), ".changeset")
	for _, val := range []string{`{"changeset":`, `{"changeset": {"baseBranch": 5}}`} {
		t.Setenv(EnvConfig, val)
		if _, err := Load(cs); err == nil || !strings.Contains(err.Error(), EnvConfig) {
			t.Errorf("%s: err = %v, want it to name %s", val, err, EnvConfig)
		}
	}
}

// SHIPRIG_CONFIG_DEFAULT fills in only when there is no changeset config at
// all — and `{}`, with no `changeset` key, is an empty config, not none.
func TestShiprigConfigDefault(t *testing.T) {
	root := t.TempDir()
	cs := filepath.Join(root, ".changeset")

	t.Setenv(EnvConfigDefault, `{}`)
	c, err := Load(cs)
	if err != nil || c.BaseBranch != Default().BaseBranch {
		t.Fatalf("{} should load as the defaults: cfg=%+v err=%v", c, err)
	}

	t.Setenv(EnvConfigDefault, `{"changeset": {"baseBranch": "fallback"}}`)
	if c, err := Load(cs); err != nil || c.BaseBranch != "fallback" {
		t.Fatalf("alone, the fallback applies: cfg=%+v err=%v", c, err)
	}

	if err := os.MkdirAll(cs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cs, "config.json"), []byte(`{"baseBranch": "file"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if c, err := Load(cs); err != nil || c.BaseBranch != "file" {
		t.Fatalf("the repo's file wins without conflict: cfg=%+v err=%v", c, err)
	}

	os.Remove(filepath.Join(cs, "config.json"))
	t.Setenv(EnvConfig, `{"changeset": {"baseBranch": "env"}}`)
	if c, err := Load(cs); err != nil || c.BaseBranch != "env" {
		t.Fatalf("SHIPRIG_CONFIG wins without conflict: cfg=%+v err=%v", c, err)
	}
}

// Neither variable set, nothing on disk: still "no config".
func TestLoadWithoutEnvIsUnchanged(t *testing.T) {
	t.Setenv(EnvConfig, "")
	t.Setenv(EnvConfigDefault, "")
	if _, err := Load(filepath.Join(t.TempDir(), ".changeset")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("err = %v, want fs.ErrNotExist", err)
	}
}
