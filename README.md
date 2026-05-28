# git-clean

A CLI tool that syncs your local git branches with origin — switches to mainline, pulls the latest, and prunes branches that have been merged and deleted from the remote.

## What it does

Run `git-clean` from inside any git repository and it will:

1. **Switch to mainline** — checks out your default branch (`main`, `master`, etc.), detected automatically from `origin/HEAD`
2. **Fetch and rebase** — runs `git fetch --prune origin` followed by a rebase onto `origin/<mainline>`
3. **Prune stale branches** — deletes any local branch whose remote counterpart is gone, with a safe-delete check (branches not yet merged are force-deleted with a warning)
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

- **Squash merges** — branches merged via squash are not detected as merged by the safe-delete check (the squash commit has a different hash). If the remote branch has been deleted, the local branch will still be cleaned up, but it will go through the force-delete path and log a warning.
- **Untracked local branches** — any branch that was never pushed to a remote is skipped during normal cleanup. It is only removed when `-D` is explicitly passed.
- **Authentication** — `fetch` and remote deletion delegate to the `git` binary, so your existing SSH keys, agents, and credential helpers work as normal.

## Requirements

- Go 1.21+
- `git` available in `$PATH`
