package commands

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rigsmith/rigsmith/core/config"
)

// unconfiguredWorkspace is a git repo with one package and no changeset config
// anywhere — what shiprig-action meets in a repo that never ran `init`.
func unconfiguredWorkspace(t *testing.T) string {
	t.Helper()
	t.Setenv(config.EnvConfig, "")
	t.Setenv(config.EnvConfigDefault, "")
	root := t.TempDir()
	writeFileAt(t, filepath.Join(root, "package.json"), "{\n  \"name\": \"@acme/core\",\n  \"version\": \"0.1.0\"\n}\n")
	gitCmd(t, root, "init", "-q", "-b", "main")
	gitCmd(t, root, "add", "-A")
	gitCmd(t, root, "commit", "-q", "-m", "init")
	t.Chdir(root)
	return root
}

func runStatus(t *testing.T) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	cmd := NewStatusCmd()
	cmd.SetContext(context.Background())
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs(nil)
	err := cmd.Execute()
	return buf.String(), err
}

func runConfigPath(t *testing.T) (string, error) {
	t.Helper()
	var out bytes.Buffer
	cmd := NewConfigCmd(nil)
	cmd.SilenceUsage = true // as the real roots do, so a failure leaves stdout empty
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"path"})
	err := cmd.Execute()
	return out.String(), err
}

// Off a terminal, `status` in an unconfigured repo is still "not set up" when
// neither variable is set (go test's stdout is not a terminal).
func TestStatusUnconfiguredStillNotSetUp(t *testing.T) {
	unconfiguredWorkspace(t)
	if _, err := runStatus(t); !errors.Is(err, ErrNotSetUp) {
		t.Fatalf("err = %v, want ErrNotSetUp", err)
	}
}

// SHIPRIG_CONFIG_DEFAULT='{}' — what the action sets when the workflow gives
// no config — makes the same repo initialized, and status plans on defaults.
func TestStatusPlansOnShiprigConfigDefault(t *testing.T) {
	root := unconfiguredWorkspace(t)
	t.Setenv(config.EnvConfigDefault, "{}")

	ws, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	if !ws.Initialized() {
		t.Fatal("SHIPRIG_CONFIG_DEFAULT should make the workspace initialized")
	}
	// No .changeset/ folder at all: nothing to release, not an error.
	out, err := runStatus(t)
	if err != nil {
		t.Fatalf("status: %v\n%s", err, out)
	}
	if !strings.Contains(out, "nothing to release") {
		t.Errorf("status should report an empty plan:\n%s", out)
	}

	// A changeset on disk is planned with the default config.
	writeFileAt(t, filepath.Join(root, ".changeset", "add-thing.md"), "---\n\"@acme/core\": minor\n---\n\nAdd a thing\n")
	out, err = runStatus(t)
	if err != nil {
		t.Fatalf("status: %v\n%s", err, out)
	}
	if !strings.Contains(out, "@acme/core") || !strings.Contains(out, "0.2.0") {
		t.Errorf("status should plan @acme/core to 0.2.0:\n%s", out)
	}
}

// SHIPRIG_CONFIG's changeset half initializes the workspace and is the config.
func TestShiprigConfigInitializes(t *testing.T) {
	unconfiguredWorkspace(t)
	t.Setenv(config.EnvConfig, `{"changeset": {"baseBranch": "trunk"}}`)
	ws, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	if !ws.Initialized() || ws.Config.BaseBranch != "trunk" {
		t.Fatalf("initialized=%v baseBranch=%q, want true, trunk", ws.Initialized(), ws.Config.BaseBranch)
	}
}

// `config path` prints just the variable's name when it is the source, and
// fails on a conflict; `config set` refuses to write for an env source.
func TestConfigPathNamesTheVariable(t *testing.T) {
	root := unconfiguredWorkspace(t)

	t.Setenv(config.EnvConfigDefault, "{}")
	if out, err := runConfigPath(t); err != nil || out != config.EnvConfigDefault+"\n" {
		t.Errorf("path = %q, %v; want %s", out, err, config.EnvConfigDefault)
	}

	t.Setenv(config.EnvConfig, `{"changeset": {}}`)
	if out, err := runConfigPath(t); err != nil || out != config.EnvConfig+"\n" {
		t.Errorf("path = %q, %v; want %s", out, err, config.EnvConfig)
	}
	if _, err := configFile(); err == nil || !strings.Contains(err.Error(), config.EnvConfig+" environment variable") {
		t.Errorf("set/edit should refuse an env source and name it: %v", err)
	}

	writeFileAt(t, filepath.Join(root, ".changeset", "config.json"), `{}`)
	if out, err := runConfigPath(t); err == nil || out != "" {
		t.Errorf("path = %q, %v; want a conflict error and nothing on stdout", out, err)
	}
}

// Only a missing .changeset/ folder is "no changesets" under an env config: a
// dangling symlink beside a valid changeset is still an error, as it is for a
// file-configured repo, rather than silently dropping the valid one.
func TestEnvConfigStillFailsOnAnUnreadableChangeset(t *testing.T) {
	root := unconfiguredWorkspace(t)
	t.Setenv(config.EnvConfigDefault, "{}")
	writeFileAt(t, filepath.Join(root, ".changeset", "add-thing.md"), "---\n\"@acme/core\": minor\n---\n\nAdd a thing\n")
	if err := os.Symlink(filepath.Join(root, "no-such-file.md"), filepath.Join(root, ".changeset", "broken.md")); err != nil {
		t.Skipf("cannot make a symlink here: %v", err)
	}

	out, err := runStatus(t)
	if err == nil || !strings.Contains(err.Error(), "reading changesets") {
		t.Fatalf("err = %v, want a reading-changesets error\n%s", err, out)
	}
}

// `config show --json` names the variable when its changeset half doesn't
// parse, as Load and `config path --json` do.
func TestConfigShowJSONNamesTheVariable(t *testing.T) {
	unconfiguredWorkspace(t)
	t.Setenv(config.EnvConfig, `{"changeset": {"baseBranch": 5}}`)
	cmd := NewConfigCmd(nil)
	cmd.SilenceUsage = true
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"show", "--json"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), config.EnvConfig) || out.Len() != 0 {
		t.Fatalf("stdout %q, err %v; want an error naming %s and nothing on stdout", out.String(), err, config.EnvConfig)
	}
}
