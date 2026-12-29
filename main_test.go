package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain lets the test binary stand in for git-clean when re-executed.
func TestMain(m *testing.M) {
	if os.Getenv("GIT_CLEAN_TEST_RUN_MAIN") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func runClean(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CLEAN_TEST_RUN_MAIN=1")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func mustClean(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := runClean(t, dir, args...)
	if err != nil {
		t.Fatalf("git-clean %v: %v\n%s", args, err, out)
	}
	return out
}

// newRepo returns a clone, on main with one commit, of a fresh bare origin.
func newRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "test")
		t.Setenv("GIT_"+who+"_EMAIL", "test@example.com")
	}
	root := t.TempDir()
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", "origin.git")
	gitIn(t, root, "init", "-q", "-b", "main", "repo")
	repo := filepath.Join(root, "repo")
	gitIn(t, repo, "remote", "add", "origin", filepath.Join(root, "origin.git"))
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "initial")
	gitIn(t, repo, "push", "-q", "-u", "origin", "main")
	gitIn(t, repo, "remote", "set-head", "origin", "main")
	return repo
}

// addBranch creates a branch from start with one commit, leaving it checked out.
func addBranch(t *testing.T, repo, name, start string) {
	t.Helper()
	gitIn(t, repo, "checkout", "-q", "-b", name, start)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "work on "+name)
}

func push(t *testing.T, repo, name string) {
	t.Helper()
	gitIn(t, repo, "push", "-q", "-u", "origin", name)
}

// deleteOnOrigin deletes a branch in the bare repo, so the clone only learns
// about it when git-clean fetches.
func deleteOnOrigin(t *testing.T, repo, name string) {
	t.Helper()
	gitIn(t, filepath.Join(repo, "..", "origin.git"), "branch", "-D", name)
}

func assertBranches(t *testing.T, repo string, want ...string) {
	t.Helper()
	got := gitIn(t, repo, "for-each-ref", "--format=%(refname:lstrip=2)", "refs/heads")
	if w := strings.Join(want, "\n"); got != w {
		t.Errorf("local branches:\n%s\nwant:\n%s", got, w)
	}
}

func TestDeletesStaleBranchAndPrintsSHA(t *testing.T) {
	repo := newRepo(t)
	addBranch(t, repo, "feature", "main")
	push(t, repo, "feature")
	sha := gitIn(t, repo, "rev-parse", "--short", "HEAD")
	deleteOnOrigin(t, repo, "feature")

	out := mustClean(t, repo)

	assertBranches(t, repo, "main")
	if want := "deleted feature (was " + sha + ")"; !strings.Contains(out, want) {
		t.Errorf("output missing %q:\n%s", want, out)
	}
	if !strings.Contains(out, "[unmerged]") {
		t.Errorf("output should flag the unmerged branch:\n%s", out)
	}
}

func TestMergedStaleBranchIsNotFlagged(t *testing.T) {
	repo := newRepo(t)
	addBranch(t, repo, "feature", "main")
	push(t, repo, "feature")
	gitIn(t, repo, "push", "-q", "origin", "feature:main")
	deleteOnOrigin(t, repo, "feature")

	out := mustClean(t, repo)

	assertBranches(t, repo, "main")
	if strings.Contains(out, "[unmerged]") {
		t.Errorf("merged branch flagged as unmerged:\n%s", out)
	}
}

func TestKeepsBranchesNotDeletedOnOrigin(t *testing.T) {
	repo := newRepo(t)
	addBranch(t, repo, "pushed", "main")
	push(t, repo, "pushed")
	addBranch(t, repo, "no-upstream", "main")
	addBranch(t, repo, "tracks-main", "origin/main")

	mustClean(t, repo)

	assertBranches(t, repo, "main", "no-upstream", "pushed", "tracks-main")
}

// A never-pushed branch started from someone else's remote branch must survive
// that remote branch being deleted.
func TestKeepsUnpushedBranchWhenItsBaseIsDeleted(t *testing.T) {
	repo := newRepo(t)
	addBranch(t, repo, "base", "main")
	push(t, repo, "base")
	addBranch(t, repo, "stacked", "origin/base")
	deleteOnOrigin(t, repo, "base")

	mustClean(t, repo)

	assertBranches(t, repo, "main", "stacked")
}

func TestKeepsBranchCheckedOutInAnotherWorktree(t *testing.T) {
	for _, args := range [][]string{nil, {"-D"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			repo := newRepo(t)
			addBranch(t, repo, "feature", "main")
			push(t, repo, "feature")
			gitIn(t, repo, "checkout", "-q", "main")
			gitIn(t, repo, "worktree", "add", "-q", filepath.Join(repo, "..", "wt"), "feature")
			deleteOnOrigin(t, repo, "feature")

			out := mustClean(t, repo, args...)

			assertBranches(t, repo, "feature", "main")
			if !strings.Contains(out, "could not delete feature") {
				t.Errorf("output should report the kept branch:\n%s", out)
			}
		})
	}
}

func TestRunsInsideLinkedWorktree(t *testing.T) {
	repo := newRepo(t)
	addBranch(t, repo, "stale", "main")
	push(t, repo, "stale")
	deleteOnOrigin(t, repo, "stale")
	// Keep main free so the linked worktree can check it out.
	gitIn(t, repo, "checkout", "-q", "--detach")
	wt := filepath.Join(repo, "..", "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "wt-branch", wt, "main")

	mustClean(t, wt)

	assertBranches(t, repo, "main", "wt-branch")
	if got := gitIn(t, wt, "branch", "--show-current"); got != "main" {
		t.Errorf("worktree is on %q, want main", got)
	}
}

func TestForceDelete(t *testing.T) {
	repo := newRepo(t)
	addBranch(t, repo, "local", "main")
	addBranch(t, repo, "pushed", "main")
	push(t, repo, "pushed")

	mustClean(t, repo, "-D", "-R")

	assertBranches(t, repo, "main")
	assertBranches(t, filepath.Join(repo, "..", "origin.git"), "main")
}

func TestOutsideRepository(t *testing.T) {
	out, err := runClean(t, t.TempDir())
	if err == nil || !strings.Contains(out, "not a git repository") {
		t.Errorf("err = %v, output:\n%s", err, out)
	}
}
