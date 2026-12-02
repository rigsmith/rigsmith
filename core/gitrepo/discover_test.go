package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The discovery and config caches answer from memory only while the files
// git's answer rests on are unchanged. With PATH emptied git can't start, so a
// call that still succeeds was answered from the cache, and one that fails
// went back to git.

func noGit(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", "")
}

func mustGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := runGit(context.Background(), dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

func realDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestToplevelIsCachedAndOpenUsesIt(t *testing.T) {
	ctx := context.Background()
	root := realDir(t)
	mustGit(t, root, "init", "-q")
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	want := mustGit(t, sub, "rev-parse", "--show-toplevel")
	if got, err := (&Repo{Dir: sub}).Toplevel(ctx); err != nil || got != want {
		t.Fatalf("Toplevel = %q, %v; want %q", got, err, want)
	}

	noGit(t)
	if got, err := (&Repo{Dir: sub}).Toplevel(ctx); err != nil || got != want {
		t.Fatalf("cached Toplevel = %q, %v; want %q", got, err, want)
	}
	for _, dir := range []string{sub, root} {
		if _, err := Open(ctx, dir); err != nil {
			t.Fatalf("Open(%s) did not use the cache: %v", dir, err)
		}
	}
}

func TestToplevelSeesANestedRepository(t *testing.T) {
	ctx := context.Background()
	root := realDir(t)
	mustGit(t, root, "init", "-q")
	sub := filepath.Join(root, "nested")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Repo{Dir: sub}).Toplevel(ctx); err != nil {
		t.Fatal(err)
	}
	mustGit(t, sub, "init", "-q")
	got, err := (&Repo{Dir: sub}).Toplevel(ctx)
	if want := mustGit(t, sub, "rev-parse", "--show-toplevel"); err != nil || got != want {
		t.Fatalf("after git init in the subdirectory, Toplevel = %q, %v; want %q", got, err, want)
	}
}

func TestToplevelSeesARemovedRepository(t *testing.T) {
	ctx := context.Background()
	root := realDir(t)
	mustGit(t, root, "init", "-q")
	if _, err := (&Repo{Dir: root}).Toplevel(ctx); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(root, ".git")); err != nil {
		t.Fatal(err)
	}
	noGit(t)
	if _, err := Open(ctx, root); err == nil {
		t.Fatal("Open answered from the cache for a repository that is gone")
	}
}

func TestToplevelSeesALinkedWorktreeRepointed(t *testing.T) {
	ctx := context.Background()
	base := realDir(t)
	main := filepath.Join(base, "main")
	mustGit(t, base, "init", "-q", "main")
	mustGit(t, main, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "x")
	wt := filepath.Join(base, "wt")
	mustGit(t, main, "worktree", "add", "-q", "-b", "wt", wt)
	if _, err := (&Repo{Dir: wt}).Toplevel(ctx); err != nil {
		t.Fatal(err)
	}
	noGit(t)
	if _, err := (&Repo{Dir: wt}).Toplevel(ctx); err != nil {
		t.Fatalf("a linked worktree's answer was not cached: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+filepath.Join(base, "elsewhere")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Repo{Dir: wt}).Toplevel(ctx); err == nil {
		t.Fatal("answered from the cache after the worktree's .git file changed")
	}
}

func TestToplevelSeesCoreWorktreeSet(t *testing.T) {
	ctx := context.Background()
	root := realDir(t)
	mustGit(t, root, "init", "-q")
	if _, err := (&Repo{Dir: root}).Toplevel(ctx); err != nil {
		t.Fatal(err)
	}
	other := realDir(t)
	mustGit(t, root, "config", "core.worktree", other)
	got, err := (&Repo{Dir: root}).Toplevel(ctx)
	if want := mustGit(t, root, "rev-parse", "--show-toplevel"); err != nil || got != want {
		t.Fatalf("after core.worktree was set, Toplevel = %q, %v; want git's %q", got, err, want)
	}
}

// rig writes its own keys to the repository config often; only lines that
// can move the work tree or the repository send discovery back to git.
func TestToplevelStaysCachedAcrossOtherConfigWrites(t *testing.T) {
	ctx := context.Background()
	root := realDir(t)
	mustGit(t, root, "init", "-q")
	mustGit(t, root, "config", "rig.test", "one")
	if _, err := (&Repo{Dir: root}).Toplevel(ctx); err != nil {
		t.Fatal(err)
	}
	mustGit(t, root, "config", "rig.test", "two")
	noGit(t)
	if _, err := (&Repo{Dir: root}).Toplevel(ctx); err != nil {
		t.Fatalf("a write to another key dropped the cached discovery: %v", err)
	}
}

// A repository whose kept answer went stale is discovered again on the next
// LocalConfig, however often that happens, and is kept again.
func TestLocalConfigRediscoversAfterEachInvalidation(t *testing.T) {
	ctx := context.Background()
	root := realDir(t)
	mustGit(t, root, "init", "-q")
	if _, err := (&Repo{Dir: root}).Toplevel(ctx); err != nil {
		t.Fatal(err)
	}
	for _, section := range []string{"first", "second"} {
		mustGit(t, root, "config", section+".key", "v") // a new section header
		if got, err := LocalConfig(ctx, root, section+".key"); err != nil || strings.TrimSpace(got) != "v" {
			t.Fatalf("LocalConfig(%s.key) = %q, %v", section, got, err)
		}
	}
	noGit(t)
	if _, err := (&Repo{Dir: root}).Toplevel(ctx); err != nil {
		t.Fatalf("not kept again after the second invalidation: %v", err)
	}
}

func TestToplevelSeesALinkedWorktreeCommondirChanged(t *testing.T) {
	ctx := context.Background()
	base := realDir(t)
	main := filepath.Join(base, "main")
	mustGit(t, base, "init", "-q", "main")
	mustGit(t, main, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "x")
	wt := filepath.Join(base, "wt")
	mustGit(t, main, "worktree", "add", "-q", "-b", "wt", wt)
	mustGit(t, base, "init", "-q", "--bare", "other.git")
	if _, err := (&Repo{Dir: wt}).Toplevel(ctx); err != nil {
		t.Fatal(err)
	}
	admin := filepath.Join(main, ".git", "worktrees", "wt")
	if err := os.WriteFile(filepath.Join(admin, "commondir"), []byte(filepath.Join(base, "other.git")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	noGit(t)
	if _, err := (&Repo{Dir: wt}).Toplevel(ctx); err == nil {
		t.Fatal("answered from the cache after the worktree's commondir changed")
	}
}

func TestOpenSeesAMissingHead(t *testing.T) {
	ctx := context.Background()
	root := realDir(t)
	mustGit(t, root, "init", "-q")
	if _, err := (&Repo{Dir: root}).Toplevel(ctx); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, ".git", "HEAD")); err != nil {
		t.Fatal(err)
	}
	noGit(t)
	if _, err := Open(ctx, root); err == nil {
		t.Fatal("Open answered from the cache for a git directory with no HEAD")
	}
}

func TestToplevelLeavesGitDirToGit(t *testing.T) {
	ctx := context.Background()
	root := realDir(t)
	mustGit(t, root, "init", "-q")
	t.Setenv("GIT_DIR", filepath.Join(root, ".git"))
	if _, err := (&Repo{Dir: root}).Toplevel(ctx); err != nil {
		t.Fatal(err)
	}
	noGit(t)
	if _, err := (&Repo{Dir: root}).Toplevel(ctx); err == nil {
		t.Fatal("answered from the cache with GIT_DIR set")
	}
}

func TestLocalConfigIsCachedUntilTheFileChanges(t *testing.T) {
	ctx := context.Background()
	root := realDir(t)
	mustGit(t, root, "init", "-q")
	if _, err := (&Repo{Dir: root}).Toplevel(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := LocalConfig(ctx, root, "rig.test"); err == nil {
		t.Fatal("an unset key read as set")
	}
	mustGit(t, root, "config", "--local", "rig.test", "one")
	if got, err := LocalConfig(ctx, root, "rig.test"); err != nil || strings.TrimSpace(got) != "one" {
		t.Fatalf("after setting it, LocalConfig = %q, %v; want one", got, err)
	}
	mustGit(t, root, "config", "--local", "rig.test", "two")
	if got, err := LocalConfig(ctx, root, "rig.test"); err != nil || strings.TrimSpace(got) != "two" {
		t.Fatalf("after changing it, LocalConfig = %q, %v; want two", got, err)
	}
	path := os.Getenv("PATH")
	noGit(t)
	if got, err := LocalConfig(ctx, root, "rig.test"); err != nil || strings.TrimSpace(got) != "two" {
		t.Fatalf("cached LocalConfig = %q, %v; want two", got, err)
	}
	t.Setenv("PATH", path)
	mustGit(t, root, "config", "--local", "--unset", "rig.test")
	noGit(t)
	if _, err := LocalConfig(ctx, root, "rig.test"); err == nil {
		t.Fatal("answered from the cache after the key was unset")
	}
}

func TestLocalConfigDiscoversTheRepositoryItself(t *testing.T) {
	ctx := context.Background()
	root := realDir(t)
	mustGit(t, root, "init", "-q")
	mustGit(t, root, "config", "--local", "rig.test", "one")
	if got, err := LocalConfig(ctx, root, "rig.test"); err != nil || strings.TrimSpace(got) != "one" {
		t.Fatalf("LocalConfig = %q, %v; want one", got, err)
	}
	noGit(t)
	if got, err := LocalConfig(ctx, root, "rig.test"); err != nil || strings.TrimSpace(got) != "one" {
		t.Fatalf("a first read in an undiscovered repository was not kept: %q, %v", got, err)
	}
}

func TestLocalConfigWithGitDirSetIsOneGitCall(t *testing.T) {
	ctx := context.Background()
	root := realDir(t)
	mustGit(t, root, "init", "-q")
	mustGit(t, root, "config", "--local", "rig.test", "one")
	t.Setenv("GIT_DIR", filepath.Join(root, ".git"))
	log := filepath.Join(realDir(t), "trace")
	t.Setenv("GIT_TRACE2_EVENT", log)
	if got, err := LocalConfig(ctx, root, "rig.test"); err != nil || strings.TrimSpace(got) != "one" {
		t.Fatalf("LocalConfig = %q, %v; want one", got, err)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), `"event":"start"`); n != 1 {
		t.Fatalf("%d git processes for one read with GIT_DIR set, want 1:\n%s", n, b)
	}
}

func TestLocalConfigOutsideAWorkTreeProbesOnce(t *testing.T) {
	ctx := context.Background()
	dir := realDir(t)
	log := filepath.Join(realDir(t), "trace")
	t.Setenv("GIT_TRACE2_EVENT", log)
	for range 3 {
		if _, err := LocalConfig(ctx, dir, "rig.test"); err == nil {
			t.Fatal("a key read outside any repository")
		}
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	// One discovery probe, then one git config per read.
	if n := strings.Count(string(b), `"event":"start"`); n != 4 {
		t.Fatalf("%d git processes for three reads outside a work tree, want 4", n)
	}
}

// The directory as callers hand it in, not resolved: on macOS t.TempDir is
// under the /var symlink, and on Windows CI under an 8.3 short name
// (RUNNER~1). git answers with the resolved path; the cache must still hold.
func TestToplevelIsCachedForAnUnresolvedPath(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	mustGit(t, dir, "init", "-q")
	if _, err := (&Repo{Dir: dir}).Toplevel(ctx); err != nil {
		t.Fatal(err)
	}
	noGit(t)
	if _, err := (&Repo{Dir: dir}).Toplevel(ctx); err != nil {
		t.Fatalf("not cached for %s: %v", dir, err)
	}
}
