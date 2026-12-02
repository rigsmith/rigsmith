package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Process creation is what these tests pay for on Windows: the package ran
// about nine times slower there than on Linux, almost all of it in git setup
// that every case repeated. The helpers below build a fixture's repositories
// once per package run and hand each test a copy, and build the rig binary
// once for the tests that need a real executable.

var packageCleanups struct {
	sync.Mutex
	fns []func()
}

func onPackageExit(fn func()) {
	packageCleanups.Lock()
	defer packageCleanups.Unlock()
	packageCleanups.fns = append(packageCleanups.fns, fn)
}

// packageDir is the package's source directory, where go test starts; tests
// chdir away from it, so paths relative to it are resolved here.
var packageDir string

func TestMain(m *testing.M) {
	packageDir, _ = os.Getwd()
	skipGitLauncher()
	code := m.Run()
	packageCleanups.Lock()
	for i := len(packageCleanups.fns) - 1; i >= 0; i-- {
		packageCleanups.fns[i]()
	}
	packageCleanups.Unlock()
	os.Exit(code)
}

// fixtureTemplate builds a fixture's files once and copies them for each test.
// build runs inside the first test that asks, writing under root and returning
// whatever the copies need to know (commit ids, mostly); git ids are the same in
// every copy, so they hold for all of them.
type fixtureTemplate[S any] struct {
	once           sync.Once
	root           string
	state          S
	built, skipped bool
}

func (ft *fixtureTemplate[S]) copy(t *testing.T, build func(t *testing.T, root string) S) (string, S) {
	t.Helper()
	ft.once.Do(func() {
		// A skip or failure ends the first test inside build; record which,
		// so the tests after it skip or fail the same way.
		defer func() { ft.skipped = !ft.built && t.Skipped() }()
		root, err := os.MkdirTemp("", "rig-cli-template-")
		if err != nil {
			t.Fatal(err)
		}
		onPackageExit(func() { os.RemoveAll(root) })
		ft.root = root
		ft.state = build(t, root)
		ft.built = true
	})
	if ft.skipped {
		t.Skip("fixture template skipped in an earlier test")
	}
	if !ft.built {
		t.Fatal("fixture template failed to build in an earlier test")
	}
	dst := t.TempDir()
	copyFixtureTree(t, ft.root, dst)
	return dst, ft.state
}

// setGitIdentity gives the repository at dir a commit identity by appending it
// to the repository's config file, where two `git config` runs would be two
// processes. A dir whose config isn't where a plain clone or init puts it (a
// linked worktree, a subdirectory) goes through git as before.
func setGitIdentity(t *testing.T, dir, name, email string) {
	t.Helper()
	config := filepath.Join(dir, ".git", "config")
	if info, err := os.Stat(filepath.Join(dir, ".git")); err != nil || !info.IsDir() {
		config = filepath.Join(dir, "config")
		if _, err := os.Stat(filepath.Join(dir, "HEAD")); err != nil {
			config = ""
		}
	}
	if config != "" && !strings.ContainsAny(name+email, "\"\\\n") {
		if file, err := os.OpenFile(config, os.O_APPEND|os.O_WRONLY, 0); err == nil {
			_, err = file.WriteString("[user]\n\tname = " + name + "\n\temail = " + email + "\n")
			if closeErr := file.Close(); err == nil {
				err = closeErr
			}
			if err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	mustGitStack(t, dir, "config", "user.name", name)
	mustGitStack(t, dir, "config", "user.email", email)
}

// fixtureTemplates holds one template per distinct set of fixture arguments.
type fixtureTemplates[S any] struct {
	mu sync.Mutex
	m  map[string]*fixtureTemplate[S]
}

func (ft *fixtureTemplates[S]) get(key string) *fixtureTemplate[S] {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	if ft.m == nil {
		ft.m = map[string]*fixtureTemplate[S]{}
	}
	if ft.m[key] == nil {
		ft.m[key] = &fixtureTemplate[S]{}
	}
	return ft.m[key]
}

// copyFixtureTree copies src into dst, keeping modification times so a copied
// worktree's index still matches its files. git's sample hooks are skipped:
// nothing runs them, and they are most of a fresh repository's files.
func copyFixtureTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if strings.HasSuffix(path, ".sample") && filepath.Base(filepath.Dir(path)) == "hooks" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.WriteFile(target, data, info.Mode().Perm()); err != nil {
			return err
		}
		return os.Chtimes(target, info.ModTime(), info.ModTime())
	})
	if err != nil {
		t.Fatal(err)
	}
}

// reboundGitServer is a gitServer whose address outlives any one test, for
// fixtures that commit the server's address into a manifest: the template and
// every copy of it name the same host, and each copy points the server at its
// own repositories. Tests that use one call t.Setenv, so they never overlap.
type reboundGitServer struct {
	once sync.Once
	addr string
	root atomic.Pointer[string]
}

func (s *reboundGitServer) bind(t *testing.T, root string) *gitServer {
	t.Helper()
	backend, err := gitHTTPBackend()
	if missing := (*gitHTTPBackendMissing)(nil); errors.As(err, &missing) {
		t.Skip(err)
	} else if err != nil {
		t.Fatal(err)
	}
	s.once.Do(func() {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			(&cgi.Handler{Path: backend, Env: []string{"GIT_PROJECT_ROOT=" + *s.root.Load(), "GIT_HTTP_EXPORT_ALL=1"}}).ServeHTTP(w, r)
		}))
		onPackageExit(srv.Close)
		s.addr = strings.TrimPrefix(srv.URL, "http://")
	})
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	s.root.Store(&root)
	return &gitServer{root: root, addr: s.addr}
}

var gitHTTPBackendPath struct {
	once sync.Once
	path string
	err  error
}

// gitHTTPBackend finds git's CGI server once per package run.
func gitHTTPBackend() (string, error) {
	gitHTTPBackendPath.once.Do(func() {
		out, err := exec.Command("git", "--exec-path").Output()
		if err != nil {
			gitHTTPBackendPath.err = err
			return
		}
		backend := filepath.Join(strings.TrimSpace(string(out)), "git-http-backend"+stackExeSuffix())
		if _, err := os.Stat(backend); err != nil {
			gitHTTPBackendPath.err = &gitHTTPBackendMissing{backend}
			return
		}
		gitHTTPBackendPath.path = backend
	})
	return gitHTTPBackendPath.path, gitHTTPBackendPath.err
}

type gitHTTPBackendMissing struct{ path string }

func (e *gitHTTPBackendMissing) Error() string { return "git-http-backend not found at " + e.path }

var rigBinary struct {
	once sync.Once
	path string
	out  []byte
	err  error
}

// rigBuildTimeout bounds the shared build on its own clock rather than any one
// test's: the result is cached for every later test, so a build cancelled by
// the deadline of whichever test asked first would fail them all.
const rigBuildTimeout = 5 * time.Minute

// buildRigBinary builds cmd/rig once per package run, for the tests that hand
// stack ci a real executable to re-enter.
func buildRigBinary(t *testing.T) string {
	t.Helper()
	rigBinary.once.Do(func() {
		dir, err := os.MkdirTemp("", "rig-cli-bin-")
		if err != nil {
			rigBinary.err = err
			return
		}
		onPackageExit(func() { os.RemoveAll(dir) })
		exe := filepath.Join(dir, "rig")
		if runtime.GOOS == "windows" {
			exe += ".exe"
		}
		ctx, cancel := context.WithTimeout(context.Background(), rigBuildTimeout)
		defer cancel()
		build := exec.CommandContext(ctx, "go", "build", "-o", exe, "../../../cmd/rig")
		build.Dir = packageDir
		rigBinary.out, rigBinary.err = build.CombinedOutput()
		if ctx.Err() != nil {
			rigBinary.err = fmt.Errorf("go build of cmd/rig did not finish within %v: %w", rigBuildTimeout, rigBinary.err)
		}
		rigBinary.path = exe
	})
	if rigBinary.err != nil {
		t.Fatalf("build rig: %v %s", rigBinary.err, rigBinary.out)
	}
	return rigBinary.path
}
