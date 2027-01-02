# The 36 runs of milestone 3

Break, twin and clean of rows 1, 4, 5 and 7 in a whole cluster, three times, made by [`cluster.yml`](../../.github/workflows/cluster.yml) on `main`. This page says what counts, and lists every attempt. It was written before the first of them.

## What counts

An attempt is one start of the workflow on `main`. "Re-run" on GitHub makes no evidence. An attempt is never stopped by hand. Before an attempt starts, `check.yml` ran by hand on that commit of `main`, with every job, and was green.

- **One trial of full length comes before the first attempt:** every row once, on a branch, with a copy of the workflow without the guard for `main` and with one repeat. It is no attempt and no evidence. We look at it only to see whether whole runs are accepted, and why not if they are not. It has passed when `verdict agree` refuses only the number of runs, or a twin that answered no. What it shows stays all the same, as of an earlier attempt, by the rule below. If it finds a mistake of ours, that is repaired and the trial is made again. Every trial is listed under "Attempts" too.
- **A job is no evidence** when it does not say "fits": "does not fit" means that it was over one of [the limits](3.md#runs-minutes-evidence-estimates), "cannot tell" that something is missing. Its runs are kept under the name `not-evidence`, and it is listed with its reason. One job alone cannot be made again.
- **The first whole attempt is the evidence.** It is whole when all twelve jobs say "fits", all 36 runs are there and `verdict agree` refuses nothing but a twin that answered no. No attempt is made after it, whatever it shows. If only the last job broke off, `verdict agree` is asked about the same 36 folders elsewhere, and nothing is made again.
- **A no of a twin and breaks that disagree are results.** They go into the table as they are. `verdict agree` accepts a row whose breaks disagree, and a row with a run that has no answer about alerts. It refuses the run of a twin that answered no, and with it the row. The workflow is red then, the attempt can still be whole, and the file of that row says nothing about who noticed. That row then has no nine accepted runs, so milestone 3 is not done as planned: stop and tell the owner.
- **An attempt that is not whole** has a job that did not say "fits", or a run that is missing, or refused for another reason. A no of a clean run is such a reason, and so is "cannot judge" in any run. The cause is found first and written under "Attempts". Then all 36 are made again, not only those of one row.
- **A no of a clean run** shows that something besides the broken promise can give that answer. It was a mistake of ours only if, before the next attempt, a test fails without the repair, the saved files show that the mistake made this no, and a reviewer who has not seen the answers of the breaks agrees. Then the no is listed under "Attempts" with its cause, the pull request that repaired it, and where each of the three can be checked. In every other case the row does not count, as after a no of a twin. Stop then and tell the owner: nothing is made again before they have decided.
- **What an earlier attempt showed stays.** A row's result counts only if all attempts together allow it. No twin of the row in any of them answered no, and no clean run without a repaired cause. And a no of the breaks counts only when every break in all of them answered no to the same question in the same step. A yes of the breaks, such as "right again after the restart", is told with every no that an earlier attempt gave to that question in that step. Only "cannot judge" and runs without answers are left out. This holds for refused runs too, whatever the reason, also for those of a job that did not say "fits": every run that was collected is judged with `verdict run`. The rows that an earlier attempt takes out are listed under "Attempts". The program that writes the table takes them off.
- **A mistake of ours** is treated as in [milestone 2](2-runs.md#when-runs-are-made-again), with 36 runs where that page has 81. A slow machine, or a delay that turned out too long for a twin, is not one.

## Attempts

Every start on `main` is listed here with its link and what came of it, also one that was cancelled or broke off.

- [2027-01-02](https://github.com/abd-ulbasit/etcd-minus-one/actions/runs/53288077099), commit 45a2567. Whole. All twelve jobs said "fits" and took 37 to 38 minutes. All 36 runs were accepted, each with an answer about alerts, and `verdict agree` accepted each of the four rows. Before it, `check.yml` by hand was green on that commit (run 53281754015). When this was written, nobody had looked at what the runs showed.

A start that left no run folder says so at the end of its line, in the words "It left no run folder." Only links to attempts and trials stand in this section: a script holds them against the list of the table.

Trials of full length, which are no evidence:

- [2027-01-02](https://github.com/abd-ulbasit/etcd-minus-one/actions/runs/53257680361), commit c2cc42a of a branch. Passed. All twelve runs were accepted, each with an answer about alerts, and all four jobs said "fits". `verdict agree` refused each row for the number of runs alone. The first step lasted 22.02 to 22.07 minutes, and a job 38 to 39. When this was written, nobody had looked at what the runs showed. The folders are kept.
