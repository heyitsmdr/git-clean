package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
)

// ANSI color codes
const (
	colorReset  = "\033[0m"
	colorRed    = "\033[31m"
	colorGreen  = "\033[32m"
	colorBlue   = "\033[34m"
	colorCyan   = "\033[36m"
	colorWhite  = "\033[97m"
	colorBold   = "\033[1m"
)

func blue(s string) string  { return colorBlue + colorBold + s + colorReset }
func green(s string) string { return colorGreen + colorBold + s + colorReset }
func red(s string) string   { return colorRed + colorBold + s + colorReset }
func cyan(s string) string  { return colorCyan + s + colorReset }
func white(s string) string { return colorWhite + s + colorReset }

func step(icon, msg string) { fmt.Printf("%s %s\n", icon, cyan(msg)) }
func ok(msg string)         { fmt.Printf("%s %s\n", green("✔"), blue(msg)) }

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, red("error: ")+format+"\n", args...)
	os.Exit(1)
}

// openRepo opens the git repository at or above cwd.
func openRepo() (*git.Repository, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	return git.PlainOpenWithOptions(cwd, &git.PlainOpenOptions{DetectDotGit: true})
}

// mainlineBranch detects the mainline branch.
func mainlineBranch(repo *git.Repository) (string, error) {
	// Try origin/HEAD first (symbolic ref → refs/remotes/origin/<branch>)
	ref, err := repo.Reference("refs/remotes/origin/HEAD", false)
	if err == nil && ref.Type() == plumbing.SymbolicReference {
		target := ref.Target().Short() // e.g. "origin/main"
		if branch, ok := strings.CutPrefix(target, "origin/"); ok {
			return branch, nil
		}
	}

	// Fall back to checking whether common branch names exist as refs.
	for _, candidate := range []string{"main", "master", "develop", "trunk"} {
		_, err := repo.Reference(plumbing.NewBranchReferenceName(candidate), false)
		if err == nil {
			return candidate, nil
		}
	}

	return "", fmt.Errorf("could not detect mainline branch")
}

// currentBranch returns the name of the currently checked-out branch.
func currentBranch(repo *git.Repository) (string, error) {
	head, err := repo.Head()
	if err != nil {
		return "", err
	}
	return head.Name().Short(), nil
}

// localBranches returns all local branch names.
func localBranches(repo *git.Repository) ([]string, error) {
	iter, err := repo.Branches()
	if err != nil {
		return nil, err
	}
	var branches []string
	err = iter.ForEach(func(ref *plumbing.Reference) error {
		branches = append(branches, ref.Name().Short())
		return nil
	})
	return branches, err
}

// remoteBranches returns the set of branch names present on origin.
func remoteBranches(repo *git.Repository) (map[string]bool, error) {
	refs, err := repo.References()
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool)
	err = refs.ForEach(func(ref *plumbing.Reference) error {
		if branch, ok := strings.CutPrefix(ref.Name().String(), "refs/remotes/origin/"); ok && branch != "HEAD" {
			set[branch] = true
		}
		return nil
	})
	return set, err
}

// isMerged reports whether branchName's tip commit is reachable from mainlineName.
func isMerged(repo *git.Repository, branchName, mainlineName string) (bool, error) {
	branchRef, err := repo.Reference(plumbing.NewBranchReferenceName(branchName), true)
	if err != nil {
		return false, err
	}
	mainlineRef, err := repo.Reference(plumbing.NewBranchReferenceName(mainlineName), true)
	if err != nil {
		return false, err
	}
	if branchRef.Hash() == mainlineRef.Hash() {
		return true, nil
	}

	// Walk mainline history to see if the branch tip appears.
	logIter, err := repo.Log(&git.LogOptions{From: mainlineRef.Hash()})
	if err != nil {
		return false, err
	}
	target := branchRef.Hash()
	found := false
	err = logIter.ForEach(func(c *object.Commit) error {
		if c.Hash == target {
			found = true
			return storer.ErrStop
		}
		return nil
	})
	return found, err
}

// deleteBranch removes a local branch. When force is false it first verifies
// the branch is fully merged into mainline (mirroring `git branch -d`).
func deleteBranch(repo *git.Repository, name, mainline string, force bool) error {
	if !force {
		merged, err := isMerged(repo, name, mainline)
		if err != nil {
			return fmt.Errorf("merge check: %w", err)
		}
		if !merged {
			return fmt.Errorf("not fully merged")
		}
	}
	if err := repo.Storer.RemoveReference(plumbing.NewBranchReferenceName(name)); err != nil {
		return err
	}
	_ = repo.DeleteBranch(name) // remove tracking config; ignore error if absent
	return nil
}

// gitRun shells out to git for operations go-git doesn't support (fetch, rebase).
func gitRun(args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func main() {
	var deleteAll, deleteRemote bool
	flag.BoolVar(&deleteAll, "D", false, "force-delete all local non-mainline branches")
	flag.BoolVar(&deleteAll, "delete", false, "force-delete all local non-mainline branches")
	flag.BoolVar(&deleteRemote, "R", false, "also delete remote branches (requires -D/--delete)")
	flag.BoolVar(&deleteRemote, "remote", false, "also delete remote branches (requires -D/--delete)")
	flag.Parse()

	if deleteRemote && !deleteAll {
		fatal("-R/--remote requires -D/--delete")
	}

	repo, err := openRepo()
	if err != nil {
		fatal("not a git repository")
	}

	mainline, err := mainlineBranch(repo)
	if err != nil {
		fatal("%v", err)
	}

	fmt.Printf("\n%s  %s\n\n", colorBold+"🧹 git-clean"+colorReset, cyan("mainline: "+mainline))

	// ── 1. Switch to mainline ──────────────────────────────────────────────────
	cur, err := currentBranch(repo)
	if err != nil {
		fatal("could not determine current branch: %v", err)
	}
	if cur != mainline {
		step("→", fmt.Sprintf("Switching to %s…", mainline))
		wt, err := repo.Worktree()
		if err != nil {
			fatal("could not get worktree: %v", err)
		}
		if err := wt.Checkout(&git.CheckoutOptions{
			Branch: plumbing.NewBranchReferenceName(mainline),
		}); err != nil {
			fatal("checkout %s failed: %v", mainline, err)
		}
		ok(fmt.Sprintf("Switched to %s.", mainline))
	} else {
		ok(fmt.Sprintf("Already on %s.", mainline))
	}

	// ── 2. Fetch + rebase (subprocess — go-git lacks auth helpers and rebase) ──
	step("→", "Fetching latest changes from origin…")
	if err := gitRun("fetch", "--prune", "origin"); err != nil {
		fatal("fetch failed: %v", err)
	}
	ok("Fetched and pruned remote-tracking branches.")

	step("→", fmt.Sprintf("Rebasing onto origin/%s…", mainline))
	if err := gitRun("rebase", "origin/"+mainline); err != nil {
		fatal("rebase failed — resolve conflicts then re-run: %v", err)
	}
	ok("Up to date with origin.")

	// Re-open so go-git sees the updated refs written by the git subprocess.
	repo, err = openRepo()
	if err != nil {
		fatal("could not re-open repo: %v", err)
	}

	// ── 3. Delete local branches ──────────────────────────────────────────────
	locals, err := localBranches(repo)
	if err != nil {
		fatal("could not list local branches: %v", err)
	}

	deleted, skipped := 0, 0

	if deleteAll {
		label := "-D"
		if deleteRemote {
			label = "-D -R"
		}
		step("→", fmt.Sprintf("Removing all local non-mainline branches (%s)…", label))

		var remoteSet map[string]bool
		if deleteRemote {
			remoteSet, err = remoteBranches(repo)
			if err != nil {
				fatal("could not list remote branches: %v", err)
			}
		}

		for _, branch := range locals {
			if branch == mainline {
				continue
			}
			if deleteRemote && remoteSet[branch] {
				if err := gitRun("push", "origin", "--delete", branch); err != nil {
					fmt.Printf("  %s could not delete remote %s: %v\n", red("✗"), branch, err)
				}
			}
			if err := deleteBranch(repo, branch, mainline, true); err != nil {
				fmt.Printf("  %s could not delete %s: %v\n", red("✗"), branch, err)
				skipped++
				continue
			}
			deleted++
		}
	} else {
		step("→", "Removing local branches that no longer exist on origin…")
		remotes, err := remoteBranches(repo)
		if err != nil {
			fatal("could not list remote branches: %v", err)
		}
		for _, branch := range locals {
			if branch == mainline || remotes[branch] {
				continue
			}
			// Never pushed to a remote — leave it alone.
			if b, err := repo.Branch(branch); err != nil || b.Remote == "" {
				continue
			}
			err := deleteBranch(repo, branch, mainline, false)
			if err != nil {
				if strings.Contains(err.Error(), "not fully merged") {
					fmt.Printf("  %s %s (unmerged, force-deleting)\n", red("!"), branch)
					err = deleteBranch(repo, branch, mainline, true)
				}
				if err != nil {
					fmt.Printf("  %s could not delete %s: %v\n", red("✗"), branch, err)
					skipped++
					continue
				}
			}
			deleted++
		}
	}

	switch {
	case deleted == 0 && skipped == 0:
		ok("No local branches to remove.")
	case skipped > 0:
		ok(fmt.Sprintf("Deleted %d branch(es); %d could not be removed.", deleted, skipped))
	default:
		ok(fmt.Sprintf("Deleted %d local branch(es).", deleted))
	}

	// ── 4. List remaining feature branches ────────────────────────────────────
	remaining, err := localBranches(repo)
	if err != nil {
		fatal("could not list local branches: %v", err)
	}
	step("→", "Local feature branches:")
	any := false
	for _, branch := range remaining {
		if branch == mainline {
			continue
		}
		fmt.Printf("  %s\n", white(branch))
		any = true
	}
	if !any {
		fmt.Printf("  %s\n", white("(none)"))
	}

	fmt.Printf("\n%s\n\n", green("🧹 Done."))
}
