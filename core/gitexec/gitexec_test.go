package gitexec

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// resolve and environ are pure, so Git for Windows' layout is made up here and
// the tests run on every platform.

var prefix = filepath.Join("C:", "Program Files", "Git")

func fakeFS(extra ...string) (isFile, isDir func(string) bool) {
	files := map[string]bool{
		filepath.Join(prefix, "cmd", "git.exe"):            true,
		filepath.Join(prefix, "bin", "git.exe"):            true,
		filepath.Join(prefix, "mingw64", "bin", "git.exe"): true,
	}
	for _, f := range extra {
		files[f] = true
	}
	dirs := map[string]bool{filepath.Join(prefix, "usr", "bin"): true}
	return func(p string) bool { return files[p] }, func(p string) bool { return dirs[p] }
}

func resolveIn(env map[string]string, windows bool, extra ...string) launch {
	isFile, isDir := fakeFS(extra...)
	return resolve(env["PATH"], func(k string) string { return env[k] }, isFile, isDir, windows)
}

func environIn(l launch, env map[string]string) map[string]string {
	got := map[string]string{}
	for _, kv := range l.environ(func(k string) string { return env[k] }) {
		k, v, _ := strings.Cut(kv, "=")
		got[k] = v
	}
	return got
}

func TestResolveSkipsTheCmdLauncherWithItsEnvironment(t *testing.T) {
	env := map[string]string{"PATH": "sys;" + filepath.Join(prefix, "cmd"), "USERPROFILE": "me"}
	l := resolveIn(env, true)
	if want := filepath.Join(prefix, "mingw64", "bin", "git.exe"); l.path != want {
		t.Fatalf("path = %q, want %q", l.path, want)
	}
	got := environIn(l, env)
	wantPath := strings.Join([]string{filepath.Join(prefix, "mingw64", "bin"), filepath.Join(prefix, "usr", "bin"), filepath.Join("me", "bin"), env["PATH"]}, ";")
	if got["PATH"] != wantPath || got["MSYSTEM"] != "MINGW64" || got["PLINK_PROTOCOL"] != "ssh" {
		t.Fatalf("environ = %v, want PATH %q, MSYSTEM MINGW64, PLINK_PROTOCOL ssh", got, wantPath)
	}
}

func TestResolveSkipsTheBinLauncherAndLeavesSetVariablesAlone(t *testing.T) {
	env := map[string]string{"PATH": filepath.Join(prefix, "bin"), "MSYSTEM": "MINGW64", "PLINK_PROTOCOL": "plink", "HOME": "h", "USERPROFILE": "me"}
	l := resolveIn(env, true)
	if want := filepath.Join(prefix, "mingw64", "bin", "git.exe"); l.path != want {
		t.Fatalf("path = %q, want %q", l.path, want)
	}
	got := environIn(l, env)
	if _, ok := got["MSYSTEM"]; ok {
		t.Fatalf("MSYSTEM overridden: %v", got)
	}
	if _, ok := got["PLINK_PROTOCOL"]; ok {
		t.Fatalf("PLINK_PROTOCOL overridden: %v", got)
	}
	if want := ";" + filepath.Join("h", "bin") + ";" + env["PATH"]; !strings.HasSuffix(got["PATH"], want) {
		t.Fatalf("PATH = %q, want HOME's bin before the old PATH (%q)", got["PATH"], want)
	}
}

func TestEnvironReadsHomeFromHomedriveBeforeUserprofile(t *testing.T) {
	env := map[string]string{"PATH": filepath.Join(prefix, "cmd"), "HOMEDRIVE": "D:", "HOMEPATH": "home", "USERPROFILE": "me"}
	got := environIn(resolveIn(env, true), env)
	if want := filepath.Join("D:home", "bin") + ";"; !strings.Contains(got["PATH"], want) {
		t.Fatalf("PATH = %q, want %q in it", got["PATH"], want)
	}
	delete(env, "USERPROFILE")
	delete(env, "HOMEDRIVE")
	got = environIn(resolveIn(env, true), env)
	if want := strings.Join([]string{filepath.Join(prefix, "mingw64", "bin"), filepath.Join(prefix, "usr", "bin"), env["PATH"]}, ";"); got["PATH"] != want {
		t.Fatalf("with no home, PATH = %q, want %q", got["PATH"], want)
	}
}

func TestEnvironReadsPathForEachSpawn(t *testing.T) {
	// The launcher reads PATH on every call, so a copy taken at the first
	// spawn would hide a later change from git, its hooks and its transports.
	env := map[string]string{"PATH": filepath.Join(prefix, "cmd")}
	l := resolveIn(env, true)
	env["PATH"] = "new;" + filepath.Join(prefix, "cmd")
	if got := environIn(l, env)["PATH"]; !strings.HasSuffix(got, ";"+env["PATH"]) {
		t.Fatalf("PATH = %q, want it to end with the current PATH %q", got, env["PATH"])
	}
}

func TestResolvePrefersTheMsystemAlreadySet(t *testing.T) {
	ucrt := filepath.Join(prefix, "ucrt64", "bin", "git.exe")
	env := map[string]string{"PATH": filepath.Join(prefix, "cmd"), "MSYSTEM": "UCRT64"}
	if l := resolveIn(env, true, ucrt); l.path != ucrt {
		t.Fatalf("path = %q, want %q", l.path, ucrt)
	}
	env["MSYSTEM"] = "CLANG64" // set, but not installed: the first folder that is
	if l := resolveIn(env, true, ucrt); l.path != filepath.Join(prefix, "mingw64", "bin", "git.exe") {
		t.Fatalf("path = %q, want mingw64's", l.path)
	}
}

func TestResolveLeavesAGitThatIsNotTheLauncherAlone(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"the real git.exe itself (no usr/bin beside mingw64)": {"PATH": filepath.Join(prefix, "mingw64", "bin")},
		"no git on PATH":                         {"PATH": filepath.Join("C:", "tools", "cmd")},
		"empty PATH":                             {},
		"a git.exe not in cmd or bin":            {"PATH": filepath.Join(prefix, "libexec")},
		"a git.bat ahead of the launcher":        {"PATH": "wrap;" + filepath.Join(prefix, "cmd")},
		"a launcher with no git.exe behind":      {"PATH": filepath.Join("D:", "Other", "cmd")},
		"a cmd folder with no usr/bin beside it": {"PATH": filepath.Join("E:", "Lone", "cmd")},
		"a git.cmd PATHEXT puts first":           {"PATH": filepath.Join(prefix, "cmd"), "PATHEXT": ".CMD;.EXE"},
	} {
		t.Run(name, func(t *testing.T) {
			extra := []string{
				filepath.Join(prefix, "libexec", "git.exe"),
				filepath.Join("wrap", "git.bat"),
				filepath.Join("D:", "Other", "cmd", "git.exe"),
				filepath.Join("E:", "Lone", "cmd", "git.exe"),
				filepath.Join("E:", "Lone", "mingw64", "bin", "git.exe"),
				filepath.Join(prefix, "cmd", "git.cmd"),
			}
			l := resolveIn(env, true, extra...)
			if l.path != "git" || l.lead != nil || l.environ(func(string) string { return "" }) != nil {
				t.Fatalf("got %+v, want plain git", l)
			}
		})
	}
}

func TestResolveIsPlainGitOffWindows(t *testing.T) {
	env := map[string]string{"PATH": filepath.Join(prefix, "cmd")}
	if l := resolveIn(env, false); l.path != "git" || l.lead != nil {
		t.Fatalf("got %+v, want plain git", l)
	}
}

func TestLookupTakesTheLastAssignment(t *testing.T) {
	get := lookup([]string{"A=1", "B=2", "A=3"})
	if get("A") != "3" || get("B") != "2" || get("C") != "" {
		t.Fatalf("A=%q B=%q C=%q", get("A"), get("B"), get("C"))
	}
	if runtime.GOOS == "windows" && lookup([]string{"Path=x"})("PATH") != "x" {
		t.Fatal("Windows variable names are case-insensitive")
	}
}

func TestCommandsStartGitAndKeepTheirEnvironment(t *testing.T) {
	cmd := CommandContext(context.Background(), "version")
	if runtime.GOOS != "windows" {
		if cmd.Path != mustLookGit(t) || cmd.Env != nil {
			t.Fatalf("off Windows: Path %q Env %v, want plain git with the inherited environment", cmd.Path, cmd.Env)
		}
	}
	SetEnv(cmd, []string{"RIG_GITEXEC_TEST=1"})
	if !slices.Contains(cmd.Env, "RIG_GITEXEC_TEST=1") {
		t.Fatalf("SetEnv dropped the caller's variable: %v", cmd.Env)
	}
	out, err := cmd.Output()
	if err != nil || !strings.HasPrefix(string(out), "git version") {
		t.Fatalf("git version: %q, %v", out, err)
	}
	if other := Program(context.Background(), "go", "version"); filepath.Base(strings.TrimSuffix(other.Path, ".exe")) != "go" {
		t.Fatalf("Program(go) starts %q", other.Path)
	}
}

func mustLookGit(t *testing.T) string {
	t.Helper()
	p, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not on PATH")
	}
	return p
}

// On Windows this is the end-to-end check that the skipped launcher's
// environment is enough: the real git.exe finds sh for a hook.
func TestCommandRunsHooks(t *testing.T) {
	mustLookGit(t)
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := Command(args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	hook := "#!/bin/sh\necho hooked > hooked.txt\n"
	if err := os.WriteFile(filepath.Join(dir, ".git", "hooks", "pre-commit"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	git("-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "x")
	if _, err := os.Stat(filepath.Join(dir, "hooked.txt")); err != nil {
		t.Fatalf("the pre-commit hook did not run: %v", err)
	}
	t.Logf("git started as %s", Command().Path)
}
