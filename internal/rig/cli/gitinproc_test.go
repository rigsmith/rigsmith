package cli

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// gitInProcess answers the git calls the test helpers make most without
// starting git, which on Windows is the expensive part: `rev-parse <name>` for
// HEAD or a plain ref name is read from the repository's files, and `init`
// copies an empty repository that git itself made once per package run with
// the same options. It reports false for anything else, and for anything
// unusual about these (a linked worktree, a revision expression, a ref that
// names no commit yet, a directory that is already a repository), so git still
// answers those.
func gitInProcess(t *testing.T, dir string, args []string) (string, bool) {
	t.Helper()
	switch {
	case len(args) == 2 && args[0] == "rev-parse":
		sha, ok := readRef(dir, args[1])
		return sha + "\n", ok
	case len(args) > 0 && args[0] == "init":
		return initFromTemplate(t, dir, args[1:])
	}
	return "", false
}

// readRef resolves name the way `git rev-parse name` does, in the repository
// whose top level (or, for a bare repository, whose git directory) is dir, for
// HEAD and plain ref names only. Revision syntax (^, ~, :, @{...}) names no ref
// file, so the lookup misses it and git answers; a full object id is one git
// reads as itself even when a ref has that name.
func readRef(dir, name string) (string, bool) {
	if isObjectID(name) || strings.Contains(name, "..") {
		return "", false
	}
	gitDir := filepath.Join(dir, ".git")
	if info, err := os.Stat(gitDir); err != nil || !info.IsDir() {
		if _, err := os.Stat(filepath.Join(dir, "objects")); err != nil {
			return "", false
		}
		gitDir = dir
	}
	// git's order for a short name (git help revisions); HEAD and full
	// names are found by the first.
	candidates := []string{name, "refs/" + name, "refs/tags/" + name, "refs/heads/" + name, "refs/remotes/" + name, "refs/remotes/" + name + "/HEAD"}
	if name != "HEAD" && !strings.HasPrefix(name, "refs/") {
		candidates = candidates[1:]
	}
	for _, ref := range candidates {
		if sha, found, ok := lookupRef(gitDir, ref, 0); found {
			return sha, ok
		}
	}
	return "", false
}

// lookupRef reads one ref: found says whether it exists (so later candidates
// are not tried), ok whether it resolved to an object id here.
func lookupRef(gitDir, ref string, depth int) (sha string, found, ok bool) {
	if depth > 5 {
		return "", true, false
	}
	if loose, err := os.ReadFile(filepath.Join(gitDir, filepath.FromSlash(ref))); err == nil {
		value := strings.TrimSpace(string(loose))
		if target, symbolic := strings.CutPrefix(value, "ref: "); symbolic {
			sha, found, ok := lookupRef(gitDir, target, depth+1)
			return sha, true, found && ok
		}
		return value, true, isObjectID(value)
	} else if info, statErr := os.Stat(filepath.Join(gitDir, filepath.FromSlash(ref))); statErr == nil && info.IsDir() {
		return "", false, false
	}
	packed, err := os.Open(filepath.Join(gitDir, "packed-refs"))
	if err != nil {
		return "", false, false
	}
	defer packed.Close()
	lines := bufio.NewScanner(packed)
	for lines.Scan() {
		if sha, name, cut := strings.Cut(lines.Text(), " "); cut && name == ref {
			return sha, true, isObjectID(sha)
		}
	}
	return "", false, false
}

func isObjectID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return false
		}
	}
	return true
}

var initTemplates fixtureTemplates[initTemplate]

type initTemplate struct {
	gitDir string // the git directory to copy, relative to the template root
	bare   bool
}

// initFromTemplate stands in for `git init` with the options in args and at
// most one directory, relative to dir.
func initFromTemplate(t *testing.T, dir string, args []string) (string, bool) {
	t.Helper()
	var options []string
	target := dir
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-q" || a == "--quiet" || a == "--bare" || strings.HasPrefix(a, "--initial-branch="):
			options = append(options, a)
		case a == "-b" && i+1 < len(args):
			options = append(options, a, args[i+1])
			i++
		case !strings.HasPrefix(a, "-") && target == dir:
			target = a
			if !filepath.IsAbs(target) {
				target = filepath.Join(dir, target)
			}
		default:
			return "", false
		}
	}
	bare := contains(options, "--bare")
	gitDir := target
	if !bare {
		gitDir = filepath.Join(target, ".git")
	}
	if _, err := os.Stat(gitDir); err == nil || !os.IsNotExist(err) {
		return "", false
	}
	if bare {
		if entries, err := os.ReadDir(target); err == nil && len(entries) > 0 {
			return "", false
		}
	}

	root, tmpl := initTemplates.get(initTemplateKey(options)).copy(t, func(t *testing.T, root string) initTemplate {
		repo := filepath.Join(root, "repo")
		cmd := exec.Command("git", append(append([]string{"init"}, options...), repo)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git init %v: %v\n%s", options, err, out)
		}
		if bare {
			return initTemplate{gitDir: "repo", bare: true}
		}
		return initTemplate{gitDir: filepath.Join("repo", ".git")}
	})
	if err := os.MkdirAll(filepath.Dir(gitDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, tmpl.gitDir), gitDir); err != nil {
		copyFixtureTree(t, filepath.Join(root, tmpl.gitDir), gitDir)
	}
	if contains(options, "-q") || contains(options, "--quiet") {
		return "", true
	}
	return "Initialized empty Git repository in " + filepath.ToSlash(gitDir) + "/\n", true
}

// initTemplateKey names what a `git init` with options makes: besides the
// options, the configuration it reads (the default branch, a template
// directory), which some tests point elsewhere. That is HOME, XDG_CONFIG_HOME
// and every GIT_ variable (GIT_CONFIG_GLOBAL, GIT_CONFIG_COUNT with its
// KEY_n/VALUE_n pairs, GIT_CONFIG_PARAMETERS, ...), and a hash of each
// configuration file it reads, which a test can rewrite at the same path.
func initTemplateKey(options []string) string {
	key := append([]string(nil), options...)
	home, xdg := os.Getenv("HOME"), os.Getenv("XDG_CONFIG_HOME")
	key = append(key, "HOME="+home, "XDG_CONFIG_HOME="+xdg)
	var vars []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GIT_") {
			vars = append(vars, kv)
		}
	}
	sort.Strings(vars)
	key = append(key, vars...)

	files := []string{os.Getenv("GIT_CONFIG_SYSTEM")}
	if global := os.Getenv("GIT_CONFIG_GLOBAL"); global != "" {
		files = append(files, global)
	} else {
		if xdg == "" && home != "" {
			xdg = filepath.Join(home, ".config")
		}
		if home != "" {
			files = append(files, filepath.Join(home, ".gitconfig"))
		}
		if xdg != "" {
			files = append(files, filepath.Join(xdg, "git", "config"))
		}
	}
	for _, file := range files {
		if file == "" {
			continue
		}
		data, _ := os.ReadFile(file) // a missing file counts as empty
		sum := sha256.Sum256(data)
		key = append(key, file+"="+hex.EncodeToString(sum[:]))
	}
	return strings.Join(key, "\x00")
}

func TestGitInProcessMatchesGit(t *testing.T) {
	t.Run("rev-parse of HEAD and ref names agrees with git, loose and packed", func(t *testing.T) {
		dir := t.TempDir()
		mustGitStack(t, dir, "init", "-q", "-b", "main")
		setGitIdentity(t, dir, "t", "t@t")
		mustGitStack(t, dir, "commit", "-q", "--allow-empty", "-m", "one")
		mustGitStack(t, dir, "branch", "side")
		mustGitStack(t, dir, "commit", "-q", "--allow-empty", "-m", "two")
		// A tag named like a branch: git takes refs/tags first.
		mustGitStack(t, dir, "tag", "side", "HEAD")
		mustGitStack(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD~1")
		mustGitStack(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
		check := func(state string) {
			t.Helper()
			for _, name := range []string{"HEAD", "main", "refs/heads/main", "side", "refs/heads/side", "origin", "origin/main"} {
				cmd := exec.Command("git", "rev-parse", name)
				cmd.Dir = dir
				want, err := cmd.Output()
				if err != nil {
					t.Fatal(err)
				}
				got, ok := gitInProcess(t, dir, []string{"rev-parse", name})
				if !ok || got != string(want) {
					t.Fatalf("%s %s: in process %q (handled %v), git %q", state, name, got, ok, want)
				}
			}
		}
		check("loose")
		mustGitStack(t, dir, "pack-refs", "--all")
		check("packed")
		mustGitStack(t, dir, "checkout", "-q", "--detach")
		check("detached")
		// A ref named like a full object id: git reads the name as the id.
		id := strings.Repeat("ab", 20)
		mustGitStack(t, dir, "update-ref", "refs/heads/"+id, "HEAD")
		for _, expr := range []string{"HEAD^", "main~1", "HEAD:x", "main^{tree}", "@", "FETCH_HEAD", "missing", id} {
			if _, ok := gitInProcess(t, dir, []string{"rev-parse", expr}); ok {
				t.Fatalf("%q answered in process", expr)
			}
		}
	})
	t.Run("rev-parse HEAD on an unborn branch is left to git", func(t *testing.T) {
		dir := t.TempDir()
		mustGitStack(t, dir, "init", "-q", "-b", "main")
		if _, ok := gitInProcess(t, dir, []string{"rev-parse", "HEAD"}); ok {
			t.Fatal("unborn HEAD answered in process")
		}
	})
	t.Run("a copied init is the repository git init makes", func(t *testing.T) {
		for _, options := range [][]string{{"-q", "-b", "main"}, {"--bare", "--initial-branch=main"}} {
			copied, made := filepath.Join(t.TempDir(), "r"), filepath.Join(t.TempDir(), "r")
			if _, ok := gitInProcess(t, t.TempDir(), append(append([]string{"init"}, options...), copied)); !ok {
				t.Fatalf("init %v not handled", options)
			}
			if out, err := exec.Command("git", append(append([]string{"init"}, options...), made)...).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			for _, query := range [][]string{{"rev-parse", "--is-bare-repository"}, {"symbolic-ref", "HEAD"}, {"config", "--local", "--list"}} {
				a, errA := exec.Command("git", append([]string{"-C", copied}, query...)...).CombinedOutput()
				b, errB := exec.Command("git", append([]string{"-C", made}, query...)...).CombinedOutput()
				if string(a) != string(b) || (errA == nil) != (errB == nil) {
					t.Fatalf("init %v, git %v: copied %q, made %q", options, query, a, b)
				}
			}
		}
	})
	t.Run("a copied init follows the git configuration the test points at", func(t *testing.T) {
		for _, branch := range []string{"trunk", "stem"} {
			config := filepath.Join(t.TempDir(), "gitconfig")
			if err := os.WriteFile(config, []byte("[init]\n\tdefaultBranch = "+branch+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GIT_CONFIG_GLOBAL", config)
			dir := t.TempDir()
			if _, ok := gitInProcess(t, dir, []string{"init", "-q"}); !ok {
				t.Fatal("init -q not handled")
			}
			if head := strings.TrimSpace(mustGitStack(t, dir, "symbolic-ref", "HEAD")); head != "refs/heads/"+branch {
				t.Fatalf("HEAD = %s, want refs/heads/%s", head, branch)
			}
		}
	})
	// initHeads inits with options in process and with real git, under the
	// environment as it stands, and returns both repos' HEAD.
	initHeads := func(t *testing.T, options ...string) (copied, made string) {
		t.Helper()
		dir := t.TempDir()
		if _, ok := gitInProcess(t, dir, append([]string{"init"}, options...)); !ok {
			t.Fatalf("init %v not handled", options)
		}
		byGit := t.TempDir()
		if out, err := exec.Command("git", append(append([]string{"init"}, options...), byGit)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return strings.TrimSpace(mustGitStack(t, dir, "symbolic-ref", "HEAD")), strings.TrimSpace(mustGitStack(t, byGit, "symbolic-ref", "HEAD"))
	}
	t.Run("a copied init follows init.defaultBranch set through GIT_CONFIG_COUNT", func(t *testing.T) {
		for _, branch := range []string{"count-one", "count-two"} {
			t.Setenv("GIT_CONFIG_COUNT", "1")
			t.Setenv("GIT_CONFIG_KEY_0", "init.defaultBranch")
			t.Setenv("GIT_CONFIG_VALUE_0", branch)
			if copied, made := initHeads(t, "-q"); copied != made || made != "refs/heads/"+branch {
				t.Fatalf("copied HEAD %s, git init HEAD %s, want refs/heads/%s", copied, made, branch)
			}
		}
	})
	t.Run("a copied init follows a GIT_CONFIG_GLOBAL file rewritten at the same path", func(t *testing.T) {
		config := filepath.Join(t.TempDir(), "gitconfig")
		t.Setenv("GIT_CONFIG_GLOBAL", config)
		for _, branch := range []string{"same-path-one", "same-path-two"} {
			if err := os.WriteFile(config, []byte("[init]\n\tdefaultBranch = "+branch+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if copied, made := initHeads(t, "-q"); copied != made || made != "refs/heads/"+branch {
				t.Fatalf("copied HEAD %s, git init HEAD %s, want refs/heads/%s", copied, made, branch)
			}
		}
	})
	t.Run("init into an existing repository is left to git", func(t *testing.T) {
		dir := t.TempDir()
		mustGitStack(t, dir, "init", "-q")
		if _, ok := gitInProcess(t, dir, []string{"init", "-q"}); ok {
			t.Fatal("reinit answered in process")
		}
	})
}
