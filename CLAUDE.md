# Working in this repository

**etcd minus one** breaks one etcd promise at a time in front of a real Kubernetes API server and records what happens.
Read [docs/PRD.md](docs/PRD.md) first.

## How we work

All code here is written by Claude. The owner decides what gets built, reviews every change, and must be able to
explain every part. That makes two things matter more than speed: code that is easy to read, and checks that
can be trusted.

1. **The PRD decides.** [docs/PRD.md](docs/PRD.md) says what to build and what not to. If the code and the PRD disagree, stop and ask. Do not start a milestone the owner has not said yes to.
2. **Do not touch the judge.** These change only when the owner asks: the fixed definitions and milestones in the PRD, everything in `specs/`, the owner's predictions, and any check that decides pass or fail. Never weaken a check to make it pass. If a check looks wrong, say so and stop.
3. **A check counts only after it has failed.** For every new check, show it catching a mistake planted on purpose, in the same change.
4. **`docs/NOTEBOOK.md` belongs to the owner.** Claude may add an empty entry to fill in. It never writes the predictions or the explanations.

## Code

- Plain Go, standard library first. Each new dependency needs its reason in the commit message.
- One job per package. A function fits on a screen. A file over about 300 lines needs splitting.
- No reflection, no code generation, no generics or interfaces with one user. The boring way wins.
- Every package opens with a comment that says what it does, why it exists, and what would go wrong if it were wrong.
- Comments explain why. Names explain what.
- Errors say what was being done and with which input. No silent fallbacks.
- `make check` for every change. Also `make specs` when `specs/` changes, and `make baseline` when `cmd/`, `lab/` or `contract/` changes. CI runs all three.

## Changes

- Small: aim for under 300 changed lines, not counting generated files or test data.
- Each description has three short parts: **how it works**, **how I know it works** (command and result), **what to look at closely**.
- Say plainly what was not tested.

## Words

- Short sentences, everyday words, no em dashes.
- Every number comes from a file in this repository or a linked source. Never from memory.
- No secrets, tokens, addresses, personal details or home paths in files, logs or recordings.
- Credit earlier work by name and link. Never write "first" or "only".

## Only in this project

- Kubernetes and etcd stay unmodified. The proxy, `minus`, is our only code in the path.
- `minus` changes nothing unless its one flag matches. The clean run always goes through it too.
- Every break has its legal twin, run the same way, or a written reason why there is none.
- We never build our own checker while etcd's works. If its verdict surprises us, we look for our mistake first.
- `specs/watch.qnt` stays under about 150 lines. Add to it only when we remove the promise that needs it.
- Say "in our runs", never "Kubernetes always". Never write that something is proven correct.
