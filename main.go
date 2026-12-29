package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// ANSI color codes
const (
	colorReset = "\033[0m"
	colorRed   = "\033[31m"
	colorGreen = "\033[32m"
	colorBlue  = "\033[34m"
	colorCyan  = "\033[36m"
	colorWhite = "\033[97m"
	colorBold  = "\033[1m"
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

// branch describes a local branch and its upstream tracking state.
type branch struct {
	name     string
	sha      string // abbreviated tip commit
	upstream string // full upstream ref, or "" if none is configured
	gone     bool   // upstream is configured but no longer exists
}

// stale reports whether the branch was pushed to origin and has since been
// deleted there. The upstream must have the same name as the branch: one
// created with `git checkout -b foo origin/bar` tracks bar without ever having
// been pushed, so bar disappearing says nothing about foo.
func (b branch) stale() bool {
	return b.gone && b.upstream == "refs/remotes/origin/"+b.name
}

// gitRun runs git with its output passed through to the terminal.
func gitRun(args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// gitOutput runs git and returns its stdout without the trailing newline.
// Errors include stderr.
func gitOutput(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C") // "[gone]" is localized
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
			err = errors.New(strings.TrimSpace(string(exitErr.Stderr)))
		}
		return "", err
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}

func refExists(ref string) bool {
	_, err := gitOutput("show-ref", "--verify", "--quiet", ref)
	return err == nil
}

// mainlineBranch detects the mainline branch.
func mainlineBranch() (string, error) {
	// Try origin/HEAD first (symbolic ref → refs/remotes/origin/<branch>)
	if target, err := gitOutput("symbolic-ref", "--quiet", "refs/remotes/origin/HEAD"); err == nil {
		if name, ok := strings.CutPrefix(target, "refs/remotes/origin/"); ok {
			return name, nil
		}
	}

	// Fall back to checking whether common branch names exist as refs.
	for _, candidate := range []string{"main", "master", "develop", "trunk"} {
		if refExists("refs/heads/" + candidate) {
			return candidate, nil
		}
	}

	return "", errors.New("could not detect mainline branch")
}

// currentBranch returns the checked-out branch, or "" if HEAD is detached.
func currentBranch() string {
	ref, err := gitOutput("symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(ref, "refs/heads/")
}

// localBranches returns all local branches.
func localBranches() ([]branch, error) {
	out, err := gitOutput("for-each-ref",
		"--format=%(refname:lstrip=2)%09%(objectname:short)%09%(upstream)%09%(upstream:track)",
		"refs/heads")
	if err != nil {
		return nil, err
	}
	var branches []branch
	for line := range strings.Lines(out) {
		f := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		if len(f) != 4 {
			return nil, fmt.Errorf("unexpected for-each-ref output: %q", line)
		}
		branches = append(branches, branch{name: f[0], sha: f[1], upstream: f[2], gone: f[3] == "[gone]"})
	}
	return branches, nil
}

// isMerged reports whether the branch tip is reachable from mainline.
func isMerged(name, mainline string) bool {
	_, err := gitOutput("merge-base", "--is-ancestor", "refs/heads/"+name, "refs/heads/"+mainline)
	return err == nil
}

// deleteBranch force-deletes a local branch and reports the outcome, including
// the old tip so the branch can be restored with `git branch <name> <sha>`.
// Git refuses if the branch is checked out in another worktree.
func deleteBranch(b branch, note string) bool {
	if _, err := gitOutput("branch", "-D", "--", b.name); err != nil {
		fmt.Printf("  %s could not delete %s: %v\n", red("✗"), b.name, err)
		return false
	}
	fmt.Printf("  %s deleted %s (was %s)%s\n", green("-"), b.name, b.sha, note)
	return true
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

	if _, err := gitOutput("rev-parse", "--git-dir"); err != nil {
		fatal("%v", err)
	}

	mainline, err := mainlineBranch()
	if err != nil {
		fatal("%v", err)
	}

	fmt.Printf("\n%s  %s\n\n", colorBold+"🧹 git-clean"+colorReset, cyan("mainline: "+mainline))

	// ── 1. Switch to mainline ──────────────────────────────────────────────────
	if currentBranch() != mainline {
		step("→", fmt.Sprintf("Switching to %s…", mainline))
		if err := gitRun("checkout", mainline); err != nil {
			fatal("checkout %s failed: %v", mainline, err)
		}
		ok(fmt.Sprintf("Switched to %s.", mainline))
	} else {
		ok(fmt.Sprintf("Already on %s.", mainline))
	}

	// ── 2. Fetch + rebase ─────────────────────────────────────────────────────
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

	// ── 3. Delete local branches ──────────────────────────────────────────────
	locals, err := localBranches()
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

		for _, b := range locals {
			if b.name == mainline {
				continue
			}
			if deleteRemote && refExists("refs/remotes/origin/"+b.name) {
				if err := gitRun("push", "origin", "--delete", b.name); err != nil {
					fmt.Printf("  %s could not delete remote %s: %v\n", red("✗"), b.name, err)
				}
			}
			if deleteBranch(b, "") {
				deleted++
			} else {
				skipped++
			}
		}
	} else {
		step("→", "Removing local branches that no longer exist on origin…")
		for _, b := range locals {
			if b.name == mainline || !b.stale() {
				continue
			}
			note := ""
			if !isMerged(b.name, mainline) {
				note = " " + red("[unmerged]")
			}
			if deleteBranch(b, note) {
				deleted++
			} else {
				skipped++
			}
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
	remaining, err := localBranches()
	if err != nil {
		fatal("could not list local branches: %v", err)
	}
	step("→", "Local feature branches:")
	any := false
	for _, b := range remaining {
		if b.name == mainline {
			continue
		}
		fmt.Printf("  %s\n", white(b.name))
		any = true
	}
	if !any {
		fmt.Printf("  %s\n", white("(none)"))
	}

	fmt.Printf("\n%s\n\n", green("🧹 Done."))
}
