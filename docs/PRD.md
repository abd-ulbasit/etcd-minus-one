# etcd minus one: what we are building

Status: accepted by the owner on 2026-12-23. Milestones 0 to 2 are built. Milestone 3 is being built since 2027-01-01:
see decision 10 [below](#decisions). Milestones 4 and 5 follow after it: see decision 11.
Three points of milestone 3 and three of milestone 4 were decided later, by the owner: see [Decisions](#decisions).
Written 2026-12-23. Facts marked (spike) were measured that day; see [Evidence](#evidence).

## In one minute

Kubernetes keeps everything it knows in one database, etcd, and trusts it completely. etcd earns that trust by
making promises, such as "you will be told about every change" and "a write only succeeds if nobody
changed the thing first".

We put a small program between a real Kubernetes and a real etcd, break **one promise at a time**, and write down
what happens: what people see, whether it heals, and whether anything raises an alarm.

**What exists at the end**
1. A table: nine promises, what a cluster does without each one, how long it lasts, and who notices.
2. `minus`, the small program, so anyone can repeat it on a test cluster with one flag per promise.
3. The same promises checked on [kine](https://github.com/k3s-io/kine), which lets Kubernetes run on SQLite, MySQL or Postgres instead of etcd.

## Why it is worth doing

Here is the first promise, already tried (spike). We hid a single "this was deleted" message:

| Time | What happened |
|---|---|
| 0 | `kubectl get configmap ghost` says NotFound. `kubectl get configmaps` still lists it |
| about 7 min | Kubernetes compares its memory with etcd, sees they differ, writes one log line and raises one metric |
| 25 min | Three such checks have failed. The deleted object is still listed. Nothing repaired it |
| API server restarted | The list is right again |

None of the 159 alert rules in the usual monitoring bundle reads that metric. So Kubernetes knows, and tells nobody.

This is not an imaginary failure. In [kine #770](https://github.com/k3s-io/kine/issues/770) an object could be read by
name and was missing from every list. In [kine #861](https://github.com/k3s-io/kine/issues/861) a create was confirmed
and never stored. [etcd #15220](https://github.com/etcd-io/etcd/issues/15220) and
[kine #731](https://github.com/k3s-io/kine/issues/731) sent a "you are up to date" message too early.

**Who it is for:** people who run Kubernetes on something other than etcd, people who build such stores, and anyone
who wants to know what Kubernetes really relies on.

## What exists already

| Work | What it does | What is left for us |
|---|---|---|
| [Mutiny](https://arxiv.org/abs/2404.11169) (2024) | About 9,000 corrupted or dropped messages between Kubernetes and etcd, from inside modified Kubernetes code. Results by fault type | Results by promise, with unmodified programs. Watch messages, leases and conditional writes one by one |
| [etcd robustness tests](https://github.com/etcd-io/etcd/tree/main/tests/robustness) | Check that etcd keeps its promises, under crashes and network faults | What a cluster does when one is not kept. **We use their checker as our judge** |
| [Kubernetes storage tests](https://github.com/kubernetes/kubernetes/tree/master/test/integration/apiserver/storage) | Check the API server's cache and its etcd code against a model ([the plan](https://github.com/kubernetes/kubernetes/issues/141652)). Since October 2026 they also inject broken and late watches and missing progress messages, inside the test program | Real messages between real programs, what people then see, and who notices |
| [KEP-2340](https://github.com/kubernetes/enhancements/tree/master/keps/sig-api-machinery/2340-Consistent-reads-from-cache), [KEP-4988](https://github.com/kubernetes/enhancements/tree/master/keps/sig-api-machinery/4988-snapshottable-api-server-cache) | Explain one of these failures, and add the self-check seen above | Measure both |
| [KEP-6404](https://github.com/kubernetes/enhancements/tree/master/keps/sig-api-machinery/6404-apiserver-write-throughput) | Answers every get from the cache too. On by default since [v1.38.0](https://github.com/kubernetes/kubernetes/releases/tag/v1.38.0) (December 2026). In v1.37 a plain get asks etcd | Our runs use v1.37.0, and the table will say so. From v1.38 on a get may show the same wrong answer as a list. We have not tried it |
| [Sieve](https://github.com/sieve-project/sieve) | Shows controllers stale or missing data to find controller bugs | Break the store, not the controller's view |
| [Partial histories](https://sigops.org/s/conferences/hotos/2021/papers/hotos21-s11-sun.pdf) (2021) | Names three ways in which a part of a cluster sees the store wrongly: too old, back in time, or with events missing. Six of its seven authors also wrote the Sieve paper | It takes the store itself as sound. We break the store |
| [Kubernetes issue 123072](https://github.com/kubernetes/kubernetes/issues/123072), fixed by [etcd 17555](https://github.com/etcd-io/etcd/pull/17555) (2024) | A real bug in etcd lost watch events in real clusters. Objects deleted more than 24 hours before were still in one API server's cache | One promise, row 1 below, broken by heavy load. We hide one chosen change, with a legal twin, and write down how long it lasts, what heals it and whether a default alert notices |
| [etcd issue 23189](https://github.com/etcd-io/etcd/issues/23189), [Kubernetes issue 145239](https://github.com/kubernetes/kubernetes/issues/145239) (December 2026) | etcd can say "you are up to date" before older events. In a test that forces the timing, a list then answered with status 200 and without 22 objects that etcd held: row 4 below | One promise, inside a test program. We do it between real programs and record how long it lasts and who notices |
| [etcd's recovery guide](https://etcd.io/docs/v3.6/op-guide/recovery/), [etcd issue 16028](https://github.com/etcd-io/etcd/issues/16028) | Say that restoring an old copy takes the store back in time, that caches in Kubernetes may then stay wrong, and how to avoid it: row 7 below | They warn. We put an older copy of etcd's files back, without the cure, and record what follows |
| [Holt](https://arxiv.org/abs/2612.15270) (2026) | Proves properties of etcd's own code. That turned up a "you are up to date" message that reached a new watch too early: row 4 below | We make no claim about etcd's code |
| [f8n](https://github.com/melgenek/f8n), [t4](https://github.com/t4db/t4), [kube-foundationdb](https://github.com/railgrid/kube-foundationdb) | Other stores for Kubernetes that run etcd's robustness tests on themselves | They test the store, not what Kubernetes does when it fails. We do this for kine |

Our searches found no published table of promise against cluster symptom. That is all we may say about being new.

## The nine promises

Each break has a **legal twin**: the same disturbance without breaking the promise. A slow message is allowed, a
missing one is not. If the twin looks as bad as the break, the row shows slowness, not a broken promise.
The twin must meet the same situation as its break. In row 5, for example, the object really was changed first. A twin that
never met it proves nothing and is refused.
**Late** always means the same thing: `minus` holds that message *and everything behind it*, then lets all of it go in order.
In every row but 7 it is held for 2 seconds and must arrive in under 3, because after 3 seconds the API server
[stops waiting](https://github.com/kubernetes/kubernetes/blob/v1.37.0/staging/src/k8s.io/apiserver/pkg/storage/cacher/watch_cache.go#L49)
for its own copy and [asks etcd](https://github.com/kubernetes/kubernetes/blob/v1.37.0/staging/src/k8s.io/apiserver/pkg/storage/cacher/delegator.go#L161-L171).
A single request, answer or refusal has nothing behind it. Then only that one is held, with the same limits, so that late means one thing.

| | etcd promises | We break it by | Legal twin | What sets it off |
|---|---|---|---|---|
| 1 | No change is skipped | hiding one change, then letting a later message through | that change is late | deleting one ConfigMap |
| 2 | Changes arrive in order | swapping two changes | both are late | updating it, then deleting it |
| 3 | Each change arrives once | sending one twice | it is sent once, late | creating one |
| 4 | "You are up to date" is true when it is said | saying it while a change is still held back | both are late | creating one, then listing |
| 5 | A conditional write fails if the object changed first | removing the condition | the write is late, condition kept | two people patching different fields at once |
| 6 | A confirmed write is stored | confirming a create, then deleting it in etcd and hiding both changes | the confirmation is late | creating one |
| 7 | The revision number never goes back | putting back an older copy of etcd's data | the same steps, but the copy that is put back is made after etcd has stopped for the second time, so nothing is lost | creating one after the copy was made |
| 8 | A read from cleaned-up history is refused | answering it with current data | the refusal is late | asking for page two of a list begun before the clean-up |
| 9 | A read shows the latest confirmed write | answering from an older revision | the answer is late | reading right after an update |

Number 7 is done to etcd's files, all others by `minus`. All nine were tried and can be broken this way: rows 1 to 5 and 7
in the spike, rows 6, 8 and 9 on 2026-12-24. The results are kept out of this document on purpose, so you can predict first.

**Left out on purpose:** time limits, because etcd only promises to *choose* a limit and tell you, and its checker
has no rule for a key that runs out normally (spike). Changing several keys as one unit, because Kubernetes writes one object at a time.

Promises 1 to 4 are about **watches**, the stream of changes. Kubernetes answers many reads from a copy that watches keep
up to date, so I expect mistakes to last longest there.

**What we record for each row:** what `get`, `list` and a watch say; what a tiny controller would do, which is a program
that prints its own copy of the data; whether it heals, and when, over 20 minutes and after an API server restart; and who
noticed: the API server's log, its metrics, or a default alert whose rule reads such a metric. Every five minutes the API
server has old history cleaned up, and some effects only show after that. So 20 minutes covers at least two clean-ups, and
every time we publish says which interval was used.

## How a run works

Every row is run in two ways, with the same flag:

```
A. Is the promise really broken?     etcd's own test client -> minus -> etcd       judged by etcd's checker
B. What does Kubernetes do then?     one small client with a watch -> kube-apiserver -> minus -> etcd
                                                                                   judged by the questions below
```

`minus` is a plain Go program that passes every message on unchanged unless its one flag matches. It logs what it
received, what it sent on, and each time the flag did something. Everything runs directly on a laptop: no cluster and no
container until milestone 3. kube-apiserver and etcd are the real, unmodified programs.

In every row, each create and update adds its own mark to the object, so that an answer shows which writes it includes.
Writes that overlap in time may end in either order.
A second client, alike in every row, lists once after the row's steps and watches from that list.

**The questions about Kubernetes**, asked about the objects our small test workload uses:
1. Does every answer include all writes that were confirmed before it was asked for?
2. Once the workload has been quiet for 30 seconds, do `get`, `list`, a watch opened before the break and the watch of the second client agree on which objects exist, and in which version?
3. Did the watch opened before the break see each object's changes in order, each one exactly once, with none missing?
4. Row 8 only, for page two, in place of questions 1 and 2: does page two show the rest of the list as it was at page one, or is it refused as expired? Page one is judged by question 1, for the objects it shows.

The marks, the second client and question 4 come with milestone 2. Runs of row 1 made before that are judged without them,
until new runs replace them.

They answer yes, no or "cannot judge", for example when a recording has a hole or the watch stalled. "Cannot judge" is never a yes
and never counts as a broken promise. The questions do not say which promise was broken; that is what run A is for.
The API server restart ends both watches, so question 3 stops there. Questions 1 and 2 go on after it with a
new watch, and clean runs and twins must be right there too. In the break and the twin of row 7 etcd is stopped
twice. After each stop the client only tries a get and a list, until both succeed, for at most 60 seconds. A failed try is not an
answer. The pair that succeeds is judged like any other. The time is written down. All questions must be yes on every
clean run and every legal twin. Only for a "no" on kine is there another rule: decision 7 [below](#decisions).
A break only counts if the log shows that the flag did its work.

### In a whole cluster

In milestone 3 run B is a real cluster with one node, made by [kind](https://kind.sigs.k8s.io/). The node is a container that runs
the real programs of a node. `minus` sits between the API server and etcd. Run A is made again with the same flag, or in row 7 the
same steps. What sets it off there:

| Row | Somebody |
|---|---|
| 1 | gives a StatefulSet a new template. The hidden change is the one that marks its Pod for deletion |
| 4 | creates a ConfigMap, then a Pod that mounts it |
| 5 | gives a Deployment a new template, while somebody else changes its number of replicas |
| 7 | changes a ConfigMap, then creates a Pod, after the copy was made |

Where an object is changed many times, the flag names the first matching change after a marker object was created.

Question 1 still holds for every `get` and `list` of our client. Other programs write the same objects, and the API server's audit log
and the log of `minus` together list their writes. So an answer must carry the marks of all our confirmed writes, and a version that is
not older than the last confirmed write of that object, whoever made it. It must not show an object whose removal was confirmed. If
one of the two logs has a write that the other lacks, the run is refused. In row 7 numbers are given again after the older copy is put
back. A confirmed write that the copy lacks still counts: no version written after that includes it. Two more questions are asked about our small workload:

5. Does the node run exactly the Pods that the confirmed requests ask for, each with the right mark?
6. Do `get` and `list` agree, and does the node run exactly the Pods that they show as running?

A request that writes a template puts its mark into the template too, so the Pods made from it carry it. The right mark is that of the
last confirmed template.

Our client asks in rounds: a list, a get of each object, what the node runs, and the list again. It does so for the Pods and for the
object that somebody creates or changes in the row, and it gets every object that a list, the node or a request of ours names.
`get` and `list` agree when the get shows the same object in a version that is not older than in the list before it and not newer
than in the list after it. If one list alone has it, the get may find it or not. The same object means the same name and the same UID,
the number Kubernetes gives each object. That holds on the node too. Shown as running means that the phase in the Pod is `Running`, and
the node runs a Pod when a container of it is running. The node is read between the two lists, so for a Pod about which they
differ it may match either.

Question 6 takes the place of question 2, and question 3 is not asked. So no watch of ours is judged in a cluster, and there is no second
client: other programs write the same objects, so our client cannot know every change a watch should have shown. Our tiny controller,
which reads such a watch, is not run there either. The real controllers take its place.
Milestone 3 therefore does not show directly whether a watch missed a change, got one twice or got them in another order. It shows what
the cluster made of it. The table and the README have to say so. On one API server, question 3 asks it directly.

Healing is looked for in three steps, one after the other: at least 20 minutes, then a restart of the API server and 5 minutes, then a
restart of the kubelet, the program that runs the Pods of a node, and 5 minutes. The API server and the kubelet each keep a copy of their own.
The first step counts from the last request or the end of the last stop of etcd, whichever is later, and our runs take 22 minutes for it.
One alert of the chart, about a rollout of a StatefulSet that stands still, fires 19.5 to 20.5 minutes after the change, if Prometheus had
read the object before. That follows from its rule and the 30 seconds between two readings. At exactly 20 minutes, luck would decide.
The questions are answered for each step. Twins and clean runs must be yes in all three.
`get` and `list` must agree from 30 seconds after the last request was answered, as on one API server. A restart or a stop starts no
new wait for them. What the node runs counts from 3 minutes after the last request was answered, or after a stopped program was
ready again, in every row and every variant, because programs in a cluster retry at growing intervals.
After the last round of answers our client makes one more request: it creates the ConfigMap `end`, which shows that the log of `minus`
and the audit log go on to the end of the run. In a cluster run "the last request" never means this one, anywhere in this document.
Every answer was in before it was sent, so it can change none. Any other late request counts, also a create of `end` that was not sent
after the last round was over.
The time from which every answer was right is always written down, also an earlier one. The API server is ready again when a get and a
list of each kind succeed, the kubelet when its health check does. A request that fails before that is no answer.

The API server's audit log is on in every run, as a second witness. A run counts only if it and the log of `minus` tell the same story.
If etcd, `minus`, the API server, the kubelet or the node restarts without being asked, the answer is "cannot judge". The same goes for
the controller manager and the scheduler, with one exception: they end themselves when they cannot renew their
[lease for 10 seconds](https://github.com/kubernetes/kubernetes/blob/v1.37.0/staging/src/k8s.io/component-base/config/v1alpha1/defaults.go#L41),
so our own stops of etcd and of the API server can restart them. From such a stop until 3 minutes after its end the row says so
instead. The second step of healing may therefore start these two afresh as well. A restart of ours that takes more than 3 minutes is "cannot judge" too.

A difference between the node and the lists counts when two rounds in a row of the same step show it for the same Pod, because the kubelet starts a
container before it reports it. If the last round of a step is alone in showing it, the answer is "cannot judge". Breaks that do not agree in a step are marked and shown one by one.

Who noticed also covers the default alerts that read [kube-state-metrics](https://github.com/kubernetes/kube-state-metrics), a program that
turns the objects of the API server into metrics. They run in a real Prometheus beside the cluster. If its data has a gap, the run gives no answer about them.

## Milestones

Weeks assume 20 to 30 hours a week on this project alone, and are a guess.

| | You can see | Done when | About |
|---|---|---|---|
| **0. Baseline** (setup, now) | `make baseline`: a real API server on a real etcd through a proxy that changes nothing, and the list of requests Kubernetes makes | The kinds of requests match the committed list. etcd's checker passes. The model in [specs/](../specs/README.md) passes and catches its three planted breaks | now |
| **1. One promise, end to end** | Row 1, with its twin and a 20 minute timeline | Run A: etcd's checker names the broken promise, and passes the twin. Run B: at least one of the first three questions is answered no, and all are yes for the twin. Three runs agree | week 1 |
| **2. All nine, one API server** | The first public table | Every row has three agreeing runs in which the flag did its work, and a twin, or says why not | weeks 2 to 3 |
| **3. A whole cluster** | Rows 1, 4, 5 and 7 again, with real controllers and a real node: does a deleted Pod keep running, does a rollout stall? | Every row has three breaks in which the flag did its work, three twins and three clean runs. Each effect is seen in the cluster's own objects and on the node, not only in our log | weeks 4 to 5 |
| **4. Other stores** | The verdict on kine with SQLite and Postgres | The lost create of kine #861 on Postgres is caught in v0.17.7 and not in v0.17.8, using the forced timing from kine's own test. "Could not reproduce" is an allowed answer for anything that depends on luck | weeks 6 to 7 |
| **5. Write-up** | One post, and an alert rule for the self-check metric offered upstream | Every number links to a run | week 8 |

## How we know it is right

This is the project where checking tools fit best. There are three layers. You meet them in this order.

1. **A model of the promise.** [specs/watch.qnt](../specs/watch.qnt) describes a watch in under 100 lines. The checker tries every order of events within a small size, about 150,000 situations. It passes as written and fails for each of three planted breaks, with the shortest story that goes wrong. One is row 1. The other two are two ways a store can get row 4 wrong. Rows 2 and 3 are not in the model.
2. **An independent judge of the store.** etcd's own checker reads what its test client saw, together with etcd's log on disk, and says which promise was broken. In the spike it passed the clean run and the legal twin we gave it, and caught rows 1 to 5 and 7. It was never given Kubernetes traffic, and we do not plan to: that is why each row has a run A and a run B.
3. **Our own judge of Kubernetes:** the questions above. A test feeds it hand-written answers that are wrong in each way, and it must catch every one.

The model and the runs must also agree with each other. If the model says the client's copy goes wrong and the real
cluster is fine, or the reverse, we have misunderstood something. That is the most valuable result we can get, and it is reported.

**What this does not show:** the model is about the design and covers tiny cases. The checker only judges runs we made.
Neither proves that etcd or Kubernetes is correct, and we never write that they do.

## Your part and Claude's part

| You | Claude |
|---|---|
| Read the table and ask about each row: what people see, whether it heals, who notices. Predicting a row before reading it is up to you | Builds `minus`, the runs and the tables |
| Read each promise and its twin. Is the twin really legal? | Shows the etcd document or source line behind each promise |
| Read the model line by line, remove one condition yourself, predict, run it | Writes the model and explains any line you ask about |
| Explain each surprise in [the notebook](NOTEBOOK.md) in your own words | Shows the request log and the API server code behind it |
| If you like, find the planted mistake, once per milestone | Has a separate session hide it, and reveals it after your answer |

**What you will learn:** how the API server really uses etcd, what a watch is and why Kubernetes depends on it,
optimistic locking, compaction, how to say exactly what a system promises, and how to check it.

## Not doing

- **Our own etcd replacement.** An earlier plan had one. A throwaway version ran a real API server on the first attempt with 462 lines (spike), and several already exist. It would add weeks and teach less than the breaks do.
- **Our own checker for etcd.** Theirs works.
- Raft, clusters of several etcd servers, performance, network faults, or proving code correct.

## Risks and when to stop

| Risk | What we do |
|---|---|
| Somebody publishes this table first | Check again before milestone 2. If so, go straight to kine |
| Results depend on timing | Three runs per row, and a legal twin. Rows that disagree are marked, not averaged |
| The proxy itself causes the effect | The clean run goes through the same proxy and must pass |
| etcd's checker needs etcd's own log, which kine does not have | Five of its watch checks work without the log, from a small copy of its code, and so do our questions. Rebuild the log from `minus` only if that takes under a week |
| Fewer than 4 of the 9 rows show anything a user would notice. A row can only count when question 1, 2 or 4 is answered no in all three breaks | Stop after milestone 2 and publish the short table |

## Decisions

Taken by the owner on 2026-12-23.

1. **We do not build our own store.**
2. **The repository is public from the start,** so that runs on GitHub are free.
3. **kine is the second store.** Its rules for AI help are strict: say so in the pull request, no AI co-author line in commits, keep reports short, and the owner answers reviewers personally, without AI. So nothing is sent there without the owner.

Taken by the owner on 2026-12-25, for milestone 3. Each one asks for less than the plan before it, or forgives something.

4. **One real node instead of several.** None of the four rows needs a second one, and each one more costs memory.
5. **No watch of our own is judged in a cluster, and there is no second client.** Other programs write the same objects. So milestone 3 does not show missed watch events directly, and its results say so.
6. **What the node runs counts from 3 minutes after the last request, stop or restart, and a difference between it and the lists needs two rounds in a row.** Programs in a cluster retry at growing intervals, and the kubelet starts a container before it reports it.

Taken by the owner on 2026-12-26, for milestone 4. The first takes back a rule for kine that stays as it is for etcd. The second
takes something out of the count of broken promises, on kine only.

7. **A "no" on kine is a result.** On etcd a clean run in which a question is answered no is thrown away, because it means that something of ours is wrong. On kine it could also mean that kine did not keep a promise, and that is what milestone 4 asks. So there the run counts, and the "no" is written down. One such run is not enough to call a promise of kine broken: that needs more runs to compare with, without `minus` and on etcd. If etcd gives the same "no" there, the cause is ours, and kine is not blamed for it. How many runs that takes is written in the design of milestone 4, before the first run that counts.
8. **On kine, two kinds of failure get a line of their own, beside the nine promises.** On etcd nothing changes. One is an old answer that has every write confirmed before it was asked, but does not match the history at the revision it names. A read from cleaned-up history that is answered instead of refused is not of this kind: it breaks promise 8. The other is a "you are up to date" that is true, but older than what the watch already has. Counting either as one of the nine could accuse kine of the wrong thing. etcd's checker calls the second kind Bookmarkable, its name for a broken promise 4 too, so the result says which of the two it was. How often each kind was seen is always written down, also when it is never.

Taken by the owner on 2026-12-26, for all milestones.

9. **The owner makes no predictions.** Nothing waits for them, and results are told and published as soon as they are there. The notebook and the hunt for a planted mistake are optional and hold nothing up. Pages with results still say so at the top, for readers who want to predict first. Decision 10 limits this last sentence to the pages there were on 2027-01-01.

Written down on 2027-01-01. The quoted words are the owner's. What they mean for this project is our reading.

10. **Work goes on with milestone 3, and stops again after it.** On 2026-12-26 the owner had decided to stop after milestone 2 for now. That was not the stop rule [above](#risks-and-when-to-stop). On 2027-01-01 the owner wrote "Continue with these three projects", and this is one of the three. No milestone was named. We read it as a yes to milestone 3 alone, so milestones 4 and 5 are not started without a new one. It came the same day: decision 11.

    The last sentence of decision 9 changes: the owner wants no predictions, so a page that is new from here on does not speak of them. `docs/TABLE.md` is an older page. It keeps its line, also when the table of milestone 3 is added to it.

11. **Work goes on to the end of the plan.** Later on 2027-01-01 the owner wrote "continue till etcd minus one milestone 3 is complete", and in the same message "go ahead with these projects to completion , if you can...". We read it as the yes to milestones 4 and 5 that decision 10 asks for. Milestone 3 is finished first. The design of milestone 4 may be written beside it, but none of its code before that design is reviewed.

    Some things still need the owner's own yes, each time: anything sent to another project, the post of milestone 5, and the offer of its alert rule. Releases and tags of this repository do not: the owner said yes to them the same evening. Each one still has to pass its checks first. The rules for when to stop, [above](#risks-and-when-to-stop), stay as they are.

Taken by the owner on 2027-01-01, for milestone 4. It makes the judge milder in one way, on kine only.

12. **On kine, the two kinds of answers of decision 8 are taken out before etcd's checker judges the rest of a run A.** Decision 8 says what belongs to them, with all its limits. Of the old answers, only lists are taken out, because the owner was asked about lists. After one of these answers the checker skips its later checks. Now each one is counted and shown, then taken out, and the checker looks at the rest. So a run that it refused as a whole can still count for a promise or against one. How many runs that takes stays as decision 7 says. Three things always hold:

    - Where something was taken out and the rest shows nothing against the promise, the results say "kept, apart from these answers", with their number, and never only "kept".
    - The results also say what the checker said about the whole run, before anything was taken out.
    - This is for kine only. For etcd nothing changes, also where it is the control for kine, and in the clusters of milestone 3. No answer of Kubernetes is taken out.

    To take out anything else is a new question for the owner.

    Our reading, not the owner's words: to find out which promise was broken, the judge may look at a failed run again without accused answers. The run stays failed, whatever that shows, and no promise counts as kept because of it.

## Evidence

The raw files are in [evidence/](evidence/README.md). Some show results you may want to predict first.

Measured on 2026-12-23 on an M1 Pro: Kubernetes API server 1.37.0 and etcd 3.7.0, unmodified, running directly on the Mac.
In a run of 114 seconds the API server used seven kinds of requests: Range, RangeStream, Txn, Watch, LeaseGrant,
Compact and Status. The self-check is the `DetectCacheInconsistency` feature, on by default since 1.34; it runs
every 5 to 7.5 minutes ([source](https://github.com/kubernetes/kubernetes/blob/v1.37.0/staging/src/k8s.io/apiserver/pkg/storage/cacher/consistency/checker.go)).
Its design says that after a mismatch most requests are still served from the same memory. The deleted
object timeline is one run of 26 minutes beside one clean run, which had three passing self-checks. Each break in rows 1 to 5
and 7 was run twice. Rows 6, 8 and 9 were tried on 2026-12-24 with a throwaway proxy, mostly once. That output is not
published, and the runs of milestone 2 take its place. The metric is `apiserver_storage_consistency_checks_total`; the rule
bundle searched was `kube-prometheus-stack` 96.9.4.
