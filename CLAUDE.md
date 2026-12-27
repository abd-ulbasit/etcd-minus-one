# Working in this repository

**etcd minus one** breaks one etcd promise at a time in front of a real Kubernetes API server and records what happens.
Read [docs/PRD.md](docs/PRD.md) first.

## How we work

All code here is written and reviewed by Claude, and merged without waiting for the owner. The owner decides what
gets built and must be able to explain every part. That makes two things matter more than speed: code that is easy
to read, and checks that can be trusted.

1. **The PRD decides.** [docs/PRD.md](docs/PRD.md) says what to build and what not to. The owner accepted it on 2026-12-23. On 2026-12-26 the owner decided to stop after milestone 2 for now: start no later milestone without a new yes from the owner. If the code and the PRD disagree, the PRD changes first, in a pull request of its own that says why. If one of its stop rules applies, stop and tell the owner.
2. **Keep the judge apart.** The judge is the fixed definitions and milestones in the PRD, everything in `specs/`, and every check that decides pass or fail. A change to it gets a pull request of its own, never mixed with the code it judges, and says what becomes stricter or clearer. Making it weaker needs the owner's yes. Nobody but the owner touches the owner's predictions.
3. **A check counts only after it has failed.** For every new check, show it catching a mistake planted on purpose, in the same change.
4. **`docs/NOTEBOOK.md` belongs to the owner.** Claude may add an empty entry to fill in. It never writes the predictions or the explanations.

## How a milestone is built

1. **Design**, by the strongest model with high effort. It writes `docs/milestones/N.md`, two pages at most: the parts and how they fit, which test proves each one, how it could pass while being wrong, and a list of small tasks. A second agent of the same strength tries to break the design before any code is written.
2. **Build**, by a cheaper model. One task, one branch, one pull request. The test comes first: see it fail, then make it pass.
3. **Review**, by the strongest model with high effort, in a fresh session that gets the change, the design and the PRD, but not the builder's explanation. It runs the code and plants at least one mistake. Every finding is fixed, or answered in the pull request.
4. **Merge** only when every check is green and no finding is open.
5. **Close.** On a fresh clone, an agent that knows only the README repeats the milestone's "Done when". The result goes into `docs/milestones/N.md`, and only then is the milestone closed on GitHub.

Results do not wait for the owner's predictions. Say where they are, and do not repeat them in messages to the owner before the owner has filled in the sheet or asked.

## Tests

- At least 85% of the statements in every package except `main`, checked by `make check`. That is a floor, not the goal: it shows what ran, not what was checked.
- Code that decides a verdict also gets mutation tests: change one line at a time, and a test must fail. A change that survives gets a test or a written reason.
- Code that reads files or messages gets a fuzz test. Code that depends on the order of events gets tests with many random orders and a printed seed.
- Where there is a model, the stories it produces are replayed against the real code.
- A test that sometimes fails is a bug. Find the cause. Never retry until it is green.

## Code

- Plain Go, standard library first. Each new dependency needs its reason in the commit message.
- One job per package. A function fits on a screen. A file over about 300 lines needs splitting.
- No reflection, no code generation, no generics or interfaces with one user. The boring way wins.
- Every package opens with a comment that says what it does, why it exists, and what would go wrong if it were wrong.
- Comments explain why. Names explain what.
- Errors say what was being done and with which input. No silent fallbacks.
- `make check` for every change. Also `make specs` when `specs/` changes, and `make baseline` when `cmd/`, `lab/` or `contract/` changes. CI runs all three, and the mutation, fuzz and row tests too.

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
