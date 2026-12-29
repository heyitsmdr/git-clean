# git-clean

A CLI tool that syncs your local git branches with origin — switches to mainline, pulls the latest, and prunes branches that have been merged and deleted from the remote.

## What it does

Run `git-clean` from inside any git repository and it will:

1. **Switch to mainline** — checks out your default branch (`main`, `master`, etc.), detected automatically from `origin/HEAD`
2. **Fetch and rebase** — runs `git fetch --prune origin` followed by a rebase onto `origin/<mainline>`
3. **Prune stale branches** — deletes any local branch whose remote counterpart is gone, printing each old commit SHA so it can be restored (branches not merged into mainline are flagged `[unmerged]`)
4. **List remaining branches** — prints your surviving feature branches so you know where things stand

Branches that were never pushed to a remote are left untouched.

## Installation

```sh
go install github.com/heyitsmdr/git-clean@latest
```

Or build from source:

```sh
git clone https://github.com/heyitsmdr/git-clean.git
cd git-clean
go build -o git-clean .
```

## Usage

```sh
git-clean [flags]
```

### Flags

| Flag | Long form | Description |
|------|-----------|-------------|
| `-D` | `--delete` | Force-delete **all** local non-mainline branches, not just stale ones |
| `-R` | `--remote` | Also delete the corresponding remote branches (requires `-D`) |

### Examples

```sh
# Standard cleanup — prune branches gone from origin
git-clean

# Wipe all local feature branches
git-clean -D

# Wipe all local feature branches and their remotes
git-clean -D -R
git-clean --delete --remote
```

## Notes

- **Squash merges** — branches merged via squash are not detected as merged (the squash commit has a different hash). If the remote branch has been deleted, the local branch is still cleaned up, but it is flagged `[unmerged]`.
- **Undoing a deletion** — each deleted branch is printed with its old SHA; restore it with `git branch <name> <sha>`.
- **Worktrees** — branches checked out in another worktree are never deleted.
- **Untracked local branches** — normal cleanup only removes a branch whose upstream is the same-named branch on `origin` and is now gone. Anything else, including a branch created from `origin/main` or another remote branch, is only removed when `-D` is explicitly passed.
- **Authentication** — `fetch` and remote deletion delegate to the `git` binary, so your existing SSH keys, agents, and credential helpers work as normal.

## Requirements

- Go 1.25.5+
- `git` available in `$PATH`
