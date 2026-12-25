# The watch promise, as a model

This folder holds a **model**: a small description of the design, not the program. A checker called
[Quint](https://quint.sh) walks through *every* order in which things can happen in the model, within the sizes
set at the top of the file, and looks for one that breaks the promise. If it finds one, it prints the story step by step.

```bash
specs/check.sh
```

That checks five things: the promise holds when nothing is broken, each planted break is caught, the model really
reaches the interesting case, the file has no type errors, and the saved stories are still what the model gives.
About a minute. It needs Java 21 and Node 22, or newer.

## How to read `watch.qnt`

Start near the bottom with `copyIsTrue`: *for every open watch, the client's copy equals the real data at the revision the
client says it is at.* Then read the four variables under "The server" and the three under "The client". Then the actions
in order: write, open a watch, send a change, send a progress message, receive, reconnect. Notice why progress messages
exist: a watch on key `a` hears nothing when only `b` changes, so without them it would never know that time has passed.

A line such as `sent' = sent.set(k, r)` means "in the next step, `sent` is this". Everything that does not change is
listed too. `all { }` means all of these must hold. `any { }` means the checker tries each one.

## Exercise, before you run anything

For each break, write in [the notebook](../docs/NOTEBOOK.md): will the promise fail, and what is the **shortest
story** you can think of that breaks it? Then run it and compare.

```bash
specs/check.sh drop
specs/check.sh overtake
specs/check.sh unsynced
```

Each prints the shortest story there is, one step at a time, showing only what that step changed.

After that, remove one condition from the unbroken model yourself, predict, and run the check again. Put it back.

## Saved stories

`stories/` holds some of the model's stories as files. A Go test will play them against the real `minus` and compare
after every step.

```bash
specs/stories.sh         # make them again and compare; specs/check.sh runs this too
specs/stories.sh write   # replace them, after the model changed on purpose
specs/stories.sh seeds overtake 100   # which of the seeds 1 to 100 our flag can play, and why not
```

- `drop-N.json`: one change is never sent, and at the end a client's copy is wrong. N is the seed.
- `overtake-N.json`: a progress message goes ahead of a change, and at the end a client's copy is wrong.
- `intact-N.json`: nothing is removed. The story has a change, a progress message that told the client something, and
  a reconnect that lost messages.

After the first line, each line is one state: the `action` that led to it, its arguments `k` (key) and `r` (revision),
and then the variables of `watch.qnt`. The `stories.sh` script turns Quint's trace into this plain JSON.

Our flag hides one change from every watch for as long as `minus` runs. So a `drop` story may drop that one change
again after a reconnect, and at least one saved story must. The script refuses a story that drops two different
changes, or that sends the dropped change at any time. The model allows both. A replay of these files does not cover
those orders.

Our flag for `overtake`, `-early-progress`, holds one create for 2 seconds, with everything behind it, and lets
progress messages pass. The model puts a progress message ahead of everything on the way. So the script refuses a
story, and names the first of these that it fails:

1. progress never overtakes a change;
2. progress overtakes the message that a watch is ready;
3. the changes it overtakes do not begin with the held one;
4. the held change is not the key's first write;
5. progress overtakes at two moments with a sent change between them.

A replay of these files does not cover what the script refuses. Rules 2 and 5 refuse more than they must. In some
stories that rule 2 refuses, a reconnect drops the messages before the client could see the difference. A story
that only rule 5 refuses has a reconnect between the two moments: without one, the client would have to take the
first progress message to make room, and that already breaks the promise. So the change that was sent can be the
held one again, and the flag can play that. We keep both rules as they are. The script has no rule
for a progress message that overtakes an earlier one with another revision. That one has already left `minus`, so
the replay of such a story fails. The replay needs the progress message to reach `minus` less than 2 seconds after
the held change. If `minus`'s own times show that it came later, the test says "not tested" and is skipped. A pause
of the machine does that. A fault that keeps `minus` from reading would do the same, and the skip cannot tell them
apart.

## What a pass does not mean

- It says the **design** is sound, not that any program follows it. That is what etcd's checker on real runs is for.
- It covers 2 keys with a watch each, 4 revisions and 3 messages on the way. Most mistakes of this kind show up in tiny cases, but that is experience, not a proof.
- Deleting is written like any other change. Swapped and doubled changes, clean-up of old history and server restarts are not in it.
- It cannot see anything about speed.
