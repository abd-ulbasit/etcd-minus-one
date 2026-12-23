// What a watch promises, in under 100 lines.
//
// A client reads the data once, then keeps its own copy up to date from a stream of changes.
// Here two watches share one stream, as they can in etcd, and each watch follows one key. A watch
// hears nothing about the other key. So now and then the server says "you have now seen
// everything up to revision R" (a progress message), and the client believes it.
//
// The promise: a client's copy always equals the real data at the revision the client says it is at.
//
// BREAK removes one promise the server makes, so we can see what goes wrong:
//   "none"      nothing removed; the promise must hold
//   "drop"      one change is never sent
//   "overtake"  a progress message jumps ahead of changes still on their way
//   "unsynced"  a progress message goes out although one watch has not been sent everything yet
module watch {
  const BREAK: str

  pure val KEYS = Set("a", "b")   // also the names of the two watches: watch "a" follows key "a"
  pure val MAX_REVISION = 4
  pure val MAX_IN_FLIGHT = 3

  type Message =
    | Created(str)                        // the watch on this key is ready
    | Change({ key: str, revision: int }) // this key was written at this revision
    | Progress(int)                       // for every watch on the stream

  // The server
  var log: List[str]        // log[r - 1] is the key that was written at revision r
  var open: Set[str]        // watches the server has opened
  var sent: str -> int      // per watch: the server has dealt with everything up to here
  var stream: List[Message] // on its way to the client, in order

  // The client
  var ready: Set[str]       // watches the client knows are ready
  var at: str -> int        // per watch: the revision the client says it is at
  var copy: str -> int      // per watch: the revision of the last write it knows of, 0 if none

  // Only for the last check in this file: which kinds of step have really done something.
  var happened: Set[str]

  val now = length(log)
  val room = length(stream) < MAX_IN_FLIGHT

  // The real data at revision r: the last write of this key at or before r.
  def dataAt(k: str, r: int): int =
    1.to(r).filter(i => log[i - 1] == k).fold(0, (best, i) => if (i > best) i else best)
  // Writes this watch has not been sent yet, and the first of them.
  def owed(k: str): Set[int] = (sent.get(k) + 1).to(now).filter(i => log[i - 1] == k)
  def firstOwed(k: str): int = owed(k).fold(MAX_REVISION, (best, i) => if (i < best) i else best)
  val allSent = open.forall(k => owed(k) == Set())

  action init = all {
    log' = [], open' = Set(), stream' = [], ready' = Set(), happened' = Set(),
    sent' = KEYS.mapBy(_ => 0), at' = KEYS.mapBy(_ => 0), copy' = KEYS.mapBy(_ => 0),
  }

  action write(k: str): bool = all {
    now < MAX_REVISION,
    log' = log.append(k),
    open' = open, sent' = sent, stream' = stream, ready' = ready, at' = at, copy' = copy, happened' = happened,
  }

  // The client reads at some revision r (maybe an old one), then opens a watch from there.
  action openWatch(k: str, r: int): bool = all {
    not(open.contains(k)), r <= now, room,
    open' = open.union(Set(k)), sent' = sent.set(k, r), at' = at.set(k, r), copy' = copy.set(k, dataAt(k, r)),
    stream' = stream.append(Created(k)),
    log' = log, ready' = ready, happened' = happened,
  }

  action sendChange(k: str): bool = all {
    open.contains(k), owed(k) != Set(), room,
    sent' = sent.set(k, firstOwed(k)),
    stream' = stream.append(Change({ key: k, revision: firstOwed(k) })),
    log' = log, open' = open, ready' = ready, at' = at, copy' = copy, happened' = happened,
  }

  action dropChange(k: str): bool = all {
    BREAK == "drop", open.contains(k), owed(k) != Set(),
    sent' = sent.set(k, firstOwed(k)),
    log' = log, open' = open, stream' = stream, ready' = ready, at' = at, copy' = copy, happened' = happened,
  }

  // Correct: only when every open watch has been sent everything, and behind those changes.
  action sendProgress = all {
    open != Set(), room,
    BREAK == "unsynced" or allSent,
    stream' = if (BREAK == "overtake") [Progress(now)].concat(stream) else stream.append(Progress(now)),
    log' = log, open' = open, sent' = sent, ready' = ready, at' = at, copy' = copy, happened' = happened,
  }

  // The client takes the next message and applies it without asking whether it is old. The API
  // server does the same: processEvent and UpdateResourceVersion in watch_cache.go, v1.37.0.
  action receive = all {
    length(stream) > 0,
    match stream.head() {
      | Created(k) => all { ready' = ready.union(Set(k)), at' = at, copy' = copy, happened' = happened }
      | Change(c) => all {
          at' = at.set(c.key, c.revision), copy' = copy.set(c.key, c.revision),
          happened' = happened.union(Set("change")), ready' = ready,
        }
      | Progress(r) => all {
          at' = KEYS.mapBy(k => if (ready.contains(k)) r else at.get(k)),
          happened' = if (ready.exists(k => r > at.get(k))) happened.union(Set("progress")) else happened,
          copy' = copy, ready' = ready,
        }
    },
    stream' = stream.tail(), log' = log, open' = open, sent' = sent,
  }

  // The connection drops and messages on their way are lost. Each watch starts again from
  // the revision its client is at.
  action reconnect = all {
    open != Set(), stream' = [], ready' = open,
    sent' = KEYS.mapBy(k => if (open.contains(k)) at.get(k) else sent.get(k)),
    happened' = if (length(stream) > 0) happened.union(Set("reconnect")) else happened,
    log' = log, open' = open, at' = at, copy' = copy,
  }

  action step = any {
    nondet k = KEYS.oneOf()
    nondet r = 0.to(MAX_REVISION).oneOf()
    any { write(k), openWatch(k, r), sendChange(k), dropChange(k) },
    sendProgress, receive, reconnect,
  }

  // THE PROMISE
  val copyIsTrue = open.forall(k => copy.get(k) == dataAt(k, at.get(k)))

  // Not a promise: the checker must BREAK this one. It says "a change, a useful progress message and
  // a lost connection never all happen before both watches reach the last revision". If the checker
  // cannot break it, the model never gets to the interesting cases and a pass means nothing.
  val neverAllHappened = not(
    happened == Set("change", "progress", "reconnect") and ready == KEYS and KEYS.forall(k => at.get(k) == MAX_REVISION))
}

module intact   { import watch(BREAK = "none").* }
module drop     { import watch(BREAK = "drop").* }
module overtake { import watch(BREAK = "overtake").* }
module unsynced { import watch(BREAK = "unsynced").* }
