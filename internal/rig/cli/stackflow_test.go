package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
)

// The stack verbs are only really exercised against a git server and a real
// engine: this walks the whole cycle — fuse two upstreams, change both in one
// commit, send one project's slice, take upstream's movement back — because
// every bug worth finding here lived in how those pieces meet, not in any one
// of them. Skipped unless RIG_STACK_E2E is set and josh-proxy is installed.
func TestStackFlow(t *testing.T) {
	if os.Getenv("RIG_STACK_E2E") == "" {
		t.Skip("set RIG_STACK_E2E=1 to run the stack end-to-end flow")
	}
	proxy, err := stackJoshProxyBin(stackJoshVersion)
	if err != nil || stackJoshInstalled(proxy) != nil {
		t.Skip("no josh-proxy installed; run `rig stack doctor --fix` first")
	}

	work := t.TempDir()
	srv := newGitServer(t, filepath.Join(work, "srv"))

	// Two upstreams and a fork for each — the fork is where `send` pushes, and
	// it has to be a separate repo or the test could not tell them apart.
	for _, name := range []string{"libfoo", "libbar"} {
		srv.seed(t, "org/"+name, name)
		srv.bare(t, "me/"+name)
	}

	ws := filepath.Join(work, "stackspace")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, ws, "init", "-q", "-b", "main")
	setGitIdentity(t, ws, "t", "t@t")
	// libfoo uses the current key, libbar the older `branch` spelling, so the
	// whole flow is walked once through each.
	writeStackManifest(t, ws, fmt.Sprintf(`{
  "branchPrefix": "stack/",
  "repos": {
    "libfoo": { "upstream": %[1]q, "fork": %[2]q, "upstreamBranch": "main" },
    "libbar": { "upstream": %[3]q, "fork": %[4]q, "branch": "main" }
  }
}`, srv.spec("org/libfoo"), srv.spec("me/libfoo"),
		srv.spec("org/libbar"), srv.spec("me/libbar")))

	chdir(t, ws)
	ctx := context.Background()

	// ---- init imports both upstreams under their prefixes ----------------

	t.Run("init refuses to swallow unrelated work", func(t *testing.T) {
		stray := filepath.Join(ws, "notes.txt")
		if err := os.WriteFile(stray, []byte("mine\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		defer os.Remove(stray)
		if err := runVerb(ctx, newStackInitCmd()); err == nil {
			t.Fatal("expected init to refuse a dirty worktree")
		} else if !strings.Contains(err.Error(), "uncommitted") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	// Through `setup` rather than `init`: that is the command a fresh clone is
	// told to run, so it is the sequence — engine, members, overlay, status —
	// that has to hold together. The assertions below are about the import it
	// performs, which is the step this replaces.
	if err := runVerb(ctx, newStackSetupCmd()); err != nil {
		t.Fatalf("setup: %v", err)
	}
	for _, name := range []string{"libfoo", "libbar"} {
		if _, err := os.Stat(filepath.Join(ws, name, "src", name+".txt")); err != nil {
			t.Fatalf("%s was not imported: %v", name, err)
		}
	}
	// Every step is meant to be a no-op once it has been done.
	if err := runVerb(ctx, newStackSetupCmd()); err != nil {
		t.Fatalf("setup is not repeatable: %v", err)
	}
	// The prefix content must be the upstream tree, not a nested copy of it.
	if _, err := os.Stat(filepath.Join(ws, "libfoo", "libfoo")); err == nil {
		t.Fatal("libfoo was imported under a doubled prefix")
	}

	// ---- one commit spanning both projects -------------------------------

	for _, name := range []string{"libfoo", "libbar"} {
		p := filepath.Join(ws, name, "src", name+".txt")
		if err := os.WriteFile(p, []byte(name+" v2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustGitStack(t, ws, "add", "-A")
	mustGitStack(t, ws, "commit", "-qm", "cross-cutting: bump both")

	// ---- send extracts one project, and only that project ----------------

	if err := runVerb(ctx, newStackSendCmd(), "libfoo", "bump"); err != nil {
		t.Fatalf("send: %v", err)
	}
	fork := srv.path("me/libfoo")
	// The name given was bare; branchPrefix decides what actually exists.
	if refExists(t, fork, "refs/heads/bump") {
		t.Fatal("send ignored branchPrefix and pushed the bare name")
	}
	upstreamTip := strings.TrimSpace(mustGitStack(t, srv.path("org/libfoo"), "rev-parse", "main"))

	if got := strings.TrimSpace(mustGitStack(t, fork, "rev-parse", "stack/bump^")); got != upstreamTip {
		t.Fatalf("branch is not parented on the upstream tip: %s vs %s", got, upstreamTip)
	}
	if got := strings.TrimSpace(mustGitStack(t, fork, "rev-list", "--count", upstreamTip+"..stack/bump")); got != "1" {
		t.Fatalf("branch holds %s commits, want exactly 1", got)
	}
	files := strings.Fields(mustGitStack(t, fork, "ls-tree", "-r", "--name-only", "stack/bump"))
	for _, f := range files {
		if strings.HasPrefix(f, "libfoo/") || strings.HasPrefix(f, "libbar/") || f == "rig.stack.jsonc" {
			t.Fatalf("branch leaked stackspace layout: %v", files)
		}
	}
	if !contains(files, "src/libfoo.txt") {
		t.Fatalf("branch is missing the project's own file: %v", files)
	}

	// ---- sending again must be able to update the same PR branch ---------

	p := filepath.Join(ws, "libfoo", "src", "libfoo.txt")
	if err := os.WriteFile(p, []byte("libfoo v3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, ws, "commit", "-qam", "libfoo: v3")
	// Given the full branch name this time: the prefix must not stutter.
	if err := runVerb(ctx, newStackSendCmd(), "libfoo", "stack/bump"); err != nil {
		t.Fatalf("second send to the same branch: %v", err)
	}
	if refExists(t, fork, "refs/heads/stack/stack/bump") {
		t.Fatal("an already-prefixed name was prefixed again")
	}
	if got := strings.TrimSpace(mustGitStack(t, fork, "show", "stack/bump:src/libfoo.txt")); got != "libfoo v3" {
		t.Fatalf("branch was not updated: %q", got)
	}

	// ---- an unchanged project is a no-op, not an empty commit ------------

	// Put libbar back to exactly upstream's content, so the only thing that can
	// make send act is a tree comparison it is not doing.
	if err := os.WriteFile(filepath.Join(ws, "libbar", "src", "libbar.txt"), []byte("libbar v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, ws, "commit", "-qam", "libbar: back to upstream's content")
	out, err := runVerbOut(ctx, newStackSendCmd(), "libbar", "noop")
	if err != nil {
		t.Fatalf("no-op send: %v", err)
	}
	if !strings.Contains(out, "nothing to send") {
		t.Fatalf("expected a no-op, got: %s", out)
	}
	if refExists(t, srv.path("me/libbar"), "refs/heads/stack/noop") {
		t.Fatal("no-op send pushed a branch anyway")
	}

	// ---- upstream moves: send must refuse rather than revert it ----------

	srv.commit(t, "org/libfoo", "src/extra.txt", "added upstream\n", "upstream: add extra")
	err = runVerb(ctx, newStackSendCmd(), "libfoo", "stale")
	if err == nil {
		t.Fatal("send accepted a stale cursor — the PR would have reverted upstream")
	}
	if !strings.Contains(err.Error(), "has moved") {
		t.Fatalf("unexpected error: %v", err)
	}

	t.Run("pull dry run preserves stackspace", func(t *testing.T) {
		stackDryRun(t)
		before := mustGitStack(t, ws, "rev-parse", "HEAD")
		manifest, err := os.ReadFile(filepath.Join(ws, "rig.stack.jsonc"))
		if err != nil {
			t.Fatal(err)
		}
		out, err := runVerbOut(ctx, newStackPullCmd(), "libfoo")
		if err != nil {
			t.Fatal(err)
		}
		after, err := os.ReadFile(filepath.Join(ws, "rig.stack.jsonc"))
		if err != nil {
			t.Fatal(err)
		}
		if mustGitStack(t, ws, "rev-parse", "HEAD") != before || !bytes.Equal(manifest, after) || mustGitStack(t, ws, "status", "--porcelain") != "" {
			t.Fatal("dry run changed HEAD, manifest/cursor, or worktree")
		}
		if !strings.Contains(out, "would pull") {
			t.Fatalf("missing preview: %s", out)
		}
	})

	// ---- pull takes the movement, and then send works again --------------

	// Reject only the home publication: the member pull must remain committed.
	rejectedHome := filepath.Join(work, "rejected-home.git")
	mustGitStack(t, work, "init", "--bare", "--initial-branch=main", rejectedHome)
	if err := os.WriteFile(filepath.Join(rejectedHome, "hooks", "pre-receive"), []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := stackConfigureHome(ctx, ws, rejectedHome, "main", ""); err != nil {
		t.Fatal(err)
	}
	beforePull := mustGitStack(t, ws, "rev-parse", "HEAD")
	if err := runVerb(ctx, newStackPullCmd(), "libfoo"); err == nil || !strings.Contains(err.Error(), "pull succeeded locally, but the manifest home was not updated") {
		t.Fatalf("post-pull publication failure: %v", err)
	}
	if got := mustGitStack(t, ws, "rev-parse", "HEAD"); got == beforePull {
		t.Fatal("successful pull was not committed")
	}
	pulled, _, err := loadStackManifest(ws)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(mustGitStack(t, srv.path("org/libfoo"), "rev-parse", "main")); pulled.cursor("libfoo") != got {
		t.Fatal("publication failure lost the new cursor")
	}
	// The pulled tree includes local divergence: get it onto the fork before a
	// seed can reconstruct it. The rejecting home still makes publication fail.
	if err := runVerb(ctx, newStackSendCmd(), "libfoo", "after-pull"); err == nil || !strings.Contains(err.Error(), "manifest home was not updated") {
		t.Fatalf("proposal before seed retry: %v", err)
	}
	// A no-op pull retries the failed publication, then publishes root-only edits.
	if err := os.Remove(filepath.Join(rejectedHome, "hooks", "pre-receive")); err != nil {
		t.Fatal(err)
	}
	if err := runVerb(ctx, newStackPullCmd(), "libfoo"); err != nil {
		t.Fatalf("no-op publication retry: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ws, "root-note.txt"), []byte("root-only update\n"), 0644); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, ws, "add", "-A")
	mustGitStack(t, ws, "commit", "-qm", "root-only update")
	localTip := mustGitStack(t, ws, "rev-parse", "HEAD")
	if err := runVerb(ctx, newStackPullCmd(), "libfoo"); err != nil {
		t.Fatalf("no-op root publication: %v", err)
	}
	if got := mustGitStack(t, rejectedHome, "show", "HEAD:root-note.txt"); got != "root-only update\n" {
		t.Fatalf("root update not published: %q", got)
	}
	if got := mustGitStack(t, ws, "rev-parse", "HEAD"); got != localTip {
		t.Fatal("no-op pull changed local history")
	}
	for _, key := range []string{"URL", "Branch", "Base"} {
		mustGitStack(t, ws, "config", "--local", "--unset", "rig.stackHome"+key)
	}

	if _, err := os.Stat(filepath.Join(ws, "libfoo", "src", "extra.txt")); err != nil {
		t.Fatalf("pull did not bring upstream's new file in: %v", err)
	}
	if out, err := runVerbOut(ctx, newStackPullCmd(), "libfoo"); err != nil {
		t.Fatalf("second pull: %v", err)
	} else if !strings.Contains(out, "nothing to pull") {
		t.Fatalf("a repeated pull should be a no-op, got: %s", out)
	}
	if err := runVerb(ctx, newStackSendCmd(), "libfoo", "after-pull"); err != nil {
		t.Fatalf("send after pull: %v", err)
	}
	newTip := strings.TrimSpace(mustGitStack(t, srv.path("org/libfoo"), "rev-parse", "main"))
	if got := strings.TrimSpace(mustGitStack(t, fork, "rev-parse", "stack/after-pull^")); got != newTip {
		t.Fatalf("branch is not on the new upstream tip: %s vs %s", got, newTip)
	}
	files = strings.Fields(mustGitStack(t, fork, "ls-tree", "-r", "--name-only", "stack/after-pull"))
	if !contains(files, "src/extra.txt") {
		t.Fatalf("the branch dropped upstream's own file — it would revert it: %v", files)
	}

	// ---- seed, then rebuild elsewhere ------------------------------------
	//
	// The seed is the root files alone. init on a clone of it has to bring
	// libfoo back FROM THE FORK BRANCH it was last proposed to — that is where
	// its unmerged v3 lives — and libbar back at its cursor, since nothing of
	// it ever left.

	seed := filepath.Join(work, "seed")
	if err := runVerb(ctx, newStackSeedCmd(), seed); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(seed, "libfoo")); !os.IsNotExist(err) {
		t.Fatal("seed carries a member directory")
	}
	seedRemote := filepath.Join(work, "seed.git")
	mustGitStack(t, work, "clone", "--bare", seed, seedRemote)
	rebuilt := filepath.Join(work, "rebuilt")
	if err := os.MkdirAll(rebuilt, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")
	chdir(t, rebuilt)
	out, err = runVerbOut(ctx, newStackSetupCmd(), seedRemote)
	if err != nil {
		t.Fatalf("init on the seed: %v\n%s", err, out)
	}
	configuredHead := mustGitStack(t, rebuilt, "rev-parse", "HEAD")
	configuredConfig := mustGitStack(t, rebuilt, "config", "--local", "--list")
	if err := runVerb(ctx, newStackSetupCmd()); err != nil {
		t.Fatalf("configured setup rerun: %v", err)
	}
	if got := mustGitStack(t, rebuilt, "rev-parse", "HEAD"); got != configuredHead {
		t.Fatal("configured rerun changed HEAD")
	}
	if got := mustGitStack(t, rebuilt, "config", "--local", "--list"); got != configuredConfig {
		t.Fatal("configured rerun changed home or remote configuration")
	}
	if !strings.Contains(out, "libfoo: reconstituted from") || !strings.Contains(out, "stack/after-pull") {
		t.Fatalf("libfoo was not rebuilt from its proposed branch:\n%s", out)
	}
	if !strings.Contains(out, "libbar: reconstituted upstream") {
		t.Fatalf("libbar was not rebuilt at its cursor:\n%s", out)
	}
	if got := strings.TrimSpace(mustGitStack(t, rebuilt, "show", "HEAD:libfoo/src/libfoo.txt")); got != "libfoo v3" {
		t.Fatalf("rebuilt libfoo holds %q, want the proposed v3", got)
	}
	if _, err := os.Stat(filepath.Join(rebuilt, "libfoo", "src", "extra.txt")); err != nil {
		t.Fatal("rebuilt libfoo lacks upstream's own file")
	}
	if got := strings.TrimSpace(mustGitStack(t, rebuilt, "show", "HEAD:libbar/src/libbar.txt")); got != "libbar v1" {
		t.Fatalf("rebuilt libbar holds %q, want upstream's content", got)
	}
	// The cursor is an upstream commit, not the fork branch's tip, so status
	// and pull keep measuring against upstream: nothing has moved, so nothing
	// to pull, and a fresh propose is not refused as stale.
	m, _, err := loadStackManifest(rebuilt)
	if err != nil {
		t.Fatal(err)
	}
	if m.cursor("libfoo") != newTip {
		t.Fatalf("libfoo cursor = %s, want upstream tip %s", short(m.cursor("libfoo")), short(newTip))
	}
	if out, err := runVerbOut(ctx, newStackPullCmd(), "libfoo"); err != nil || !strings.Contains(out, "nothing to pull") {
		t.Fatalf("pull after rebuild: %v\n%s", err, out)
	}
	for _, tc := range []struct{ name, branch, content string }{{"libbar", "noop", "upstream no-op"}, {"libfoo", "after-pull", "fork no-op"}} {
		if err := os.WriteFile(filepath.Join(rebuilt, "noop-root-note"), []byte(tc.content), 0644); err != nil {
			t.Fatal(err)
		}
		mustGitStack(t, rebuilt, "add", "noop-root-note")
		mustGitStack(t, rebuilt, "commit", "-qm", "root-only proposal update")
		if out, err := runVerbOut(ctx, newStackSendCmd(), tc.name, tc.branch); err != nil || !strings.Contains(out, "nothing to send") {
			t.Fatalf("no-op propose publication: %v\n%s", err, out)
		}
		if got := mustGitStack(t, seedRemote, "show", "HEAD:noop-root-note"); got != tc.content {
			t.Fatal("no-op propose omitted root publication")
		}
	}
	// An unrelated untracked file must not turn a successful proposal into
	// an error: defer only home publication and preserve the user's file.
	beforeDeferredHome := mustGitStack(t, seedRemote, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(rebuilt, "libfoo", "src", "libfoo.txt"), []byte("libfoo unrelated-dirty\n"), 0644); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, rebuilt, "commit", "-qm", "member change", "--", "libfoo")
	strayNote := filepath.Join(rebuilt, "untracked-notes")
	if err := os.WriteFile(strayNote, []byte("keep me"), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := runVerbOut(ctx, newStackSendCmd(), "libfoo", "unrelated-dirty"); err != nil || !strings.Contains(out, "publication deferred") {
		t.Fatalf("proposal with unrelated file: %v\n%s", err, out)
	}
	if !refExists(t, fork, "refs/heads/stack/unrelated-dirty") {
		t.Fatal("proposal was not pushed")
	}
	if got := mustGitStack(t, seedRemote, "rev-parse", "HEAD"); got != beforeDeferredHome {
		t.Fatal("dirty proposal published home")
	}
	if b, err := os.ReadFile(strayNote); err != nil || string(b) != "keep me" {
		t.Fatal("proposal lost untracked file")
	}
	if err := os.Remove(strayNote); err != nil {
		t.Fatal(err)
	}
	// ---- propose must not commit a manifest edit of the user's own -------
	//
	// Last, because it deliberately leaves the manifest dirty. Against the
	// rebuilt stackspace, which is what the working directory is by now.

	manifest := filepath.Join(rebuilt, "rig.stack.jsonc")
	keep, rerr := os.ReadFile(manifest)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if werr := os.WriteFile(manifest, append(keep, []byte("// a note of my own\n")...), 0o644); werr != nil {
		t.Fatal(werr)
	}
	if werr := os.WriteFile(filepath.Join(rebuilt, "libfoo", "src", "libfoo.txt"), []byte("libfoo v5\n"), 0o644); werr != nil {
		t.Fatal(werr)
	}
	mustGitStack(t, rebuilt, "commit", "-qm", "libfoo: v5", "--", "libfoo")
	head := strings.TrimSpace(mustGitStack(t, rebuilt, "rev-parse", "HEAD"))

	if err := runVerb(ctx, newStackSendCmd(), "libfoo", "mine"); err != nil {
		t.Fatalf("propose with a manifest the user has edited: %v", err)
	}
	if now := strings.TrimSpace(mustGitStack(t, rebuilt, "rev-parse", "HEAD")); now != head {
		t.Fatalf("propose committed while the manifest held the user's own edit: %q",
			strings.TrimSpace(mustGitStack(t, rebuilt, "log", "-1", "--format=%s")))
	}
	body, _ := os.ReadFile(manifest)
	if !strings.Contains(string(body), "a note of my own") {
		t.Error("propose discarded the user's manifest edit")
	}
	if !strings.Contains(string(body), "stack/mine") {
		t.Error("propose did not record the branch it pushed to")
	}

	// ---- pull names the manifest when it is the only thing in the way ----
	//
	// The manifest is dirty and nothing else is: the state a member is left
	// in after fixing an upstreamBranch that upstream renamed. pull still
	// refuses — its merge commit would sweep the edit in — but the refusal
	// has to say which file and what to do, not just "uncommitted changes".
	perr := runVerb(ctx, newStackPullCmd(), "libfoo")
	if perr == nil {
		t.Fatal("expected pull to refuse a dirty manifest")
	}
	for _, want := range []string{"uncommitted", "rig.stack.jsonc", "commit it", "then pull again"} {
		if !strings.Contains(perr.Error(), want) {
			t.Errorf("pull's refusal should say %q:\n%v", want, perr)
		}
	}
	// With something else dirty too, the generic refusal: naming the manifest
	// alone would send the user to commit one file and trip over the other.
	stray := filepath.Join(rebuilt, "notes.txt")
	if werr := os.WriteFile(stray, []byte("mine\n"), 0o644); werr != nil {
		t.Fatal(werr)
	}
	perr = runVerb(ctx, newStackPullCmd(), "libfoo")
	if perr == nil {
		t.Fatal("expected pull to refuse a dirty worktree")
	}
	if !strings.Contains(perr.Error(), "commit or stash before pulling") || strings.Contains(perr.Error(), "rig.stack.jsonc") {
		t.Errorf("pull with other edits should give the generic refusal:\n%v", perr)
	}
	if err := os.Remove(stray); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, rebuilt, "commit", "-qam", "stack: manifest")

	// The remaining conflict-resolution cases deliberately retain unsent local
	// work. Exercise the unconfigured local-pull contract from here onward;
	// publication's reconstruction refusal and retry are covered above.
	mustGitStack(t, rebuilt, "config", "--local", "--unset", "rig.stackHomeURL")

	// ---- a conflicted pull, resolved by hand, is recorded on the re-run --
	//
	// libbar is at upstream's content with nothing of its own. Change the
	// same file on both sides, and the pull has to stop inside libbar/. The
	// resolution keeps neither side, so afterwards the prefix matches
	// neither upstream nor the import — the state that used to be refused as
	// "holds changes of its own" on every later pull, with no way out short
	// of removing the member.
	if werr := os.WriteFile(filepath.Join(rebuilt, "libbar", "src", "libbar.txt"), []byte("libbar mine\n"), 0o644); werr != nil {
		t.Fatal(werr)
	}
	mustGitStack(t, rebuilt, "commit", "-qam", "libbar: mine")
	srv.commit(t, "org/libbar", "src/libbar.txt", "libbar v2\n", "upstream: v2")
	perr = runVerb(ctx, newStackPullCmd(), "libbar")
	if perr == nil {
		t.Fatal("expected the pull to conflict inside libbar/")
	}
	if !strings.Contains(perr.Error(), "merge conflicts under libbar/") || !strings.Contains(perr.Error(), "re-run") {
		t.Fatalf("unexpected conflict report: %v", perr)
	}
	if werr := os.WriteFile(filepath.Join(rebuilt, "libbar", "src", "libbar.txt"), []byte("libbar resolved\n"), 0o644); werr != nil {
		t.Fatal(werr)
	}
	mustGitStack(t, rebuilt, "add", "-A")
	// --no-edit takes the message pull prepared, as `git commit` would.
	mustGitStack(t, rebuilt, "commit", "-q", "--no-edit")
	out, perr = runVerbOut(ctx, newStackPullCmd(), "libbar")
	if perr != nil {
		t.Fatalf("pull after resolving by hand: %v\n%s", perr, out)
	}
	if !strings.Contains(out, "recorded the resolved merge") {
		t.Fatalf("the re-run should record the resolution, got:\n%s", out)
	}
	if got := strings.TrimSpace(mustGitStack(t, rebuilt, "show", "HEAD:libbar/src/libbar.txt")); got != "libbar resolved" {
		t.Fatalf("the re-run changed the resolution to %q", got)
	}
	if dirty := strings.TrimSpace(mustGitStack(t, rebuilt, "status", "--porcelain")); dirty != "" {
		t.Fatalf("the re-run left the worktree dirty:\n%s", dirty)
	}
	// Amended into the merge, not a commit of its own, since nothing came after.
	if subject := strings.TrimSpace(mustGitStack(t, rebuilt, "log", "-1", "--format=%s")); !strings.HasPrefix(subject, "stack: pull libbar @") {
		t.Fatalf("the cursor was not amended into the resolved merge: HEAD is %q", subject)
	}
	m, _, err = loadStackManifest(rebuilt)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.TrimSpace(mustGitStack(t, srv.path("org/libbar"), "rev-parse", "main")); m.cursor("libbar") != want {
		t.Fatalf("libbar cursor = %s, want upstream tip %s", short(m.cursor("libbar")), short(want))
	}
	if out, err := runVerbOut(ctx, newStackPullCmd(), "libbar"); err != nil || !strings.Contains(out, "nothing to pull") {
		t.Fatalf("pull after recording: %v\n%s", err, out)
	}

	// ---- resolved under the user's own words, with work on top ----------
	//
	// The same again, twice harder: the resolution keeps a subject of the
	// user's, so the re-run has only the merge's shape to recognise it by,
	// and a commit lands on top before the re-run, so the cursor cannot be
	// amended in and gets a commit of its own. Everything that reads the
	// baseline afterwards has to read THIS merge: status still answers, and
	// a repin back to the previous upstream commit is a move backwards over
	// the resolution — refused by the replace guard, not recorded as a merge
	// already made because it sits where the last marker stood.
	v2 := strings.TrimSpace(mustGitStack(t, srv.path("org/libbar"), "rev-parse", "main"))
	if werr := os.WriteFile(filepath.Join(rebuilt, "libbar", "src", "libbar.txt"), []byte("libbar mine again\n"), 0o644); werr != nil {
		t.Fatal(werr)
	}
	mustGitStack(t, rebuilt, "commit", "-qam", "libbar: mine again")
	srv.commit(t, "org/libbar", "src/libbar.txt", "libbar v3\n", "upstream: v3")
	if perr = runVerb(ctx, newStackPullCmd(), "libbar"); perr == nil || !strings.Contains(perr.Error(), "merge conflicts under libbar/") {
		t.Fatalf("expected the pull to conflict inside libbar/: %v", perr)
	}
	if werr := os.WriteFile(filepath.Join(rebuilt, "libbar", "src", "libbar.txt"), []byte("libbar v3, resolved\n"), 0o644); werr != nil {
		t.Fatal(werr)
	}
	mustGitStack(t, rebuilt, "add", "-A")
	mustGitStack(t, rebuilt, "commit", "-qm", "libbar: took v3, kept my header")
	if werr := os.WriteFile(filepath.Join(rebuilt, "libbar", "src", "after.txt"), []byte("after\n"), 0o644); werr != nil {
		t.Fatal(werr)
	}
	mustGitStack(t, rebuilt, "add", "-A")
	mustGitStack(t, rebuilt, "commit", "-qm", "libbar: after the merge")
	out, perr = runVerbOut(ctx, newStackPullCmd(), "libbar")
	if perr != nil || !strings.Contains(out, "recorded the resolved merge") {
		t.Fatalf("re-run after a resolution in the user's words, with work on top: %v\n%s", perr, out)
	}
	if subject := strings.TrimSpace(mustGitStack(t, rebuilt, "log", "-1", "--format=%s")); !strings.HasPrefix(subject, "stack: cursor libbar @") {
		t.Fatalf("with work on top, the cursor should get a commit of its own; HEAD is %q", subject)
	}
	if got := strings.TrimSpace(mustGitStack(t, rebuilt, "show", "HEAD:libbar/src/libbar.txt")); got != "libbar v3, resolved" {
		t.Fatalf("the re-run changed the resolution to %q", got)
	}
	if _, err := os.Stat(filepath.Join(rebuilt, "libbar", "src", "after.txt")); err != nil {
		t.Fatal("the re-run lost the commit made after the resolution")
	}
	if dirty := strings.TrimSpace(mustGitStack(t, rebuilt, "status", "--porcelain")); dirty != "" {
		t.Fatalf("the re-run left the worktree dirty:\n%s", dirty)
	}
	v3 := strings.TrimSpace(mustGitStack(t, srv.path("org/libbar"), "rev-parse", "main"))
	if m, _, err = loadStackManifest(rebuilt); err != nil {
		t.Fatal(err)
	} else if m.cursor("libbar") != v3 {
		t.Fatalf("libbar cursor = %s, want upstream tip %s", short(m.cursor("libbar")), short(v3))
	}
	if out, err := runVerbOut(ctx, newStackStatusCmd()); err != nil || !strings.Contains(out, "libbar") {
		t.Fatalf("status after the standalone cursor commit: %v\n%s", err, out)
	}

	// Pin libbar back to v2: in the history, and exactly where the last
	// MARKER's upstream side is, since the resolved merge carries no marker.
	manifest = filepath.Join(rebuilt, "rig.stack.jsonc")
	if keep, rerr = os.ReadFile(manifest); rerr != nil {
		t.Fatal(rerr)
	}
	pinned := strings.Replace(string(keep), `"branch": "main"`, `"upstreamCommit": "`+v2+`"`, 1)
	if pinned == string(keep) {
		t.Fatalf("could not pin libbar in the manifest:\n%s", keep)
	}
	if werr := os.WriteFile(manifest, []byte(pinned), 0o644); werr != nil {
		t.Fatal(werr)
	}
	mustGitStack(t, rebuilt, "commit", "-qam", "stack: pin libbar back to v2")
	head = strings.TrimSpace(mustGitStack(t, rebuilt, "rev-parse", "HEAD"))
	out, perr = runVerbOut(ctx, newStackPullCmd(), "libbar")
	if perr == nil || !strings.Contains(perr.Error(), "holds changes of its own") || strings.Contains(out, "recorded") {
		t.Fatalf("a repin back past the resolved merge should be refused as a move backwards over the resolution: %v\n%s", perr, out)
	}
	if now := strings.TrimSpace(mustGitStack(t, rebuilt, "rev-parse", "HEAD")); now != head {
		t.Fatal("the refused repin committed something")
	}
	if m, _, err = loadStackManifest(rebuilt); err != nil {
		t.Fatal(err)
	} else if m.cursor("libbar") != v3 {
		t.Fatalf("the refused repin moved the cursor to %s", short(m.cursor("libbar")))
	}
}

// ---- harness ----------------------------------------------------------

// gitServer serves bare repositories over http, which is what josh-proxy needs:
// it accepts an http(s) or ssh upstream and nothing else, so `git daemon` and a
// file:// path are both out. git ships the CGI program that does this; the only
// missing piece is something to host it.
type gitServer struct {
	root string
	addr string
}

func newGitServer(t *testing.T, root string) *gitServer {
	t.Helper()
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	backend, err := gitHTTPBackend()
	if missing := (*gitHTTPBackendMissing)(nil); errors.As(err, &missing) {
		t.Skip(err)
	} else if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(&cgi.Handler{
		Path: backend,
		Env: []string{
			"GIT_PROJECT_ROOT=" + root,
			"GIT_HTTP_EXPORT_ALL=1",
		},
	})
	t.Cleanup(srv.Close)
	return &gitServer{root: root, addr: strings.TrimPrefix(srv.URL, "http://")}
}

// spec is the host/owner/name the manifest names this repo by.
func (g *gitServer) spec(name string) string { return g.addr + "/" + name }

// path is the bare repository on disk, for asserting against directly.
func (g *gitServer) path(name string) string { return filepath.Join(g.root, name+".git") }

func (g *gitServer) bare(t *testing.T, name string) string {
	t.Helper()
	dir := g.path(name)
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, g.root, "init", "-q", "--bare", "-b", "main", dir)
	// Pushes over http are refused unless the repo opts in. Appended rather
	// than set with `git config`, which would be a second process per repo.
	config, err := os.OpenFile(filepath.Join(dir, "config"), os.O_APPEND|os.O_WRONLY, 0)
	if err == nil {
		_, err = config.WriteString("[http]\n\treceivepack = true\n")
		if closeErr := config.Close(); err == nil {
			err = closeErr
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// seed creates a bare repo with one commit, so it looks like a real upstream.
func (g *gitServer) seed(t *testing.T, name, file string) {
	t.Helper()
	g.bare(t, name)
	g.importCommit(t, name, "src/"+file+".txt", file+" v1\n", file+": initial", false)
}

// commit adds a commit to an upstream directly, standing in for another
// contributor landing something while the stackspace was not looking.
func (g *gitServer) commit(t *testing.T, name, file, body, msg string) {
	t.Helper()
	g.importCommit(t, name, file, body, msg, true)
}

// importCommit writes one file into a new commit on the bare repo's main with
// a single git fast-import, where a clone, add, commit and push would start
// six processes. onMain builds on main's tip; otherwise main is created.
func (g *gitServer) importCommit(t *testing.T, name, file, body, msg string, onMain bool) {
	t.Helper()
	g.importFiles(t, name, map[string]string{file: body}, msg, onMain)
}

// importFiles is importCommit for several files at once.
func (g *gitServer) importFiles(t *testing.T, name string, files map[string]string, msg string, onMain bool) {
	t.Helper()
	var stream strings.Builder
	fmt.Fprintf(&stream, "commit refs/heads/main\ncommitter t <t@t> %d +0000\ndata %d\n%s\n", time.Now().Unix(), len(msg)+1, msg)
	if onMain {
		stream.WriteString("from refs/heads/main^0\n")
	}
	paths := make([]string, 0, len(files))
	for file := range files {
		paths = append(paths, file)
	}
	sort.Strings(paths)
	for _, file := range paths {
		fmt.Fprintf(&stream, "M 100644 inline %s\ndata %d\n%s\n", file, len(files[file]), files[file])
	}
	cmd := exec.Command("git", "--git-dir", g.path(name), "fast-import", "--quiet")
	cmd.Stdin = strings.NewReader(stream.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git fast-import into %s: %v\n%s", name, err, out)
	}
}

// runVerb executes one stack command the way the CLI would, discarding output.
func runVerb(ctx context.Context, cmd *cobra.Command, args ...string) error {
	_, err := runVerbOut(ctx, cmd, args...)
	return err
}

// runVerbOut is runVerb, returning what the command printed.
func runVerbOut(ctx context.Context, cmd *cobra.Command, args ...string) (string, error) {
	var buf bytes.Buffer
	cmd.SetContext(ctx)
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	err := cmd.RunE(cmd, args)
	return buf.String(), err
}

func chdir(t *testing.T, dir string) {
	t.Helper()
	prev, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(prev) })
}

// refExists asks whether a ref is present without failing when it is not —
// mustGitStack treats git's exit status as fatal, and absence is the assertion.
func refExists(t *testing.T, dir, ref string) bool {
	t.Helper()
	cmd := exec.Command("git", "show-ref", "--verify", "--quiet", ref)
	cmd.Dir = dir
	return cmd.Run() == nil
}

func contains(haystack []string, want string) bool {
	for _, h := range haystack {
		if h == want {
			return true
		}
	}
	return false
}

// ---- dry runs ---------------------------------------------------------

// A dry run of a verb that writes to a remote has one job: to write nothing.
// Both tests below stand up a real (loopback) git server so that "nothing
// reached the remote" is a fact about a repository, not about a mock.

// stackDryRun flips the global --dry-run for one test.
func stackDryRun(t *testing.T) {
	t.Helper()
	prev := dryRun
	dryRun = true
	t.Cleanup(func() { dryRun = prev })
}

// TestStackPushDryRun needs the filter engine on disk: the dry run runs it,
// since the filtered history is what tells the user what would go. It is
// skipped, not downloaded, when the engine is missing — `rig stack doctor
// --fix` (or RIG_STACK_E2E=1 on TestEnsureJoshFilterDownloads) installs it.
func TestStackPushDryRun(t *testing.T) {
	for _, tool := range []string{toolFilter, toolProxy} {
		bin, err := stackJoshToolBin(stackJoshVersion, tool)
		if err != nil || stackJoshInstalled(bin) != nil {
			t.Skipf("no %s installed; run `rig stack doctor --fix` first", tool)
		}
	}
	filter, _ := stackJoshToolBin(stackJoshVersion, toolFilter)

	work := t.TempDir()
	srv := newGitServer(t, filepath.Join(work, "srv"))
	srv.seed(t, "you/app", "app")
	upstream := srv.path("you/app")
	tip := strings.TrimSpace(mustGitStack(t, upstream, "rev-parse", "main"))

	// A stackspace shaped the way init makes one, without the proxy: the
	// upstream history run through the same :prefix filter, merged in under
	// the prefix with --no-ff, and the cursor recorded at the tip.
	ws := filepath.Join(work, "stackspace")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, ws, "init", "-q", "-b", "main")
	setGitIdentity(t, ws, "t", "t@t")
	writeStackManifest(t, ws, fmt.Sprintf(`{
  "repos": { "app": { "upstream": %[1]q, "fork": %[1]q, "upstreamBranch": "main", "owned": true } },
  "lastSync": { "app": %[2]q }
}`, srv.spec("you/app"), tip))
	mustGitStack(t, ws, "add", "-A")
	mustGitStack(t, ws, "commit", "-qm", "manifest")
	mustGitStack(t, ws, "fetch", "-q", "--no-tags", upstream, "main")
	prefixed := exec.Command(filter, stackPrefixFilter("app"), "--update", "refs/rigsmith/test/import", "FETCH_HEAD")
	prefixed.Dir = ws
	if out, err := prefixed.CombinedOutput(); err != nil {
		t.Fatalf("josh-filter :prefix=app: %v\n%s", err, out)
	}
	mustGitStack(t, ws, "merge", "-q", "--allow-unrelated-histories", "--no-ff", "-m",
		"stack: import app @ "+short(tip), "refs/rigsmith/test/import")

	// Two stackspace commits, one of which touches app/ and would go.
	if err := os.WriteFile(filepath.Join(ws, "src-app.txt"), []byte("outside every prefix\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, ws, "add", "-A")
	mustGitStack(t, ws, "commit", "-qm", "root: not app's business")
	if err := os.WriteFile(filepath.Join(ws, "app", "src", "app.txt"), []byte("app v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, ws, "commit", "-qam", "app: v2")

	chdir(t, ws)
	stackDryRun(t)
	headBefore := strings.TrimSpace(mustGitStack(t, ws, "rev-parse", "HEAD"))
	manifestBefore, err := os.ReadFile(filepath.Join(ws, "rig.stack.jsonc"))
	if err != nil {
		t.Fatal(err)
	}

	out, err := runVerbOut(context.Background(), newStackPushCmd(), "app")
	if err != nil {
		t.Fatalf("push --dry-run: %v\n%s", err, out)
	}

	// Says what would go, in the future tense, and which commits.
	if !strings.Contains(out, "would push app to "+srv.spec("you/app")+":main (") {
		t.Fatalf("dry run did not name the target and branch:\n%s", out)
	}
	if strings.Contains(out, "pushed ") {
		t.Fatalf("dry run claims to have pushed:\n%s", out)
	}
	if !strings.Contains(out, " app: v2") {
		t.Fatalf("dry run did not list the commit that would go:\n%s", out)
	}
	if strings.Contains(out, "not app's business") || strings.Contains(out, "app: initial") {
		t.Fatalf("dry run lists commits a push would not carry:\n%s", out)
	}

	// The remote is where it was.
	if got := strings.TrimSpace(mustGitStack(t, upstream, "rev-parse", "main")); got != tip {
		t.Fatalf("dry run moved the remote: %s, was %s", short(got), short(tip))
	}
	// And nothing local records a push: no take-back merge, no cursor move.
	if got := strings.TrimSpace(mustGitStack(t, ws, "rev-parse", "HEAD")); got != headBefore {
		t.Fatalf("dry run committed to the stackspace: HEAD %s, was %s", short(got), short(headBefore))
	}
	if manifestAfter, _ := os.ReadFile(filepath.Join(ws, "rig.stack.jsonc")); string(manifestAfter) != string(manifestBefore) {
		t.Fatalf("dry run rewrote the manifest:\n%s", manifestAfter)
	}
	if dirty := strings.TrimSpace(mustGitStack(t, ws, "status", "--porcelain")); dirty != "" {
		t.Fatalf("dry run left the worktree dirty:\n%s", dirty)
	}
	// Nor the filtered ref behind: the preview is read off it, and then it goes.
	if refExists(t, ws, "refs/rigsmith/push/app") {
		t.Fatal("dry run left refs/rigsmith/push/app behind")
	}

	// A ref that was there before a dry run — a real push's leftover — is put
	// back to what it held, not deleted.
	mustGitStack(t, ws, "update-ref", "refs/rigsmith/push/app", headBefore)
	if out, err := runVerbOut(context.Background(), newStackPushCmd(), "app"); err != nil || !strings.Contains(out, "would push app") {
		t.Fatalf("second dry run: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(mustGitStack(t, ws, "rev-parse", "refs/rigsmith/push/app")); got != headBefore {
		t.Fatalf("dry run left refs/rigsmith/push/app at %s, was %s", short(got), short(headBefore))
	}
}

// TestStackProposeDryRun needs no engine: propose is plain git, so the only
// requirement is the loopback server the harness provides.
func TestStackProposeDryRun(t *testing.T) {
	work := t.TempDir()
	srv := newGitServer(t, filepath.Join(work, "srv"))
	srv.seed(t, "acme/lib", "lib")
	fork := srv.bare(t, "you/lib")
	tip := strings.TrimSpace(mustGitStack(t, srv.path("acme/lib"), "rev-parse", "main"))

	// The prefix holds upstream's tree with one file changed; propose reads the
	// tree, not the history, so how it got there does not matter here.
	ws := filepath.Join(work, "stackspace")
	if err := os.MkdirAll(filepath.Join(ws, "lib", "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, ws, "init", "-q", "-b", "main")
	setGitIdentity(t, ws, "t", "t@t")
	writeStackManifest(t, ws, fmt.Sprintf(`{
  "branchPrefix": "stack/",
  "repos": { "lib": { "upstream": %q, "fork": %q, "upstreamBranch": "main" } },
  "lastSync": { "lib": %q }
}`, srv.spec("acme/lib"), srv.spec("you/lib"), tip))
	if err := os.WriteFile(filepath.Join(ws, "lib", "src", "lib.txt"), []byte("lib v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, ws, "add", "-A")
	mustGitStack(t, ws, "commit", "-qm", "lib: v2")

	chdir(t, ws)
	stackDryRun(t)
	missingHome := filepath.Join(work, "missing-home.git")
	if err := stackConfigureHome(context.Background(), ws, missingHome, "main", "unchanged"); err != nil {
		t.Fatal(err)
	}
	manifestBefore, err := os.ReadFile(filepath.Join(ws, "rig.stack.jsonc"))
	if err != nil {
		t.Fatal(err)
	}

	out, err := runVerbOut(context.Background(), newStackSendCmd(), "lib", "fix")
	if err != nil {
		t.Fatalf("propose --dry-run: %v\n%s", err, out)
	}

	if !strings.Contains(out, "would push ") || !strings.Contains(out, " to "+srv.spec("you/lib")+":stack/fix (proposing to "+srv.spec("acme/lib")+")") {
		t.Fatalf("dry run did not say what it would push and where:\n%s", out)
	}
	if !strings.Contains(out, "would publish") || !strings.Contains(out, missingHome) {
		t.Fatalf("missing home preview: %s", out)
	}
	if _, err := os.Stat(missingHome); !os.IsNotExist(err) {
		t.Fatal("propose preview touched home")
	}
	if strings.Contains(out, "proposed ") || strings.Contains(out, "pushed ") {
		t.Fatalf("dry run claims to have proposed:\n%s", out)
	}

	// The fork never heard of the branch.
	if refExists(t, fork, "refs/heads/stack/fix") {
		t.Fatal("dry run pushed the branch to the fork")
	}
	// And nothing local claims it did: no propose ref, no remembered branch.
	if refExists(t, ws, "refs/rigsmith/propose/lib") {
		t.Fatal("dry run recorded the proposal under refs/rigsmith/propose")
	}
	if manifestAfter, _ := os.ReadFile(filepath.Join(ws, "rig.stack.jsonc")); string(manifestAfter) != string(manifestBefore) {
		t.Fatalf("dry run rewrote the manifest:\n%s", manifestAfter)
	}
	if dirty := strings.TrimSpace(mustGitStack(t, ws, "status", "--porcelain")); dirty != "" {
		t.Fatalf("dry run left the worktree dirty:\n%s", dirty)
	}
}

// twoFixStackspace builds the shape --from exists for: a prefix carrying two
// independent fixes, one of which is also a topic branch rooted on the import.
//
//	import ── fix A ───────── merge ── (main: both fixes, what you build and test)
//	   └───── stack-pr-fix-b ────┘      (topic: upstream plus fix B, nothing else)
//
// Returns the stackspace and the import commit, which is what a topic must be
// rooted on for its tree to be one upstream can take.
func twoFixStackspace(t *testing.T, work string, srv *gitServer, trackBranch string) (ws, importSHA string) {
	t.Helper()
	ws = filepath.Join(work, "stackspace")
	if err := os.MkdirAll(filepath.Join(ws, "lib", "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, ws, "init", "-q", "-b", "main")
	setGitIdentity(t, ws, "t", "t@t")

	tip := strings.TrimSpace(mustGitStack(t, srv.path("acme/lib"), "rev-parse", "main"))
	track := ""
	if trackBranch != "" {
		track = fmt.Sprintf(`, "trackBranch": %q`, trackBranch)
	}
	writeStackManifest(t, ws, fmt.Sprintf(`{
  "branchPrefix": "stack/",
  "repos": { "lib": { "upstream": %q, "fork": %q, "upstreamBranch": "main"%s } },
  "lastSync": { "lib": %q }
}`, srv.spec("acme/lib"), srv.spec("you/lib"), track, tip))

	// The import: the prefix holds exactly upstream's tree, which is what makes
	// a topic rooted here proposable as-is.
	if err := os.WriteFile(filepath.Join(ws, "lib", "src", "lib.txt"), []byte("lib v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, ws, "add", "-A")
	// The marker message matters: rig finds the commit a member was last imported
	// at by matching it, and that commit — NOT the cursor — is what local
	// ancestry is measured against. The cursor is a raw upstream commit, while a
	// real import merges josh-rewritten content, so upstream's own commit is an
	// ancestor of nothing in a stackspace. An earlier version of this fixture
	// merged the raw upstream commit to make it one, which made the fixture
	// disagree with every real stackspace and hid exactly that bug.
	mustGitStack(t, ws, "commit", "-qm", "stack: import lib @ "+tip[:8])
	importSHA = strings.TrimSpace(mustGitStack(t, ws, "rev-parse", "HEAD"))

	writeFix := func(file string) {
		if err := os.WriteFile(filepath.Join(ws, "lib", "src", file), []byte(file+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		mustGitStack(t, ws, "add", "-A")
		mustGitStack(t, ws, "commit", "-qm", "lib: "+file)
	}

	writeFix("a.txt") // fix A, on main, still in review upstream
	mustGitStack(t, ws, "switch", "-q", "-c", "stack-pr-fix-b", importSHA)
	writeFix("b.txt") // fix B, a topic of its own
	mustGitStack(t, ws, "switch", "-q", "main")
	mustGitStack(t, ws, "merge", "-q", "--no-edit", "stack-pr-fix-b")
	return ws, importSHA
}

// propose runs the verb with --from set. runVerbOut calls RunE directly, which
// is cobra's parsing skipped, so a flag passed as an argument would arrive as a
// positional and be silently ignored — set it on the command instead.
func propose(t *testing.T, repo, branch, from string) (string, error) {
	t.Helper()
	cmd := newStackSendCmd()
	if from != "" {
		if err := cmd.Flags().Set("from", from); err != nil {
			t.Fatal(err)
		}
	}
	return runVerbOut(context.Background(), cmd, repo, branch)
}

// forkTree is the paths a branch of the bare fork holds.
func forkTree(t *testing.T, fork, branch string) string {
	t.Helper()
	return mustGitStack(t, fork, "ls-tree", "-r", "--name-only", branch)
}

// TestStackProposeFromTopic is the point of --from: a prefix carrying two fixes
// can propose one WITHOUT the other, which by default it cannot — propose sends
// the prefix's whole tree.
func TestStackProposeFromTopic(t *testing.T) {
	work := t.TempDir()
	srv := newGitServer(t, filepath.Join(work, "srv"))
	srv.seed(t, "acme/lib", "lib")
	fork := srv.bare(t, "you/lib")
	ws, _ := twoFixStackspace(t, work, srv, "stack/integration")

	chdir(t, ws)
	// "fix-b" is not a branch; stack-pr-fix-b is. The bare name resolving to the
	// conventional one is the whole ergonomic point of the convention.
	out, err := propose(t, "lib", "fix-b", "fix-b")
	if err != nil {
		t.Fatalf("propose --from: %v\n%s", err, out)
	}
	if !strings.Contains(out, "stack-pr-fix-b") {
		t.Fatalf("did not resolve the bare name to the conventional branch:\n%s", out)
	}
	// What the pull request will contain, said before it is opened. Asserted by
	// subject rather than by count: this fixture's stackspace is a fresh `git
	// init`, so the cursor is not an ancestor of anything here and the range
	// spans the synthetic import commit too. A real stackspace merges upstream
	// in, so the cursor IS an ancestor there — and the property worth pinning is
	// which fix is named, not how many commits the range happened to span.
	if !strings.Contains(out, "lib: b.txt") {
		t.Fatalf("did not name the fix being proposed:\n%s", out)
	}
	if strings.Contains(out, "lib: a.txt") {
		t.Fatalf("reported carrying the other unmerged fix, which this topic does not:\n%s", out)
	}

	// The pull request holds fix B and NOT fix A. Without --from both would be
	// here, and the reviewer would read a change nobody asked them to.
	proposed := forkTree(t, fork, "stack/fix-b")
	if !strings.Contains(proposed, "src/b.txt") {
		t.Fatalf("the proposed branch is missing the topic it was asked for:\n%s", proposed)
	}
	if strings.Contains(proposed, "src/a.txt") {
		t.Fatalf("the proposed branch carries the other unmerged fix too:\n%s", proposed)
	}
	if strings.Contains(proposed, "lib/src/") {
		t.Fatalf("the proposed branch kept the stackspace prefix:\n%s", proposed)
	}

	// And the whole divergence is on trackBranch, or a rebuild would build
	// without fix A while this machine still had it.
	integration := forkTree(t, fork, "stack/integration")
	for _, want := range []string{"src/a.txt", "src/b.txt"} {
		if !strings.Contains(integration, want) {
			t.Fatalf("trackBranch does not carry %s — a rebuild would be missing it:\n%s", want, integration)
		}
	}
	if !refExists(t, ws, "refs/rigsmith/integration/lib") {
		t.Fatal("the integration push was not recorded, so seed will call the unproposed work unsent")
	}
}

// TestStackProposeFromTopicOnUnmergedWork: a topic branched off a line that
// already carries another unmerged fix genuinely contains that fix, and rig
// cannot tell "that came along by accident" from "that is part of my change".
// So it does not refuse — it says what the pull request will contain, which is
// what lets the author notice a subject they did not expect.
func TestStackProposeFromTopicOnUnmergedWork(t *testing.T) {
	work := t.TempDir()
	srv := newGitServer(t, filepath.Join(work, "srv"))
	srv.seed(t, "acme/lib", "lib")
	fork := srv.bare(t, "you/lib")
	ws, _ := twoFixStackspace(t, work, srv, "stack/integration")

	// Rooted on main, which already carries fix A.
	mustGitStack(t, ws, "switch", "-q", "-c", "stack-pr-fix-c", "main")
	if err := os.WriteFile(filepath.Join(ws, "lib", "src", "c.txt"), []byte("c\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, ws, "add", "-A")
	mustGitStack(t, ws, "commit", "-qm", "lib: c.txt")
	mustGitStack(t, ws, "switch", "-q", "main")
	mustGitStack(t, ws, "merge", "-q", "--no-edit", "stack-pr-fix-c")

	chdir(t, ws)
	out, err := propose(t, "lib", "fix-c", "fix-c")
	if err != nil {
		t.Fatalf("propose --from: %v\n%s", err, out)
	}
	// The report names the fix that came along, which is the whole point of it.
	if !strings.Contains(out, "lib: a.txt") {
		t.Fatalf("did not name the other fix this proposal carries:\n%s", out)
	}
	// And the branch really does carry it — the report is not a warning about
	// something that did not happen.
	proposed := forkTree(t, fork, "stack/fix-c")
	if !strings.Contains(proposed, "src/a.txt") {
		t.Fatalf("expected the topic to carry the other fix:\n%s", proposed)
	}
}

// TestStackProposeFromNeedsTrackBranch: without somewhere to keep the fixes it
// leaves out, a topic proposal makes every rebuild silently short. That is
// invisible from here — this worktree still has everything — so it refuses.
func TestStackProposeFromNeedsTrackBranch(t *testing.T) {
	work := t.TempDir()
	srv := newGitServer(t, filepath.Join(work, "srv"))
	srv.seed(t, "acme/lib", "lib")
	fork := srv.bare(t, "you/lib")
	ws, _ := twoFixStackspace(t, work, srv, "")

	chdir(t, ws)
	out, err := propose(t, "lib", "fix-b", "fix-b")
	if err == nil {
		t.Fatalf("proposed a topic with nowhere to keep the rest:\n%s", out)
	}
	if !strings.Contains(err.Error(), "trackBranch") {
		t.Fatalf("the error does not name what to set: %v", err)
	}
	if refExists(t, fork, "refs/heads/stack/fix-b") {
		t.Fatal("it pushed before refusing")
	}
}

// TestStackProposeWholePrefixByDefault pins the default that --from exists to
// escape: no topic means the branch carries everything the prefix has.
func TestStackProposeWholePrefixByDefault(t *testing.T) {
	work := t.TempDir()
	srv := newGitServer(t, filepath.Join(work, "srv"))
	srv.seed(t, "acme/lib", "lib")
	fork := srv.bare(t, "you/lib")
	ws, _ := twoFixStackspace(t, work, srv, "")

	chdir(t, ws)
	if out, err := propose(t, "lib", "everything", ""); err != nil {
		t.Fatalf("propose: %v\n%s", err, out)
	}
	proposed := forkTree(t, fork, "stack/everything")
	for _, want := range []string{"src/a.txt", "src/b.txt"} {
		if !strings.Contains(proposed, want) {
			t.Fatalf("an unselected propose left out %s:\n%s", want, proposed)
		}
	}
}

// TestStackProposeFromUnconventionalBranch pins that the naming convention is a
// recommendation. A branch the user named themselves is taken as given — an
// exact match wins, and nothing requires the stack-pr- prefix.
func TestStackProposeFromUnconventionalBranch(t *testing.T) {
	work := t.TempDir()
	srv := newGitServer(t, filepath.Join(work, "srv"))
	srv.seed(t, "acme/lib", "lib")
	fork := srv.bare(t, "you/lib")
	ws, importSHA := twoFixStackspace(t, work, srv, "stack/integration")

	// No prefix, and rooted on the import like any other topic.
	mustGitStack(t, ws, "switch", "-q", "-c", "my-own-name", importSHA)
	if err := os.WriteFile(filepath.Join(ws, "lib", "src", "d.txt"), []byte("d\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, ws, "add", "-A")
	mustGitStack(t, ws, "commit", "-qm", "lib: d.txt")
	mustGitStack(t, ws, "switch", "-q", "main")
	mustGitStack(t, ws, "merge", "-q", "--no-edit", "my-own-name")

	chdir(t, ws)
	if out, err := propose(t, "lib", "fix-d", "my-own-name"); err != nil {
		t.Fatalf("propose --from an unprefixed branch: %v\n%s", err, out)
	}
	proposed := forkTree(t, fork, "stack/fix-d")
	if !strings.Contains(proposed, "src/d.txt") {
		t.Fatalf("the proposed branch is missing the topic:\n%s", proposed)
	}
	for _, unwanted := range []string{"src/a.txt", "src/b.txt"} {
		if strings.Contains(proposed, unwanted) {
			t.Fatalf("the proposed branch carries %s, which is another unmerged fix:\n%s", unwanted, proposed)
		}
	}
}

// TestStackProposeFromStaleTopic: a topic rooted before upstream moved holds the
// prefix as upstream USED to be. Committing that onto the current tip presents
// everything upstream landed since as though the branch had reverted it — the
// hazard the whole-prefix path is protected from by the stale-cursor guard, and
// which --from cannot see there because HEAD gets pulled and a topic does not.
//
// The pull is simulated rather than run: advancing the cursor and merging
// upstream is exactly what an import does to HEAD, and doing it by hand keeps
// this out of the engine-gated tests.
func TestStackProposeFromStaleTopic(t *testing.T) {
	work := t.TempDir()
	srv := newGitServer(t, filepath.Join(work, "srv"))
	srv.seed(t, "acme/lib", "lib")
	fork := srv.bare(t, "you/lib")
	ws, _ := twoFixStackspace(t, work, srv, "stack/integration")

	// Upstream lands something, and the stackspace takes it — but the topic,
	// like any branch, does not come along.
	srv.commit(t, "acme/lib", "src/upstream.txt", "new upstream work\n", "lib: upstream moved on")
	newTip := strings.TrimSpace(mustGitStack(t, srv.path("acme/lib"), "rev-parse", "main"))
	writeStackManifest(t, ws, fmt.Sprintf(`{
  "branchPrefix": "stack/",
  "repos": { "lib": { "upstream": %q, "fork": %q, "upstreamBranch": "main", "trackBranch": "stack/integration" } },
  "lastSync": { "lib": %q }
}`, srv.spec("acme/lib"), srv.spec("you/lib"), newTip))
	mustGitStack(t, ws, "add", "-A")
	// A new import marker on main that the topic does not contain — which is
	// precisely what "rooted before the last pull" means.
	mustGitStack(t, ws, "commit", "-qm", "stack: pull lib @ "+newTip[:8])

	chdir(t, ws)
	out, err := propose(t, "lib", "fix-b", "fix-b")
	if err == nil {
		t.Fatalf("proposed a topic that predates the pull — it would revert upstream's new work:\n%s", out)
	}
	// Matched on the parts that carry the meaning, not the whole sentence: this
	// assertion already went stale once when the guard moved from the cursor to
	// the import marker and the wording moved with it.
	for _, want := range []string{"was rooted before", "revert the commits"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("the error does not say why it refused (missing %q): %v", want, err)
		}
	}
	if refExists(t, fork, "refs/heads/stack/fix-b") {
		t.Fatal("it pushed before refusing")
	}

	// And status says so unprompted, since the pull that caused it may have been
	// days ago.
	statusOut, serr := runVerbOut(context.Background(), newStackStatusCmd())
	if serr != nil {
		t.Fatalf("status: %v\n%s", serr, statusOut)
	}
	if !strings.Contains(statusOut, "rooted before the last pull") || !strings.Contains(statusOut, "stack-pr-fix-b") {
		t.Fatalf("status did not name the stale topic:\n%s", statusOut)
	}
}

// TestStackProposeFromOntoTrackBranch: proposing onto trackBranch would have the
// integration push overwrite the pull request with the whole divergence — a
// reviewer opening a topic's PR and finding every carried fix in it. The two
// branches serve opposite purposes, so they cannot be the same one.
func TestStackProposeFromOntoTrackBranch(t *testing.T) {
	work := t.TempDir()
	srv := newGitServer(t, filepath.Join(work, "srv"))
	srv.seed(t, "acme/lib", "lib")
	fork := srv.bare(t, "you/lib")
	// trackBranch is stack/integration, so proposing "integration" collides.
	ws, _ := twoFixStackspace(t, work, srv, "stack/integration")

	chdir(t, ws)
	out, err := propose(t, "lib", "integration", "fix-b")
	if err == nil {
		t.Fatalf("proposed onto trackBranch — the PR would be overwritten:\n%s", out)
	}
	if !strings.Contains(err.Error(), "trackBranch") {
		t.Fatalf("the error does not say what collided: %v", err)
	}
	if refExists(t, fork, "refs/heads/stack/integration") {
		t.Fatal("it pushed before refusing")
	}
}

// TestStackProposalsRecordedAndShown: where a topic's pull request went is the
// one thing about an in-flight fix the repository cannot be asked, so it is
// recorded — and `status` reads it back, so "where is that fix" is something you
// look at rather than remember.
func TestStackProposalsRecordedAndShown(t *testing.T) {
	work := t.TempDir()
	srv := newGitServer(t, filepath.Join(work, "srv"))
	srv.seed(t, "acme/lib", "lib")
	srv.bare(t, "you/lib")
	ws, importSHA := twoFixStackspace(t, work, srv, "stack/integration")

	// A second topic, deliberately left unproposed: "not proposed yet" is as much
	// a part of where things are as a branch name is.
	mustGitStack(t, ws, "switch", "-q", "-c", "stack-pr-fix-d", importSHA)
	if err := os.WriteFile(filepath.Join(ws, "lib", "src", "d.txt"), []byte("d\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, ws, "add", "-A")
	mustGitStack(t, ws, "commit", "-qm", "lib: d.txt")
	mustGitStack(t, ws, "switch", "-q", "main")
	mustGitStack(t, ws, "merge", "-q", "--no-edit", "stack-pr-fix-d")

	chdir(t, ws)
	if out, err := propose(t, "lib", "fix-b", "fix-b"); err != nil {
		t.Fatalf("propose --from: %v\n%s", err, out)
	}

	// Recorded under the topic, not just the repo: lastPropose holds one branch
	// per repo and could not tell these two apart.
	manifest, err := os.ReadFile(filepath.Join(ws, "rig.stack.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"proposals"`, "stack-pr-fix-b", "stack/fix-b"} {
		if !strings.Contains(string(manifest), want) {
			t.Fatalf("manifest does not record %s:\n%s", want, manifest)
		}
	}

	out, err := runVerbOut(context.Background(), newStackStatusCmd())
	if err != nil {
		t.Fatalf("status: %v\n%s", err, out)
	}
	if !strings.Contains(out, "stack-pr-fix-b") || !strings.Contains(out, "you/lib:stack/fix-b") {
		t.Fatalf("status does not say where the proposed topic went:\n%s", out)
	}
	if !strings.Contains(out, "stack-pr-fix-d") || !strings.Contains(out, "not proposed yet") {
		t.Fatalf("status does not show the topic that has not left yet:\n%s", out)
	}

	// Now propose the SECOND topic. This is the case the whole record exists for:
	// lastPropose would have overwritten the first mapping here, and a test that
	// only ever proposed once could not tell the two designs apart.
	if out, err := propose(t, "lib", "fix-d", "fix-d"); err != nil {
		t.Fatalf("propose the second topic: %v\n%s", err, out)
	}
	manifest, err = os.ReadFile(filepath.Join(ws, "rig.stack.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"stack-pr-fix-b", "stack/fix-b", "stack-pr-fix-d", "stack/fix-d"} {
		if !strings.Contains(string(manifest), want) {
			t.Fatalf("the second proposal lost %s — one mapping overwrote the other:\n%s", want, manifest)
		}
	}
	out, err = runVerbOut(context.Background(), newStackStatusCmd())
	if err != nil {
		t.Fatalf("status: %v\n%s", err, out)
	}
	for _, want := range []string{"you/lib:stack/fix-b", "you/lib:stack/fix-d"} {
		if !strings.Contains(out, want) {
			t.Fatalf("status does not still show %s with two topics in flight:\n%s", want, out)
		}
	}
	if strings.Contains(out, "not proposed yet") {
		t.Fatalf("status still calls a proposed topic unproposed:\n%s", out)
	}

	// Commit to a proposed topic without re-proposing. The record is keyed by
	// branch NAME, so what was sent has to be compared with what is there now —
	// which catches both a pull request left behind its branch and a topic
	// recreated under a name that has been used before.
	mustGitStack(t, ws, "switch", "-q", "stack-pr-fix-b")
	if err := os.WriteFile(filepath.Join(ws, "lib", "src", "b2.txt"), []byte("b2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, ws, "add", "-A")
	mustGitStack(t, ws, "commit", "-qm", "lib: more of fix B")
	mustGitStack(t, ws, "switch", "-q", "main")

	out, err = runVerbOut(context.Background(), newStackStatusCmd())
	if err != nil {
		t.Fatalf("status: %v\n%s", err, out)
	}
	if !strings.Contains(out, "branch has moved since") {
		t.Fatalf("status does not say the pull request is behind the branch:\n%s", out)
	}
}

func TestStackMemberHomeGuardFlow(t *testing.T) {
	if os.Getenv("RIG_STACK_E2E") == "" {
		t.Skip("set RIG_STACK_E2E=1 to run the member-home guard flow")
	}
	work := t.TempDir()
	srv := newGitServer(t, filepath.Join(work, "srv"))
	remote := srv.bare(t, "acme/app")
	root := rmStackspace(t, fmt.Sprintf(`{"repos":{"app":{"upstream":%q,"fork":%q,"owned":true}}}`, srv.spec("acme/app"), srv.spec("acme/app")))
	ctx := context.Background()
	if err := stackConfigureHome(ctx, root, stackRemoteURL(srv.spec("acme/app")), "main", ""); err != nil {
		t.Fatal(err)
	}
	before := mustGitStack(t, remote, "for-each-ref")
	for _, build := range []func() *cobra.Command{newStackSendCmd, newStackPushCmd} {
		cmd := build()
		args := []string{"app"}
		if cmd.Name() == "propose" {
			args = append(args, "fix")
		}
		if err := runVerb(ctx, cmd, args...); err == nil || !strings.Contains(err.Error(), "member destination is the manifest home") {
			t.Fatalf("%s accepted home destination: %v", cmd.Name(), err)
		}
	}
	if got := mustGitStack(t, remote, "for-each-ref"); got != before {
		t.Fatal("member command moved manifest home")
	}
	// The configured URL looks different, but Git's rewrite makes it the seed.
	rewrittenHome := filepath.Join(work, "rewritten-home.git")
	mustGitStack(t, root, "init", "--bare", "--initial-branch=main", rewrittenHome)
	if err := stackConfigureHome(ctx, root, rewrittenHome, "main", ""); err != nil {
		t.Fatal(err)
	}
	memberURL := stackRemoteURL(srv.spec("acme/app"))
	for _, rule := range []string{"insteadOf", "pushInsteadOf"} {
		mustGitStack(t, root, "config", "--local", "url."+rewrittenHome+"."+rule, memberURL)
		for _, build := range []func() *cobra.Command{newStackSendCmd, newStackPushCmd} {
			cmd := build()
			args := []string{"app"}
			if cmd.Name() == "propose" {
				args = append(args, "fix")
			}
			if err := runVerb(ctx, cmd, args...); err == nil || !strings.Contains(err.Error(), "member destination is the manifest home") {
				t.Fatalf("%s %s rewrite accepted: %v", cmd.Name(), rule, err)
			}
		}
		mustGitStack(t, root, "config", "--local", "--unset", "url."+rewrittenHome+"."+rule)
	}
	if got := mustGitStack(t, rewrittenHome, "for-each-ref"); got != "" {
		t.Fatal("rewritten destination received member history")
	}

}

// The preview needs only remote refs, even when no engine is installed.
func TestStackPullDryRunPreview(t *testing.T) {
	work := t.TempDir()
	srv := newGitServer(t, filepath.Join(work, "srv"))
	srv.seed(t, "acme/app", "app")
	cursor := strings.TrimSpace(mustGitStack(t, srv.path("acme/app"), "rev-parse", "main"))
	srv.commit(t, "acme/app", "src/new.txt", "new\n", "advance")
	tip := strings.TrimSpace(mustGitStack(t, srv.path("acme/app"), "rev-parse", "main"))
	ws := t.TempDir()
	mustGitStack(t, ws, "init", "-q", "-b", "main")
	setGitIdentity(t, ws, "you", "you@example.com")
	writeStackManifest(t, ws, fmt.Sprintf(`{"repos":{"app":{"upstream":%[1]q,"fork":%[1]q,"upstreamBranch":"main"}},"lastSync":{"app":%[2]q}}`, srv.spec("acme/app"), cursor))
	mustGitStack(t, ws, "add", ".")
	mustGitStack(t, ws, "commit", "-qm", "manifest")
	chdir(t, ws)
	stackDryRun(t)
	head := mustGitStack(t, ws, "rev-parse", "HEAD")
	manifest, _ := os.ReadFile(filepath.Join(ws, "rig.stack.jsonc"))
	out, err := runVerbOut(context.Background(), newStackPullCmd())
	if err != nil {
		t.Fatal(err)
	}
	wantPreview := fmt.Sprintf("app: would pull cursor %s -> upstream %s (main); merge and replacement checks deferred\n", short(cursor), short(tip))
	if out != wantPreview {
		t.Fatalf("incomplete preview: %s", out)
	}
	after, _ := os.ReadFile(filepath.Join(ws, "rig.stack.jsonc"))
	if head != mustGitStack(t, ws, "rev-parse", "HEAD") || !bytes.Equal(manifest, after) || mustGitStack(t, ws, "status", "--porcelain") != "" {
		t.Fatal("preview mutated stackspace")
	}
	// A cached tag stays at its recorded cursor until --repin is requested.
	mustGitStack(t, srv.path("acme/app"), "tag", "v1", tip)
	if err := os.MkdirAll(filepath.Join(ws, "app"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "app", "file.txt"), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	writeStackManifest(t, ws, fmt.Sprintf(`{"repos":{"app":{"upstream":%[1]q,"fork":%[1]q,"upstreamTag":"v1"}},"lastSync":{"app":%[2]q},"lastPin":{"app":"tag v1"}}`, srv.spec("acme/app"), cursor))
	mustGitStack(t, ws, "add", ".")
	mustGitStack(t, ws, "commit", "-qm", "pin app")
	pinned, err := runVerbOut(context.Background(), newStackPullCmd())
	if err != nil || !strings.Contains(pinned, "nothing to pull") {
		t.Fatalf("cached pin preview: %v\n%s", err, pinned)
	}
	beforeRepin := mustGitStack(t, ws, "rev-parse", "HEAD")
	pinManifest, _ := os.ReadFile(filepath.Join(ws, "rig.stack.jsonc"))
	repin := newStackPullCmd()
	if err := repin.Flags().Set("repin", "true"); err != nil {
		t.Fatal(err)
	}
	preview, err := runVerbOut(context.Background(), repin)
	if err != nil || !strings.Contains(preview, "would pull") || !strings.Contains(preview, short(tip)) {
		t.Fatalf("repin preview: %v\n%s", err, preview)
	}
	pinAfter, _ := os.ReadFile(filepath.Join(ws, "rig.stack.jsonc"))
	if !bytes.Equal(pinManifest, pinAfter) || mustGitStack(t, ws, "rev-parse", "HEAD") != beforeRepin || mustGitStack(t, ws, "status", "--porcelain") != "" {
		t.Fatal("repin preview mutated stackspace")
	}

	if err := os.WriteFile(filepath.Join(ws, "dirty.txt"), []byte("dirty"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := runVerbOut(context.Background(), newStackPullCmd()); err == nil || !strings.Contains(err.Error(), "uncommitted") {
		t.Fatalf("dirty preview: %v", err)
	}
}

func TestStackDryRunUnsupportedWriters(t *testing.T) {
	stackDryRun(t)
	for _, makeCmd := range []func() *cobra.Command{newStackInitCmd, newStackAddCmd, newStackRemoveCmd, newStackSetupCmd, newStackCICmd, newStackDepsCmd} {
		cmd := makeCmd()
		t.Run(cmd.Name(), func(t *testing.T) {
			_, err := runVerbOut(context.Background(), cmd)
			if err == nil || !strings.Contains(err.Error(), "--dry-run is not supported") {
				t.Fatalf("expected refusal before discovery or writes: %v", err)
			}
		})
	}
}

func TestStackSeedDirectoryDryRunUnsupported(t *testing.T) {
	stackDryRun(t)
	_, err := runVerbOut(context.Background(), newStackSeedCmd(), "../seed")
	if err == nil || !strings.Contains(err.Error(), "--dry-run is not supported") {
		t.Fatalf("expected refusal before discovery or writes: %v", err)
	}
}

func TestStackDryRunWireAndDoctor(t *testing.T) {
	stackDryRun(t)
	ws := t.TempDir()
	mustGitStack(t, ws, "init", "-q", "-b", "main")
	writeStackManifest(t, ws, `{"josh":"0.0.0-preview-test","repos":{}}`)
	chdir(t, ws)
	before := mustGitStack(t, ws, "status", "--porcelain")
	for _, cmd := range []*cobra.Command{newStackWireCmd(), newStackDoctorCmd()} {
		if cmd.Name() == "doctor" {
			if err := cmd.Flags().Set("fix", "true"); err != nil {
				t.Fatal(err)
			}
		}
		out, err := runVerbOut(context.Background(), cmd)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "would") {
			t.Fatalf("missing preview: %s", out)
		}
		if got := mustGitStack(t, ws, "status", "--porcelain"); got != before {
			t.Fatalf("preview wrote files: %s", got)
		}
	}
}

func TestStackDryRunValidationParity(t *testing.T) {
	previous := dryRun
	t.Cleanup(func() { dryRun = previous })
	ws := t.TempDir()
	mustGitStack(t, ws, "init", "-q", "-b", "main")
	chdir(t, ws)
	for _, malformed := range []bool{false, true} {
		if malformed {
			writeStackManifest(t, ws, `{"repos":`)
		}
		for _, makeCmd := range []func() *cobra.Command{newStackWireCmd, newStackPullCmd, newStackDoctorCmd} {
			cmd := makeCmd()
			// Doctor intentionally supports repositories without a manifest. Compare
			// its regular read-only check there; --fix must still reject malformed input.
			if malformed && cmd.Name() == "doctor" {
				if err := cmd.Flags().Set("fix", "true"); err != nil {
					t.Fatal(err)
				}
			}
			dryRun = false
			_, realErr := runVerbOut(context.Background(), cmd)
			dryRun = true
			out, previewErr := runVerbOut(context.Background(), cmd)
			if fmt.Sprint(realErr) != fmt.Sprint(previewErr) {
				t.Fatalf("%s malformed=%v: real=%v preview=%v", cmd.Name(), malformed, realErr, previewErr)
			}
			if cmd.Name() != "doctor" && (previewErr == nil || strings.Contains(out, "would")) {
				t.Fatalf("%s promised work without a valid manifest: %v\n%s", cmd.Name(), previewErr, out)
			}
		}
	}
	// --fix has the same intentional no-manifest support as plain doctor, but
	// its dry run cannot install anything.
	if err := os.Remove(filepath.Join(ws, "rig.stack.jsonc")); err != nil {
		t.Fatal(err)
	}
	cmd := newStackDoctorCmd()
	if err := cmd.Flags().Set("fix", "true"); err != nil {
		t.Fatal(err)
	}
	dryRun = true
	if _, err := runVerbOut(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
}

func TestStackWireDryRunMissingMembers(t *testing.T) {
	previous := dryRun
	t.Cleanup(func() { dryRun = previous })
	ws := t.TempDir()
	mustGitStack(t, ws, "init", "-q", "-b", "main")
	writeStackManifest(t, ws, `{"repos":{"app":{"upstream":"github.com/acme/app","fork":"github.com/you/app"}}}`)
	chdir(t, ws)
	before := mustGitStack(t, ws, "status", "--porcelain")
	dryRun = false
	if _, err := runVerbOut(context.Background(), newStackWireCmd()); err != nil {
		t.Fatal(err)
	}
	dryRun = true
	out, err := runVerbOut(context.Background(), newStackWireCmd())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "would defer wiring") || !strings.Contains(out, "app") || strings.Contains(out, "would regenerate") {
		t.Fatalf("misleading preview: %s", out)
	}
	if got := mustGitStack(t, ws, "status", "--porcelain"); got != before {
		t.Fatalf("deferred wire wrote files: %s", got)
	}
}

func TestStackCIGuardDryRun(t *testing.T) {
	stackDryRun(t)
	_, err := runVerbOut(context.Background(), newStackCIGuardCmd(), "missing.csproj")
	if err == nil || !strings.Contains(err.Error(), "--dry-run is not supported for stack ci-guard") {
		t.Fatalf("expected refusal: %v", err)
	}
}

func TestStackPushSquashMerge(t *testing.T) {
	if os.Getenv("RIG_STACK_E2E") == "" {
		t.Skip("set RIG_STACK_E2E=1")
	}
	for _, tool := range []string{toolFilter, toolProxy} {
		bin, err := stackJoshToolBin(stackJoshVersion, tool)
		if err != nil || stackJoshInstalled(bin) != nil {
			t.Skipf("no %s installed; run `rig stack doctor --fix` first", tool)
		}
	}
	filter, _ := stackJoshToolBin(stackJoshVersion, toolFilter)

	work := t.TempDir()
	srv := newGitServer(t, filepath.Join(work, "srv"))
	srv.seed(t, "you/app", "app")
	upstream := srv.path("you/app")
	tip := strings.TrimSpace(mustGitStack(t, upstream, "rev-parse", "main"))

	// A stackspace shaped the way init makes one, without the proxy: the
	// upstream history run through the same :prefix filter, merged in under
	// the prefix with --no-ff, and the cursor recorded at the tip.
	ws := filepath.Join(work, "stackspace")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, ws, "init", "-q", "-b", "main")
	setGitIdentity(t, ws, "t", "t@t")
	writeStackManifest(t, ws, fmt.Sprintf(`{
  "repos": { "app": { "upstream": %[1]q, "fork": %[1]q, "upstreamBranch": "main", "owned": true } },
  "lastSync": { "app": %[2]q }
}`, srv.spec("you/app"), tip))
	mustGitStack(t, ws, "add", "-A")
	mustGitStack(t, ws, "commit", "-qm", "manifest")
	mustGitStack(t, ws, "fetch", "-q", "--no-tags", upstream, "main")
	prefixed := exec.Command(filter, stackPrefixFilter("app"), "--update", "refs/rigsmith/test/import", "FETCH_HEAD")
	prefixed.Dir = ws
	if out, err := prefixed.CombinedOutput(); err != nil {
		t.Fatalf("josh-filter :prefix=app: %v\n%s", err, out)
	}
	mustGitStack(t, ws, "merge", "-q", "--allow-unrelated-histories", "--no-ff", "-m",
		"stack: import app @ "+short(tip), "refs/rigsmith/test/import")

	mustGitStack(t, upstream, "config", "receive.denyNonFastForwards", "false")
	for i := 1; i <= 5; i++ {
		if err := os.WriteFile(filepath.Join(ws, "app", "src", "app.txt"), []byte(fmt.Sprintf("app %d\n", i)), 0o644); err != nil {
			t.Fatal(err)
		}
		mustGitStack(t, ws, "commit", "-qam", fmt.Sprintf("app: change %d", i))
	}
	chdir(t, ws)
	ctx := context.Background()
	if out, err := runVerbOut(ctx, newStackSendCmd(), "app", "some-topic"); err != nil {
		t.Fatalf("propose: %v\n%s", err, out)
	}
	proposed := strings.TrimSpace(mustGitStack(t, upstream, "rev-parse", "refs/heads/stack/some-topic"))
	tree := strings.TrimSpace(mustGitStack(t, upstream, "rev-parse", proposed+"^{tree}"))
	squash := strings.TrimSpace(mustGitStack(t, ws, "commit-tree", tree, "-p", tip, "-m", "squash"))
	mustGitStack(t, ws, "push", upstream, squash+":refs/heads/main")
	if out, err := runVerbOut(ctx, newStackPullCmd(), "app"); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	stackDryRun(t)
	if out, err := runVerbOut(ctx, newStackPushCmd(), "app"); err != nil || !strings.Contains(out, "nothing to push") {
		t.Fatalf("squash push: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(ws, "app", "src", "app.txt"), []byte("new work\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, ws, "commit", "-qam", "app: new work")
	if out, err := runVerbOut(ctx, newStackPushCmd(), "app"); err != nil || !strings.Contains(out, "app: new work") || strings.Contains(out, "app: change") {
		t.Fatalf("new push: %v\n%s", err, out)
	}

	preview, err := runVerbOut(ctx, newStackPushCmd(), "app")
	if err != nil {
		t.Fatal(err)
	}
	dryRun = false
	if out, err := runVerbOut(ctx, newStackPushCmd(), "app"); err != nil {
		t.Fatalf("real push: %v\n%s", err, out)
	}
	pushed := strings.TrimSpace(mustGitStack(t, upstream, "rev-parse", "main"))
	if !strings.Contains(preview, short(pushed)) {
		t.Fatalf("preview differs from real push: %s vs %s", preview, pushed)
	}
	if parent := strings.TrimSpace(mustGitStack(t, upstream, "rev-parse", "main^")); parent != squash {
		t.Fatalf("new work not directly on squash: %s", parent)
	}
	if out, err := runVerbOut(ctx, newStackRemoveCmd(), "app"); err != nil {
		t.Fatalf("rm: %v\n%s", err, out)
	}
	add := newStackAddCmd()
	if err := add.Flags().Set("owned", "true"); err != nil {
		t.Fatal(err)
	}
	if err := add.Flags().Set("as", "app"); err != nil {
		t.Fatal(err)
	}
	if out, err := runVerbOut(ctx, add, srv.spec("you/app")); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	dryRun = true
	if out, err := runVerbOut(ctx, newStackPushCmd(), "app"); err != nil || !strings.Contains(out, "nothing to push") {
		t.Fatalf("rm/add push: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(ws, "app", "src", "app.txt"), []byte("after re-add\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustGitStack(t, ws, "commit", "-qam", "app: after re-add")
	if out, err := runVerbOut(ctx, newStackPushCmd(), "app"); err != nil || !strings.Contains(out, "app: after re-add") || strings.Contains(out, "stack: remove") || strings.Contains(out, "stack: cursor") {
		t.Fatalf("new rm/add push: %v\n%s", err, out)
	}
}
