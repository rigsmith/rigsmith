// Package gitexec starts git for every rigsmith tool. It is exec.Command with
// one difference, on Windows: where PATH reaches Git for Windows through its
// launcher, it starts the real git.exe behind the launcher instead, so each
// git call costs one process rather than two.
//
// <prefix>\cmd\git.exe (and bin\git.exe) is not git but a launcher: it sets a
// few variables, extends PATH and starts <prefix>\mingw64\bin\git.exe as a
// child. Process creation is what Windows is slow at, and rig starts git
// hundreds of times in one stack command. So this starts the real git.exe and
// sets what the launcher would have (git-wrapper.c's setup_environment):
// MSYSTEM and PLINK_PROTOCOL when unset, and PATH led by the MSYSTEM bin,
// usr\bin (the sh that runs hooks and local transports) and %HOME%\bin.
// Anywhere else, and when no launcher is found, it is plain `git`.
package gitexec

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// Command is exec.Command("git", args...), starting the real git.exe on
// Windows. To give it an environment of its own, use SetEnv rather than
// assigning cmd.Env, which would drop the launcher's variables.
func Command(args ...string) *exec.Cmd {
	return prepare(exec.Command(current().path, args...))
}

// CommandContext is exec.CommandContext(ctx, "git", args...), starting the
// real git.exe on Windows. See Command.
func CommandContext(ctx context.Context, args ...string) *exec.Cmd {
	return prepare(exec.CommandContext(ctx, current().path, args...))
}

// Program is exec.CommandContext for any program, going through
// CommandContext when the program is git: for runners handed a program name
// that is sometimes git.
func Program(ctx context.Context, name string, args ...string) *exec.Cmd {
	if name == "git" {
		return CommandContext(ctx, args...)
	}
	return exec.CommandContext(ctx, name, args...)
}

// SetEnv gives cmd the environment env (nil: this process's), with the
// launcher's variables layered on when cmd starts the real git.exe in the
// launcher's place. Any other command gets env as it is.
func SetEnv(cmd *exec.Cmd, env []string) {
	l := current()
	if l.lead == nil || !strings.EqualFold(filepath.Clean(cmd.Path), l.path) {
		cmd.Env = env
		return
	}
	if env == nil {
		env = os.Environ()
	}
	getenv := lookup(env)
	cmd.Env = append(env[:len(env):len(env)], l.environ(getenv, isDir)...)
}

func prepare(cmd *exec.Cmd) *exec.Cmd {
	if current().lead != nil {
		SetEnv(cmd, nil)
	}
	return cmd
}

// lookup reads a variable from env as the child will see it: the last
// assignment wins, and on Windows names are case-insensitive.
func lookup(env []string) func(string) string {
	return func(key string) string {
		value := ""
		for _, kv := range env {
			k, v, ok := strings.Cut(kv, "=")
			if ok && (k == key || runtime.GOOS == "windows" && strings.EqualFold(k, key)) {
				value = v
			}
		}
		return value
	}
}

// launch is what to start for a git call: path, and when that skips the
// launcher, the MSYSTEM it starts git under and the PATH entries it puts
// first (lead, nil when nothing is skipped). Where git.exe lives is settled
// per PATH; the variables are read again for every spawn (environ), as the
// launcher reads them for every call, so a PATH changed later still reaches
// git, its hooks and its transports.
type launch struct {
	path    string
	msystem string
	lead    []string
}

// environ returns the variables to add for one spawn, given its environment.
func (l launch) environ(getenv func(string) string, isDir func(string) bool) []string {
	if l.lead == nil {
		return nil
	}
	var env []string
	if getenv("MSYSTEM") == "" {
		env = append(env, "MSYSTEM="+l.msystem)
	}
	if getenv("PLINK_PROTOCOL") == "" {
		env = append(env, "PLINK_PROTOCOL=ssh")
	}
	lead := l.lead
	if home := launcherHome(getenv, isDir); home != "" && isDir(home) {
		lead = append(lead[:len(lead):len(lead)], filepath.Join(home, "bin"))
	}
	return append(env, "PATH="+strings.Join(append(lead, getenv("PATH")), pathSeparator))
}

// launcherHome is the HOME the launcher works out when none is set
// (git-wrapper.c): %HOMEDRIVE%%HOMEPATH% when that is a directory and not the
// system directory (a roaming share that is away, a service's profile), and
// %USERPROFILE% otherwise. A HOME that is set is used as it is.
func launcherHome(getenv func(string) string, isDir func(string) bool) string {
	if home := getenv("HOME"); home != "" {
		return home
	}
	if homePath := getenv("HOMEPATH"); homePath != "" {
		if home := getenv("HOMEDRIVE") + homePath; !inSystemDir(home, getenv) && isDir(home) {
			return home
		}
	}
	return getenv("USERPROFILE")
}

// inSystemDir reports whether path is Windows' system directory
// (%SystemRoot%\System32) or inside it.
func inSystemDir(path string, getenv func(string) string) bool {
	root := getenv("SystemRoot")
	if root == "" {
		return false
	}
	system := strings.ToLower(filepath.Clean(filepath.Join(root, "System32")))
	path = strings.ToLower(filepath.Clean(path))
	return path == system || strings.HasPrefix(path, system+string(filepath.Separator))
}

// pathSeparator is Windows' PATH separator, spelled out so the resolution can
// be tested on every platform.
const pathSeparator = ";"

// msystemFolders are Git for Windows' MSYSTEM folders, the one its launcher
// starts git.exe from.
var msystemFolders = []string{"mingw64", "clangarm64", "ucrt64", "clang64", "mingw32"}

// resolve finds what exec starts for `git` (look, exec.LookPath in use) and,
// when that is Git for Windows' launcher, the real git.exe beside it. A lookup
// that fails, exec.ErrDot included, or that finds git through a relative PATH
// entry, is plain `git`, so exec reports and refuses it as it always has. Pure
// over its arguments, so it is tested on every platform.
func resolve(look func() (string, error), getenv func(string) string, isFile, isDir func(string) bool, windows bool) launch {
	plain := launch{path: "git"}
	if !windows {
		return plain
	}
	found, err := look()
	if err != nil || !windowsAbs(found) || !strings.EqualFold(filepath.Ext(found), ".exe") {
		return plain
	}
	launcherDir := filepath.Dir(found)
	if base := strings.ToLower(filepath.Base(launcherDir)); base != "cmd" && base != "bin" {
		return plain
	}
	prefix := filepath.Dir(launcherDir)
	usrBin := filepath.Join(prefix, "usr", "bin")
	if !isDir(usrBin) {
		return plain
	}
	folder := ""
	msystem := getenv("MSYSTEM")
	for _, f := range msystemFolders {
		if strings.EqualFold(f, msystem) && isFile(filepath.Join(prefix, f, "bin", "git.exe")) {
			folder = f
			break
		}
	}
	for _, f := range msystemFolders {
		if folder == "" && isFile(filepath.Join(prefix, f, "bin", "git.exe")) {
			folder = f
		}
	}
	if folder == "" {
		return plain
	}
	return launch{
		path:    filepath.Join(prefix, folder, "bin", "git.exe"),
		msystem: strings.ToUpper(folder),
		lead:    []string{filepath.Join(prefix, folder, "bin"), usrBin},
	}
}

// windowsAbs reports whether p is an absolute Windows path (C:\x, or a UNC
// \\server\share), spelled out so the resolution can be tested on every
// platform.
func windowsAbs(p string) bool {
	if len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
		return true
	}
	return strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//")
}

// resolved remembers the launch for what exec.LookPath's answer depends on,
// resolving again when any of it changes.
var resolved struct {
	sync.Mutex
	key  string
	set  bool
	last launch
}

func current() launch {
	if runtime.GOOS != "windows" {
		return launch{path: "git"}
	}
	key := lookKey()
	resolved.Lock()
	defer resolved.Unlock()
	if !resolved.set || resolved.key != key || !stillThere(resolved.last, isFile) {
		resolved.last = resolve(func() (string, error) { return exec.LookPath("git") }, os.Getenv, isFile, isDir, true)
		resolved.key, resolved.set = key, true
	}
	return resolved.last
}

// stillThere reports whether a remembered launch can still be started: plain
// `git` is looked up by exec each time, but the real git.exe named in the
// launcher's place may have gone (Git upgraded in place while PATH stayed the
// same), and then it is looked up again.
func stillThere(l launch, isFile func(string) bool) bool {
	return l.lead == nil || isFile(l.path)
}

// lookKey names everything exec.LookPath's answer for git depends on: PATH,
// PATHEXT and the working directory, MSYSTEM for the folder chosen, and
// whether NoDefaultCurrentDirectoryInExePath is set at all, which LookPath
// checks whatever its value.
func lookKey() string {
	wd, _ := os.Getwd()
	_, noCurrentDir := os.LookupEnv("NoDefaultCurrentDirectoryInExePath")
	return strings.Join([]string{os.Getenv("PATH"), os.Getenv("MSYSTEM"), os.Getenv("PATHEXT"), strconv.FormatBool(noCurrentDir), wd}, "\x00")
}

func isFile(p string) bool { info, err := os.Stat(p); return err == nil && !info.IsDir() }
func isDir(p string) bool  { info, err := os.Stat(p); return err == nil && info.IsDir() }
