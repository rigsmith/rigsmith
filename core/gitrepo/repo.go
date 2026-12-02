// Package gitrepo is rigsmith's git transport: a thin shell over the system git
// (matching core/gitutil's convention — no go-git), shared across the tools.
// rig's worktree/branch/prune commands drive it for worktree management, and
// clauderig drives it for the sync staging repo (a repo that's never ~/.claude
// itself, so redacted + slug-rewritten files are committed and pushed without
// secrets or transforms ever touching the live tree).
package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/rigsmith/rigsmith/core/gitexec"
)

// Repo is a git working tree at Dir.
type Repo struct {
	Dir string
}

// Open returns a Repo if dir is inside a git working tree.
func Open(ctx context.Context, dir string) (*Repo, error) {
	if cachedDiscovery(dir) != nil {
		return &Repo{Dir: dir}, nil
	}
	if _, err := runGit(ctx, dir, "rev-parse", "--git-dir"); err != nil {
		return nil, fmt.Errorf("gitrepo: %s is not a git repo: %w", dir, err)
	}
	return &Repo{Dir: dir}, nil
}

// Init ensures a git repo exists at dir (creating it on `main` with a clauderig
// identity and signing disabled — safe for non-interactive hook runs).
func Init(ctx context.Context, dir string) (*Repo, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if _, err := runGit(ctx, dir, "rev-parse", "--git-dir"); err == nil {
		return &Repo{Dir: dir}, nil
	}
	if _, err := runGit(ctx, dir, "init", "-b", "main"); err != nil {
		return nil, err
	}
	_, _ = runGit(ctx, dir, "config", "commit.gpgsign", "false")
	// A chunked rollout's part sits at <sessions shard>/<long rollout name>.chunks/<64 hex>.part,
	// which under a deep staging directory crosses Windows' 260-character
	// MAX_PATH; git then refuses the add with "Filename too long". Git for
	// Windows honours core.longpaths for exactly this. Windows only, so the
	// repository's config — which the compatibility baseline observes — is
	// unchanged everywhere else.
	if runtime.GOOS == "windows" {
		_, _ = runGit(ctx, dir, "config", "core.longpaths", "true")
	}
	// Set name and email independently so a partial global config (e.g. email set
	// but not name) can't cause "Please tell me who you are" on commit.
	//
	// Named for the toolchain rather than for one of its tools: this repo may be
	// a clauderig backup or a codexrig one, and a CI runner has no identity of
	// its own, so whichever tool happened to call Init would otherwise sign the
	// other's commits.
	if _, err := runGit(ctx, dir, "config", "user.email"); err != nil {
		_, _ = runGit(ctx, dir, "config", "user.email", "rigsmith@localhost")
	}
	if _, err := runGit(ctx, dir, "config", "user.name"); err != nil {
		_, _ = runGit(ctx, dir, "config", "user.name", "rigsmith")
	}
	return &Repo{Dir: dir}, nil
}

// Clone clones url into dir and returns the Repo.
func Clone(ctx context.Context, url, dir string) (*Repo, error) {
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return nil, err
	}
	if _, err := runGit(ctx, parent, "clone", url, filepath.Base(dir)); err != nil {
		return nil, err
	}
	return &Repo{Dir: dir}, nil
}

// SetRemote sets (or updates) a named remote URL.
func (r *Repo) SetRemote(ctx context.Context, name, url string) error {
	if r.HasRemote(ctx, name) {
		_, err := runGit(ctx, r.Dir, "remote", "set-url", name, url)
		return err
	}
	_, err := runGit(ctx, r.Dir, "remote", "add", name, url)
	return err
}

// HasRemote reports whether a named remote exists.
// EnsureRemote makes name point at url, adding it or repointing it. SetRemote
// only adds, so a caller that wanted "the remote IS this" had to check first
// and, in practice, skipped the repoint.
func (r *Repo) EnsureRemote(ctx context.Context, name, url string) error {
	if r.HasRemote(ctx, name) {
		_, err := runGit(ctx, r.Dir, "remote", "set-url", name, url)
		return err
	}
	return r.SetRemote(ctx, name, url)
}

func (r *Repo) HasRemote(ctx context.Context, name string) bool {
	_, err := runGit(ctx, r.Dir, "remote", "get-url", name)
	return err == nil
}

// StageAll stages every change (additions, modifications, deletions).
func (r *Repo) StageAll(ctx context.Context) error {
	_, err := runGit(ctx, r.Dir, "add", "-A")
	return err
}

// Dirty reports whether the working tree differs from HEAD (staged or not).
func (r *Repo) Dirty(ctx context.Context) (bool, error) {
	return r.DirtyExcluding(ctx)
}

// DirtyExcluding is Dirty with the given paths ignored — for trees that carry
// bookkeeping the caller doesn't consider "changes", so an untracked line there
// doesn't read as unfinished work. Paths are relative to the repo root and
// exclude whole subtrees.
func (r *Repo) DirtyExcluding(ctx context.Context, exclude ...string) (bool, error) {
	args := []string{"status", "--porcelain"}
	if len(exclude) > 0 {
		args = append(args, "--", ".")
		for _, p := range exclude {
			args = append(args, ":(exclude)"+p)
		}
	}
	out, err := runGit(ctx, r.Dir, args...)
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) != "", nil
}

// AheadBehind counts the commits HEAD has that remote/branch does not, and vice
// versa. Local-only: it reads the remote-TRACKING ref, so it never touches the
// network and never blocks — which is what lets `status` and `doctor` call it.
//
// The consequence of that is worth stating: `behind` is only as fresh as the
// last fetch, so it is a lower bound. `ahead` does not have that problem, and
// ahead is the number that matters — commits that never left this machine.
//
// A missing remote-tracking ref (never fetched, or a remote configured but never
// pushed to) reports known=false. That third state matters in both directions:
// "cannot tell" must not render as lost work, and it must not render as "up to
// date with origin/main" either — a repo that has committed for a week against a
// remote it has never reached would otherwise look perfectly healthy.
func (r *Repo) AheadBehind(ctx context.Context, remote, branch string) (ahead, behind int, known bool, err error) {
	ref := remote + "/" + branch
	if _, verr := runGit(ctx, r.Dir, "rev-parse", "--verify", "--quiet", ref); verr != nil {
		return 0, 0, false, nil
	}
	out, err := runGit(ctx, r.Dir, "rev-list", "--left-right", "--count", ref+"...HEAD")
	if err != nil {
		return 0, 0, false, err
	}
	fields := strings.Fields(out)
	if len(fields) != 2 {
		return 0, 0, false, fmt.Errorf("rev-list --count: unexpected output %q", strings.TrimSpace(out))
	}
	if behind, err = strconv.Atoi(fields[0]); err != nil {
		return 0, 0, false, err
	}
	if ahead, err = strconv.Atoi(fields[1]); err != nil {
		return 0, 0, false, err
	}
	return ahead, behind, true, nil
}

// Commit stages everything and commits with msg. It returns changed=false (and
// makes no commit) when the tree is clean — the empty-commit guard, so a no-op
// sync produces no noise. Signing is disabled for hook-safety.
func (r *Repo) Commit(ctx context.Context, msg string) (changed bool, err error) {
	if err := r.StageAll(ctx); err != nil {
		return false, err
	}
	dirty, err := r.Dirty(ctx)
	if err != nil || !dirty {
		return false, err
	}
	_, err = runGit(ctx, r.Dir, "-c", "commit.gpgsign=false", "commit", "-m", msg)
	return err == nil, err
}

// CommitPaths commits only the named paths, leaving whatever else the work tree
// or the index is holding exactly where it is.
//
// Distinct from Commit, which stages everything: a tool recording one fact of
// its own must not sweep a user's half-finished edits into the commit that
// records it. changed=false when those paths hold nothing new, so a caller can
// record unconditionally without producing empty commits. Signing is disabled
// for hook-safety, as in Commit.
func (r *Repo) CommitPaths(ctx context.Context, msg string, paths ...string) (changed bool, err error) {
	if len(paths) == 0 {
		return false, nil
	}
	// Asked before committing rather than read out of the failure afterwards:
	// git reports "nothing to commit" on stdout and exits non-zero, so the error
	// a caller sees carries no message at all and a no-op is indistinguishable
	// from a real failure.
	status, err := runGit(ctx, r.Dir, append([]string{"status", "--porcelain", "--"}, paths...)...)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(status) == "" {
		return false, nil
	}
	// Staged first, because `git commit -- <path>` refuses a path git does not
	// know yet: the status above reports an untracked file as a change, and
	// without this the call would detect it and then fail to record it. Only
	// the named paths are added, so anything else already staged stays staged.
	if _, err := runGit(ctx, r.Dir, append([]string{"add", "--"}, paths...)...); err != nil {
		return false, err
	}
	args := append([]string{"-c", "commit.gpgsign=false", "commit", "-m", msg, "--"}, paths...)
	if _, err := runGit(ctx, r.Dir, args...); err != nil {
		return false, err
	}
	return true, nil
}

// CurrentBranch returns the checked-out branch name.
func (r *Repo) CurrentBranch(ctx context.Context) (string, error) {
	out, err := runGit(ctx, r.Dir, "rev-parse", "--abbrev-ref", "HEAD")
	return strings.TrimSpace(out), err
}

// Head returns the HEAD commit hash.
func (r *Repo) Head(ctx context.Context) (string, error) {
	out, err := runGit(ctx, r.Dir, "rev-parse", "HEAD")
	return strings.TrimSpace(out), err
}

// DirtyPaths lists the work-tree paths git reports as changed or untracked,
// for callers that need to know *what* is dirty rather than merely whether.
func (r *Repo) DirtyPaths(ctx context.Context) ([]string, error) {
	out, err := runGit(ctx, r.Dir, "status", "--porcelain", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	var paths []string
	origin := false // the next record is a rename/copy source, not a status line
	for _, entry := range strings.Split(out, "\x00") {
		if entry == "" {
			continue
		}
		// Porcelain v1 -z reads "XY <path>", except that a rename or copy adds
		// the path it came from as its own status-less record: trimming three
		// bytes off that one would mangle the name rather than decode it.
		if origin {
			paths = append(paths, entry)
			origin = false
			continue
		}
		if len(entry) > 3 {
			paths = append(paths, entry[3:])
			origin = entry[0] == 'R' || entry[0] == 'C' || entry[1] == 'R' || entry[1] == 'C'
			continue
		}
		paths = append(paths, entry)
	}
	return paths, nil
}

// Unborn reports whether HEAD points at a branch with no commits yet — a fresh
// `git init`. Merges behave differently there (git fast-forwards instead of
// creating a merge commit), so callers that need real merge topology check it.
func (r *Repo) Unborn(ctx context.Context) bool {
	_, err := runGit(ctx, r.Dir, "rev-parse", "--verify", "--quiet", "HEAD")
	return err != nil
}

// RevParse resolves a ref (branch, tag, HEAD, SHA) to its full commit hash.
func (r *Repo) RevParse(ctx context.Context, ref string) (string, error) {
	out, err := runGit(ctx, r.Dir, "rev-parse", ref)
	return strings.TrimSpace(out), err
}

// LastCommitMatching returns the newest commit whose message matches pattern as
// an extended regular expression, or "" when none does. Merges are included:
// callers looking for a commit a tool wrote itself need to find it wherever it
// sits in the history.
func (r *Repo) LastCommitMatching(ctx context.Context, pattern string) (string, error) {
	out, err := runGit(ctx, r.Dir, "log", "-1", "--format=%H", "-E", "--grep="+pattern)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// Checkout switches to branch, creating/resetting it when create is set.
func (r *Repo) Checkout(ctx context.Context, branch string, create bool) error {
	args := []string{"checkout"}
	if create {
		args = append(args, "-B")
	}
	args = append(args, branch)
	_, err := runGit(ctx, r.Dir, args...)
	return err
}

// Push pushes the current HEAD to remote's branch.
func (r *Repo) Push(ctx context.Context, remote, branch string) error {
	return r.PushWithOptions(ctx, remote, branch)
}

// PushWithOptions is Push, sending each opt as a push option (`git push -o`).
// Servers that act on a push read them: josh, for one, refuses to create a ref
// it has never seen unless the push says which ref to base it on.
func (r *Repo) PushWithOptions(ctx context.Context, remote, branch string, opts ...string) error {
	args := []string{"push"}
	for _, o := range opts {
		args = append(args, "-o", o)
	}
	args = append(args, remote, "HEAD:"+branch)
	_, err := runGit(ctx, r.Dir, args...)
	return err
}

// FetchObjects fetches a single commit from a URL into the local object store,
// without touching any ref — enough to build on top of it.
func (r *Repo) FetchObjects(ctx context.Context, url, commit string, auth *HTTPAuth) error {
	_, err := runGitStdin(ctx, r.Dir, "", auth.env(), "fetch", "--no-tags", "--no-write-fetch-head", url, commit)
	return err
}

// CommitTree writes a commit with the given tree and single parent, touching no
// ref and no working tree. The caller decides where it goes.
func (r *Repo) CommitTree(ctx context.Context, tree, parent, message string) (string, error) {
	out, err := runGit(ctx, r.Dir, "commit-tree", tree, "-p", parent, "-m", message)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// IsAncestor reports whether ancestor is reachable from descendant — plain
// ancestry, no squash-merge detection (see IsMerged for that). For asking
// whether a branch has been brought up to date with something, where a wrong
// "yes" is the dangerous answer, so a git failure is returned rather than
// guessed at.
func (r *Repo) IsAncestor(ctx context.Context, ancestor, descendant string) (bool, error) {
	code, err := gitExitCode(ctx, r.Dir, "merge-base", "--is-ancestor", ancestor, descendant)
	if err != nil {
		return false, err
	}
	switch code {
	case 0:
		return true, nil
	case 1:
		return false, nil
	default:
		return false, fmt.Errorf("git merge-base --is-ancestor %s %s: exit %d", ancestor, descendant, code)
	}
}

// RebaseOnto replays branch's commits after upstream onto newBase --
// `git rebase --onto <newBase> <upstream> <branch>`. Returns conflicted=true
// when the rebase stops for the user to resolve, having left it in progress.
func (r *Repo) RebaseOnto(ctx context.Context, newBase, upstream, branch string) (conflicted bool, err error) {
	if _, err := runGit(ctx, r.Dir, "rebase", "--onto", newBase, upstream, branch); err != nil {
		if inProgress, _ := r.RebaseInProgress(ctx); inProgress {
			return true, nil
		}
		return false, err
	}
	return false, nil
}

// RebaseInProgress reports whether a rebase is stopped part-way in this repo.
func (r *Repo) RebaseInProgress(ctx context.Context) (bool, error) {
	dir, err := r.gitDir(ctx)
	if err != nil {
		return false, err
	}
	for _, d := range []string{"rebase-merge", "rebase-apply"} {
		if _, err := os.Stat(filepath.Join(dir, d)); err == nil {
			return true, nil
		}
	}
	return false, nil
}

// RebaseAbort undoes a rebase left in progress, putting the branch back.
func (r *Repo) RebaseAbort(ctx context.Context) error {
	_, err := runGit(ctx, r.Dir, "rebase", "--abort")
	return err
}

// BranchesWithPrefix lists local branches whose names start with prefix, in
// git's own order. For showing what is in flight without asking the user to
// remember it.
func (r *Repo) BranchesWithPrefix(ctx context.Context, prefix string) ([]string, error) {
	out, err := runGit(ctx, r.Dir, "for-each-ref", "--format=%(refname:short)", "refs/heads/"+prefix+"*")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			names = append(names, line)
		}
	}
	return names, nil
}

// LogEntry is one commit of a log: its full id and its subject line.
type LogEntry struct {
	SHA     string
	Subject string
}

// LogRange lists the commits reachable from head but not from base, newest
// first — `git log base..head`, subjects only. For saying what a push would
// carry before it carries it: base is what the remote already has, head is
// what it would be moved to.
func (r *Repo) LogRange(ctx context.Context, base, head string) ([]LogEntry, error) {
	// Framed on the first space: a full id never holds one, and git strips
	// newlines from %s, so any byte a subject can carry survives — no
	// separator that a message could happen to contain.
	out, err := runGit(ctx, r.Dir, "log", "--format=%H %s", base+".."+head)
	if err != nil {
		return nil, err
	}
	var entries []LogEntry
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		sha, subject, _ := strings.Cut(line, " ")
		entries = append(entries, LogEntry{SHA: sha, Subject: subject})
	}
	return entries, nil
}

// PushRef pushes an arbitrary commit to a remote ref. auth, when not nil, is
// the credential for remote — the write half of what CredentialFor resolves
// for reads, since a fork that needs a token to read needs it to push too.
func (r *Repo) PushRef(ctx context.Context, remote, commit, ref string, auth *HTTPAuth) error {
	_, err := runGitStdin(ctx, r.Dir, "", auth.env(), "push", remote, commit+":"+ref)
	return err
}

// PushRefForce replaces ref with commit under a lease: the push succeeds when
// the remote ref still holds what we last saw, and is refused when someone else
// has moved it. For callers that legitimately rewrite their own branch — a
// re-synthesized commit replacing the one they pushed before — where a plain
// push would be refused as non-fast-forward but a bare --force would be willing
// to discard another person's work.
func (r *Repo) PushRefForce(ctx context.Context, remote, commit, ref string, auth *HTTPAuth) error {
	// The lease needs the ref's current value: pushing to a URL leaves no
	// remote-tracking ref for git to infer one from, so a bare
	// --force-with-lease=<ref> would have nothing to compare and refuse the
	// push. A ref that does not exist yet needs no lease at all — an ordinary
	// push already fails if someone creates it first.
	expected, err := r.lsRemoteOpt(ctx, remote, ref, auth)
	if err != nil {
		return err
	}
	args := []string{"push"}
	if expected != "" {
		args = append(args, "--force-with-lease="+ref+":"+expected)
	}
	args = append(args, remote, commit+":"+ref)
	_, err = runGitStdin(ctx, r.Dir, "", auth.env(), args...)
	return err
}

// CommitAmendNoEdit folds the currently staged changes into the last commit,
// keeping its message — for callers that must ship a metadata edit (e.g. a
// sync cursor) inside the commit that caused it, as one reviewable unit.
func (r *Repo) CommitAmendNoEdit(ctx context.Context) (string, error) {
	if _, err := runGit(ctx, r.Dir, "commit", "--amend", "--no-edit"); err != nil {
		return "", err
	}
	return r.Head(ctx)
}

// LsRemote resolves ref's SHA on a remote (a name or a URL) without fetching —
// the cheap "has upstream moved past our cursor" probe. ref not found on the
// remote is an error, not an empty result, so a typo'd branch is loud.
func (r *Repo) LsRemote(ctx context.Context, remote, ref string, auth *HTTPAuth) (string, error) {
	sha, err := r.lsRemoteOpt(ctx, remote, ref, auth)
	if err != nil {
		return "", err
	}
	if sha == "" {
		return "", fmt.Errorf("ls-remote %s: ref %q not found", remote, ref)
	}
	return sha, nil
}

// PathInIndex reports whether the index holds anything under path.
//
// Not the same question as whether HEAD holds it: after ReplacePath the index
// carries a directory HEAD has never seen, and after a removal it is HEAD that
// still has one. What the next commit will contain is the index.
func (r *Repo) PathInIndex(ctx context.Context, path string) (bool, error) {
	out, err := runGit(ctx, r.Dir, "ls-files", "-z", "--", path)
	if err != nil {
		return false, err
	}
	return strings.Trim(out, "\x00") != "", nil
}

// ReplacePath makes dir's contents match what commit holds at that path,
// deleting anything present here and absent there. Both the index and the
// worktree are updated, so the result is ready to commit.
//
// Ordinary merging cannot do this: moving a directory *back* to an older
// revision is a merge with an ancestor, which is a no-op however much the trees
// differ.
func (r *Repo) ReplacePath(ctx context.Context, commit, dir string) error {
	// --ignore-unmatch: the path may not exist here at all, which is not an
	// error when the point is to make it match something else. -f: a local
	// modification is exactly what is being replaced, not a reason to stop.
	if _, err := runGit(ctx, r.Dir, "rm", "-rqf", "--ignore-unmatch", "--", dir); err != nil {
		return err
	}
	_, err := runGit(ctx, r.Dir, "checkout", commit, "--", dir)
	return err
}

// LsRemoteRefs resolves several refs on a remote in one round trip, returning
// ref name -> SHA for those that exist. A ref that is absent is simply missing
// from the map rather than an error: callers use this to ask which of a few
// candidate forms a name takes — a tag and its peeled commit, say — where "not
// this one" is the useful answer.
func (r *Repo) LsRemoteRefs(ctx context.Context, remote string, auth *HTTPAuth, refs ...string) (map[string]string, error) {
	out, err := runGitStdin(ctx, r.Dir, "", auth.env(), append([]string{"ls-remote", remote}, refs...)...)
	if err != nil {
		return nil, err
	}
	found := make(map[string]string, len(refs))
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		sha, ref, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if ok && sha != "" {
			found[ref] = sha
		}
	}
	return found, nil
}

// lsRemoteOpt is LsRemote for callers that treat a missing ref as a fact rather
// than a failure — creating it, say — and still need a real error to surface
// when the remote itself is unreachable.
func (r *Repo) lsRemoteOpt(ctx context.Context, remote, ref string, auth *HTTPAuth) (string, error) {
	out, err := runGitStdin(ctx, r.Dir, "", auth.env(), "ls-remote", remote, ref)
	if err != nil {
		return "", err
	}
	fields := strings.Fields(out)
	if len(fields) == 0 {
		return "", nil
	}
	return fields[0], nil
}

// Pull fast-forwards the current branch from remote/branch. It is ff-only so a
// non-interactive (hook) pull never creates a merge commit or leaves conflicts;
// a non-ff divergence surfaces as an error for the caller to resolve.
//
// The fetched commit is named by sha, never as FETCH_HEAD: see FetchRef for
// why a merge of FETCH_HEAD can fast-forward onto another process's fetch.
func (r *Repo) Pull(ctx context.Context, remote, branch string) error {
	fetched, err := r.FetchRef(ctx, remote, branch, nil)
	if err != nil {
		return err
	}
	_, err = runGit(ctx, r.Dir, "merge", "--ff-only", fetched)
	return err
}

// GitDirBytes is the on-disk size of the repo's .git directory — the input to the
// size-based history-squash decision.
func (r *Repo) GitDirBytes(ctx context.Context) (int64, error) {
	gd, err := runGit(ctx, r.Dir, "rev-parse", "--git-dir")
	if err != nil {
		return 0, err
	}
	path := strings.TrimSpace(gd)
	if !filepath.IsAbs(path) {
		path = filepath.Join(r.Dir, path)
	}
	return dirSize(path)
}

func dirSize(path string) (int64, error) {
	var total int64
	err := filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			if info, e := d.Info(); e == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total, err
}

// gitExitCode runs git and returns its exit code (0 = success). It is for
// commands whose non-zero exit is a meaningful answer rather than a failure —
// e.g. `merge-base --is-ancestor` exits 1 for "no". A failure to even run git
// (binary missing, etc.) returns a negative code and the error.
func gitExitCode(ctx context.Context, dir string, args ...string) (int, error) {
	cmd := gitexec.CommandContext(ctx, args...)
	cmd.Dir = dir
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode(), nil
		}
		return -1, err
	}
	return 0, nil
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	return runGitStdin(ctx, dir, "", nil, args...)
}

// runGitStdin is runGit with an optional stdin and extra environment. Secrets
// belong in env, never in args: the error below quotes every argument, and argv
// is readable by any process on the machine.
func runGitStdin(ctx context.Context, dir, stdin string, env []string, args ...string) (string, error) {
	return runGitShown(ctx, dir, stdin, env, args, args...)
}

// runGitShown is runGitStdin whose error names `shown` rather than the
// arguments actually run. For a command whose real argv carries something the
// caller never chose and no one should read back — a private ref named for one
// call, say — the error stays the one the caller asked for: "git fetch origin
// main", not the refspec behind it. It ends up in journals and messages.
func runGitShown(ctx context.Context, dir, stdin string, env []string, shown []string, args ...string) (string, error) {
	cmd := gitexec.CommandContext(ctx, args...)
	cmd.Dir = dir
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	if len(env) > 0 {
		gitexec.SetEnv(cmd, append(os.Environ(), env...))
	}
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(shown, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// RemoveTree deletes dir from the index and the working tree, recursively,
// modified files included — the caller has already decided the directory
// goes. A path that is not tracked is not an error: the point is that it is
// gone.
// RemovePath drops one file from the index and the working tree. Used to
// settle a conflicted path as "gone" — git rm is what tells the merge the
// conflict is resolved, and the file goes so the next add does not bring it back.
func (r *Repo) RemovePath(ctx context.Context, path string) error {
	if _, err := runGit(ctx, r.Dir, "rm", "-qf", "--ignore-unmatch", "--", path); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(r.Dir, filepath.FromSlash(path))); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (r *Repo) RemoveTree(ctx context.Context, dir string) error {
	// Only ever a directory inside this repository — checked before git rm
	// runs, not after: "." would empty the index, and ".git" would take the
	// repository itself.
	full := filepath.Join(r.Dir, filepath.FromSlash(dir))
	rel, err := filepath.Rel(r.Dir, full)
	sep := string(filepath.Separator)
	switch {
	case err != nil, rel == ".", rel == "..", strings.HasPrefix(rel, ".."+sep):
		return fmt.Errorf("refusing to remove %q: not a directory inside the repository", dir)
	case rel == ".git", strings.HasPrefix(rel, ".git"+sep):
		return fmt.Errorf("refusing to remove %q: that is the repository's own metadata", dir)
	}
	if _, err := runGit(ctx, r.Dir, "rm", "-rqf", "--ignore-unmatch", "--", rel); err != nil {
		return err
	}
	// git rm knows only the index: ignored build output and untracked files
	// stay behind, and the next commit would stage the untracked ones. The
	// directory goes too.
	return os.RemoveAll(full)
}

// exitStatus is the exit status behind a runGit error, or -1 when the
// failure was not git's own (the binary missing, the context cancelled).
// git tells "no" from "could not answer" by exit status alone: 1 for a
// question with a negative answer, 128 for one it could not process.
func exitStatus(err error) int {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	return -1
}

// SetRef points ref at sha, creating it if need be.
func (r *Repo) SetRef(ctx context.Context, ref, sha string) error {
	_, err := runGit(ctx, r.Dir, "update-ref", ref, sha)
	return err
}

// IgnoredPaths lists the files under dir that git ignores — build output,
// local environment files: things git never tracked, which a removal of the
// directory takes with it and no history gets back. Relative to the
// repository root, slash-separated.
func (r *Repo) IgnoredPaths(ctx context.Context, dir string) ([]string, error) {
	out, err := runGit(ctx, r.Dir, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--", dir)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths, nil
}

// DeleteRef removes a ref if it exists. A ref that is already absent is fine.
func (r *Repo) DeleteRef(ctx context.Context, ref string) error {
	if _, err := runGit(ctx, r.Dir, "rev-parse", "--verify", "--quiet", ref); err != nil {
		// Exit status 1 is "no such ref", which is the answer wanted;
		// anything else is git not having answered, which is not.
		if exitStatus(err) == 1 {
			return nil
		}
		return err
	}
	_, err := runGit(ctx, r.Dir, "update-ref", "-d", ref)
	return err
}

// MergeBase is the best common ancestor of two commits, or "" when they share
// no history at all — which is an answer, not an error.
func (r *Repo) MergeBase(ctx context.Context, a, b string) (string, error) {
	out, err := runGit(ctx, r.Dir, "merge-base", a, b)
	if err != nil {
		// Exit status 1 is git's "no common ancestor"; 128 is a revision
		// it could not resolve, which must not read as the same answer.
		if exitStatus(err) == 1 {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// Commit is one entry of a history walk: the commit, its parents in order
// (a merge has more than one), and its subject line.
type Commit struct {
	Hash    string
	Parents []string
	Subject string
}

// FirstParentCommits walks rev's first-parent line, newest first — the
// commits made on a branch itself, as opposed to the ones it took in with
// somebody else's history, which sit behind second parents.
func (r *Repo) FirstParentCommits(ctx context.Context, rev string) ([]Commit, error) {
	out, err := runGit(ctx, r.Dir, "log", "--first-parent", "--format=%H %P%x00%s%x00", rev)
	if err != nil {
		return nil, err
	}
	// Records alternate: "hash parents…", then the subject, per commit.
	var commits []Commit
	parts := strings.Split(out, "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		f := strings.Fields(parts[i])
		if len(f) == 0 {
			continue
		}
		commits = append(commits, Commit{Hash: f[0], Parents: f[1:], Subject: parts[i+1]})
	}
	return commits, nil
}

// TopLevelNames lists the entries directly under a revision's root tree.
func (r *Repo) TopLevelNames(ctx context.Context, rev string) ([]string, error) {
	// -z: a name with a space in it is one entry, and nothing gets quoted.
	out, err := runGit(ctx, r.Dir, "ls-tree", "--name-only", "-z", rev)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, n := range strings.Split(out, "\x00") {
		if n != "" {
			names = append(names, n)
		}
	}
	return names, nil
}

// ArchiveTar renders the given paths of a revision as a tar stream — what
// `git archive` produces — so a subset of a tree can be materialised elsewhere
// without a checkout.
func (r *Repo) ArchiveTar(ctx context.Context, rev string, paths []string) ([]byte, error) {
	args := append([]string{"archive", "--format=tar", rev, "--"}, paths...)
	cmd := gitexec.CommandContext(ctx, args...)
	cmd.Dir = r.Dir
	var errb strings.Builder
	cmd.Stderr = &errb
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git archive: %w: %s", err, strings.TrimSpace(errb.String()))
	}
	return out, nil
}

// ReparentCommit preserves a linear commit's tree, author, committer and message
// on a new parent. Signatures cannot survive changed ancestry and are omitted.
// Embedded mergetags describe merge parents, so they are also dropped when
// replacing the parent list, even though stack replay already refuses merges.
func (r *Repo) ReparentCommit(ctx context.Context, commit, parent string) (string, error) {
	raw, err := runGit(ctx, r.Dir, "cat-file", "commit", commit)
	if err != nil {
		return "", err
	}
	headers, message, ok := strings.Cut(raw, "\n\n")
	if !ok {
		return "", fmt.Errorf("invalid commit %s", commit)
	}
	var kept []string
	skip := false
	for _, line := range strings.Split(headers, "\n") {
		if strings.HasPrefix(line, " ") {
			if !skip {
				kept = append(kept, line)
			}
			continue
		}
		skip = strings.HasPrefix(line, "parent ") || strings.HasPrefix(line, "gpgsig ") || strings.HasPrefix(line, "gpgsig-sha256 ") || strings.HasPrefix(line, "mergetag ")
		if !skip {
			kept = append(kept, line)
		}
	}
	kept = append(kept[:1], append([]string{"parent " + parent}, kept[1:]...)...)
	out, err := runGitStdin(ctx, r.Dir, strings.Join(kept, "\n")+"\n\n"+message, nil, "hash-object", "-t", "commit", "-w", "--stdin")
	return strings.TrimSpace(out), err
}
