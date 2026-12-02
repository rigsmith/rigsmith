package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// Repository discovery and local config reads repeat within one command: a
// stack verb finds the stackspace's root several times over and reads the same
// rig.stackHome* keys again and again, each a git process. The answers below
// are git's, kept for the life of the process and checked against the files
// they came from before each reuse, so a repository made, moved, removed or
// reconfigured since (by rig, by a test, by anything) is asked about again
// rather than answered from memory. Refs are not cached: nothing here can tell
// cheaply that one moved.

// discovered is what `git rev-parse --show-toplevel --git-common-dir` said for
// one directory, and what that answer rests on.
type discovered struct {
	top    string // --show-toplevel, as git printed it
	topDir string // top in this platform's form
	common string // the common git directory, absolute
	real   string // the directory asked about, symlinks resolved
	dotGit string // top/.git's contents when it is a file (a linked worktree), "" when it is a directory
}

// valid reports whether git would still give d's answer for real: no .git has
// appeared between it and top, top/.git is the same entry, and the common
// directory is still there.
func (d *discovered) valid() bool {
	for a := d.real; !samePath(a, d.topDir); a = filepath.Dir(a) {
		if _, err := os.Lstat(filepath.Join(a, ".git")); !os.IsNotExist(err) {
			return false
		}
		if filepath.Dir(a) == a {
			return false // walked to the root without meeting top
		}
	}
	info, err := os.Lstat(filepath.Join(d.topDir, ".git"))
	if err != nil {
		return false
	}
	if info.IsDir() {
		if d.dotGit != "" {
			return false
		}
	} else if b, err := os.ReadFile(filepath.Join(d.topDir, ".git")); err != nil || d.dotGit == "" || string(b) != d.dotGit {
		return false
	}
	info, err = os.Stat(d.common)
	return err == nil && info.IsDir()
}

func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// cacheLimit bounds each cache; past it the cache starts over.
const cacheLimit = 4096

var discovery = struct {
	sync.Mutex
	m map[string]*discovered
	// probed holds the keys LocalConfig already asked git about without
	// getting an answer it could keep (not a work tree, a bare repository, a
	// path git spells differently): asking again would cost a second git call
	// on every read. It only ever skips that probe, never answers anything.
	probed map[string]bool
}{m: map[string]*discovered{}, probed: map[string]bool{}}

// discoveryKey names dir's entry: dir made absolute, with the variables that
// steer discovery. ok is false when the environment chooses the repository
// itself, which the cache leaves to git.
func discoveryKey(dir string) (abs, key string, ok bool) {
	for _, v := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR"} {
		if os.Getenv(v) != "" {
			return "", "", false
		}
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", "", false
	}
	return abs, abs + "\x00" + os.Getenv("GIT_CEILING_DIRECTORIES") + "\x00" + os.Getenv("GIT_DISCOVERY_ACROSS_FILESYSTEM"), true
}

// cachedDiscovery returns dir's entry when it is still valid.
func cachedDiscovery(dir string) *discovered {
	_, key, ok := discoveryKey(dir)
	if !ok {
		return nil
	}
	discovery.Lock()
	d := discovery.m[key]
	discovery.Unlock()
	if d == nil {
		return nil
	}
	if real, err := filepath.EvalSymlinks(dir); err != nil || real != d.real || !d.valid() {
		return nil
	}
	return d
}

// toplevel is `git rev-parse --show-toplevel` for dir, from the cache when
// the files it rests on are unchanged.
func toplevel(ctx context.Context, dir string) (string, error) {
	if d := cachedDiscovery(dir); d != nil {
		return d.top, nil
	}
	shown := []string{"rev-parse", "--show-toplevel"}
	out, err := runGitShown(ctx, dir, "", nil, shown, "rev-parse", "--show-toplevel", "--git-common-dir")
	if err != nil {
		return "", err
	}
	top, common, _ := strings.Cut(strings.TrimRight(out, "\r\n"), "\n")
	top, common = strings.TrimSpace(top), strings.TrimSpace(common)
	remember(dir, top, common)
	return top, nil
}

// remember keeps git's answer for dir when it can be checked later.
func remember(dir, top, common string) {
	abs, key, ok := discoveryKey(dir)
	if !ok || top == "" || common == "" {
		return
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(abs, filepath.FromSlash(common))
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return
	}
	d := &discovered{top: top, topDir: filepath.Clean(filepath.FromSlash(top)), common: filepath.Clean(filepath.FromSlash(common)), real: real}
	if b, err := os.ReadFile(filepath.Join(d.topDir, ".git")); err == nil {
		if len(b) == 0 {
			return
		}
		d.dotGit = string(b)
	}
	// An answer this can't check later (a path spelled differently from
	// git's, a work tree whose .git is elsewhere) is not kept.
	if !d.valid() {
		return
	}
	discovery.Lock()
	defer discovery.Unlock()
	if len(discovery.m) >= cacheLimit {
		discovery.m = map[string]*discovered{}
	}
	discovery.m[key] = d
	// top's own answer is the same, and stack verbs open it next.
	if _, topKey, ok := discoveryKey(d.topDir); ok && topKey != key {
		if topReal, err := filepath.EvalSymlinks(d.topDir); err == nil && samePath(topReal, d.topDir) {
			discovery.m[topKey] = &discovered{top: top, topDir: d.topDir, common: d.common, real: topReal, dotGit: d.dotGit}
		}
	}
}

type configAnswer struct {
	file []byte // the config file the answer was read from
	out  string
	err  error
}

var configCache = struct {
	sync.Mutex
	m map[string]configAnswer
}{m: map[string]configAnswer{}}

// LocalConfig is `git config --local --get key` in dir: the value git prints
// (with its newline), or git's error, which for a key that is not set is an
// exit status of 1. The answer is kept and reused while the repository's
// config file reads the same byte for byte, so any write to it, by rig or by
// anything else, is seen.
func LocalConfig(ctx context.Context, dir, key string) (string, error) {
	file, data := localConfigFile(ctx, dir)
	cacheKey := file + "\x00" + key
	if file != "" {
		configCache.Lock()
		a, ok := configCache.m[cacheKey]
		configCache.Unlock()
		if ok && bytes.Equal(a.file, data) {
			return a.out, a.err
		}
	}
	out, err := runGit(ctx, dir, "config", "--local", "--get", key)
	var exit *exec.ExitError
	if file != "" && (err == nil || errors.As(err, &exit) && exit.ExitCode() == 1) {
		configCache.Lock()
		if len(configCache.m) >= cacheLimit {
			configCache.m = map[string]configAnswer{}
		}
		configCache.m[cacheKey] = configAnswer{file: data, out: out, err: err}
		configCache.Unlock()
	}
	return out, err
}

// localConfigFile returns the one file `git config --local` reads for dir
// (it follows no include.path there), and its contents, or "" when dir is
// not in a work tree or the environment names another file.
func localConfigFile(ctx context.Context, dir string) (string, []byte) {
	if _, _, ok := discoveryKey(dir); !ok || os.Getenv("GIT_CONFIG") != "" {
		return "", nil
	}
	d := cachedDiscovery(dir)
	if d == nil {
		// Discovering costs one git call, and the key is usually read again;
		// where it gave nothing to keep, it isn't tried again.
		_, key, _ := discoveryKey(dir)
		discovery.Lock()
		probed := discovery.probed[key]
		if !probed {
			if len(discovery.probed) >= cacheLimit {
				discovery.probed = map[string]bool{}
			}
			discovery.probed[key] = true
		}
		discovery.Unlock()
		if !probed {
			if _, err := toplevel(ctx, dir); err == nil {
				d = cachedDiscovery(dir)
			}
		}
	}
	if d == nil {
		return "", nil
	}
	file := filepath.Join(d.common, "config")
	data, err := os.ReadFile(file)
	if err != nil {
		return "", nil
	}
	return file, data
}
