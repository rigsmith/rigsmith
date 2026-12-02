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

// An absolute Windows path on every platform (filepath.Join("C:", ...) is
// drive-relative on Windows).
var prefix = filepath.FromSlash("C:/Program Files/Git")

// homeDirs are the home directories that exist in the made-up layout.
var homeDirs = []string{"me", "h", "D:home"}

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
	for _, d := range homeDirs {
		dirs[d] = true
	}
	return func(p string) bool { return files[p] }, func(p string) bool { return dirs[p] }
}

// fakeLook is exec.LookPath over the made-up layout: each PATH directory in
// turn, each PATHEXT extension in turn in each.
func fakeLook(env map[string]string, isFile func(string) bool) func() (string, error) {
	return func() (string, error) {
		pathext := env["PATHEXT"]
		if pathext == "" {
			pathext = ".com;.exe;.bat;.cmd"
		}
		for _, dir := range strings.Split(env["PATH"], ";") {
			if dir = strings.Trim(strings.TrimSpace(dir), `"`); dir == "" {
				continue
			}
			for _, ext := range strings.Split(pathext, ";") {
				if p := filepath.Join(dir, "git") + strings.ToLower(strings.TrimSpace(ext)); ext != "" && isFile(p) {
					return p, nil
				}
			}
		}
		return "", exec.ErrNotFound
	}
}

func resolveIn(env map[string]string, windows bool, extra ...string) launch {
	isFile, isDir := fakeFS(extra...)
	return resolve(fakeLook(env, isFile), func(k string) string { return env[k] }, isFile, isDir, windows)
}

func environIn(l launch, env map[string]string) map[string]string {
	got := map[string]string{}
	_, isDir := fakeFS()
	for _, kv := range l.environ(func(k string) string { return env[k] }, isDir) {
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
		"no git on PATH":                         {"PATH": filepath.FromSlash("C:/tools/cmd")},
		"empty PATH":                             {},
		"a git.exe not in cmd or bin":            {"PATH": filepath.Join(prefix, "libexec")},
		"a git.bat ahead of the launcher":        {"PATH": "wrap;" + filepath.Join(prefix, "cmd")},
		"a launcher with no git.exe behind":      {"PATH": filepath.FromSlash("D:/Other/cmd")},
		"a cmd folder with no usr/bin beside it": {"PATH": filepath.FromSlash("E:/Lone/cmd")},
		"a git.cmd PATHEXT puts first":           {"PATH": filepath.Join(prefix, "cmd"), "PATHEXT": ".CMD;.EXE"},
	} {
		t.Run(name, func(t *testing.T) {
			extra := []string{
				filepath.Join(prefix, "libexec", "git.exe"),
				filepath.Join("wrap", "git.bat"),
				filepath.FromSlash("D:/Other/cmd/git.exe"),
				filepath.FromSlash("E:/Lone/cmd/git.exe"),
				filepath.FromSlash("E:/Lone/mingw64/bin/git.exe"),
				filepath.Join(prefix, "cmd", "git.cmd"),
			}
			l := resolveIn(env, true, extra...)
			if l.path != "git" || l.lead != nil || l.environ(func(string) string { return "" }, func(string) bool { return true }) != nil {
				t.Fatalf("got %+v, want plain git", l)
			}
		})
	}
}

// exec.Command("git") refuses a git that only a relative PATH entry reaches
// (exec.ErrDot); naming the real git.exe beside it must not get round that.
func TestResolveLeavesARelativeOrFailedLookupToExec(t *testing.T) {
	rel := filepath.Join("portable", "Git")
	isFile, isDir := fakeFS(filepath.Join(rel, "cmd", "git.exe"), filepath.Join(rel, "mingw64", "bin", "git.exe"))
	relDirs := func(p string) bool { return p == filepath.Join(rel, "usr", "bin") || isDir(p) }
	getenv := func(string) string { return "" }
	for name, look := range map[string]func() (string, error){
		"a launcher through a relative PATH entry": func() (string, error) { return filepath.Join(rel, "cmd", "git.exe"), nil },
		"a lookup exec refuses":                    func() (string, error) { return filepath.Join(prefix, "cmd", "git.exe"), exec.ErrDot },
		"no git at all":                            func() (string, error) { return "", exec.ErrNotFound },
	} {
		if l := resolve(look, getenv, isFile, relDirs, true); l.path != "git" || l.lead != nil {
			t.Fatalf("%s: got %+v, want plain git", name, l)
		}
	}
	// The same layout found through an absolute entry is skipped as usual.
	abs := func() (string, error) { return filepath.Join(prefix, "cmd", "git.exe"), nil }
	if l := resolve(abs, getenv, isFile, isDir, true); l.path != filepath.Join(prefix, "mingw64", "bin", "git.exe") {
		t.Fatalf("absolute launcher: got %+v", l)
	}
}

// git-wrapper.c's HOME: a HOME that is set as it is; else HOMEDRIVE+HOMEPATH
// when it is a directory and not the system directory; else USERPROFILE. Its
// bin goes on PATH only when the home is there.
func TestEnvironHomeFollowsTheLauncher(t *testing.T) {
	sysRoot := filepath.FromSlash("C:/Windows")
	system32 := filepath.Join(sysRoot, "System32")
	homeDirs = append(homeDirs, system32)
	t.Cleanup(func() { homeDirs = homeDirs[:len(homeDirs)-1] })
	l := resolveIn(map[string]string{"PATH": filepath.Join(prefix, "cmd")}, true)
	for name, tc := range map[string]struct {
		env  map[string]string
		want string // the home whose bin leads PATH's tail, "" for none
	}{
		"HOMEDRIVE+HOMEPATH away: USERPROFILE":        {map[string]string{"HOMEDRIVE": `\\roam`, "HOMEPATH": `\away`, "USERPROFILE": "me"}, "me"},
		"HOMEDRIVE+HOMEPATH is System32: USERPROFILE": {map[string]string{"HOMEDRIVE": "C:", "HOMEPATH": string(filepath.Separator) + filepath.Join("Windows", "System32"), "SystemRoot": sysRoot, "USERPROFILE": "me"}, "me"},
		"HOMEDRIVE+HOMEPATH there":                    {map[string]string{"HOMEDRIVE": "D:", "HOMEPATH": "home", "USERPROFILE": "me"}, "D:home"},
		"HOME set is kept":                            {map[string]string{"HOME": "h", "HOMEDRIVE": "D:", "HOMEPATH": "home", "USERPROFILE": "me"}, "h"},
		"a home that is not there adds no bin":        {map[string]string{"USERPROFILE": "gone"}, ""},
	} {
		tc.env["PATH"] = "tail"
		want := strings.Join([]string{filepath.Join(prefix, "mingw64", "bin"), filepath.Join(prefix, "usr", "bin")}, ";")
		if tc.want != "" {
			want += ";" + filepath.Join(tc.want, "bin")
		}
		if got := environIn(l, tc.env)["PATH"]; got != want+";tail" {
			t.Fatalf("%s: PATH = %q, want %q", name, got, want+";tail")
		}
	}
}

// exec.LookPath checks whether NoDefaultCurrentDirectoryInExePath exists,
// whatever its value, so set-but-empty and unset must not share an answer.
func TestLookKeyTellsAnEmptyVariableFromAnUnsetOne(t *testing.T) {
	t.Setenv("NoDefaultCurrentDirectoryInExePath", "")
	empty := lookKey()
	os.Unsetenv("NoDefaultCurrentDirectoryInExePath")
	if unset := lookKey(); unset == empty {
		t.Fatal("NoDefaultCurrentDirectoryInExePath set empty and unset give the same key")
	}
}

// A real git.exe remembered in the launcher's place is used only while it is
// there; plain git is always looked up by exec, so it is always reusable.
func TestStillThereOnlyWhileTheRealGitExists(t *testing.T) {
	env := map[string]string{"PATH": filepath.Join(prefix, "cmd")}
	skipped := resolveIn(env, true)
	isFile, _ := fakeFS()
	if !stillThere(skipped, isFile) {
		t.Fatal("the real git.exe is there, but the launch is not reused")
	}
	gone := func(p string) bool { return p != skipped.path && isFile(p) }
	if stillThere(skipped, gone) {
		t.Fatal("reused a launch whose git.exe has gone")
	}
	if !stillThere(launch{path: "git"}, func(string) bool { return false }) {
		t.Fatal("plain git is not reused")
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
	// Variables naming another repository would send git there instead.
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(name) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_COMMON_DIR":
			continue
		}
		env = append(env, kv)
	}
	git := func(args ...string) {
		t.Helper()
		cmd := Command(args...)
		SetEnv(cmd, env)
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
