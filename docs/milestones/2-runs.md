# The 81 runs of milestone 2

Break, twin and clean of nine rows, three times, made by [`rows.yml`](../../.github/workflows/rows.yml) on `main`. This page says what counts, and lists every attempt.

If you want to predict rows 2 to 9 yourself, skip the table below. It says what a wrong answer would look like in each row, not whether there was one.

## Would a user notice?

The [PRD](../PRD.md#risks-and-when-to-stop) stops the work when fewer than 4 of the 9 rows show anything a user would notice. `verdict stop-rule` says whether at least 4 rows *can* count: question 1, 2 or 4 is answered no in all three breaks, and no twin of the row got a no. Whether a user would notice is a judgement, so its rule is fixed here, before the first of the 81 runs. Claude wrote it. Short trial runs had been seen by then, so it is not a blind prediction.

**The rule.** Of the rows that can count, one counts when a person or a program that uses the API as usual is given a wrong answer about its own object, and gets no error or warning with it. A version number is not a warning. A watch that repeats a change does not count by itself.

**A twin with a wrong answer.** A row does not count when any of its three twins got a no, to any question, whatever its breaks show. This follows from the PRD: ["If the twin looks as bad as the break, the row shows slowness, not a broken promise."](../PRD.md#the-nine-promises) It is the strict way to read that sentence, and it is final. `verdict stop-rule` counts this way. Such a row stays in the table with its reason. If fewer than 4 rows count because of it, the stop rule applies as it is written.

| | If question 1, 2 or 4 is no, this is what a user would notice |
|---|---|
| 1 | an object that was deleted is still listed |
| 2 | an object that was deleted is still shown, or an update is missing |
| 3 | an object that was just created is missing, or shown in a wrong version |
| 4 | an object that was just created is missing from a list, and a program that starts from that list may never hear of it |
| 5 | two people changed different fields, both were told that it worked, and one change is gone |
| 6 | a create was confirmed, and the object is not there |
| 7 | a create was confirmed and the object is gone, or get and list disagree about it |
| 8 | page two shows newer objects than page one, with no error or warning |
| 9 | a read right after a confirmed update shows the object as it was before |

If the runs of a row show something else than its line, the row counts only if the rule above is met as it stands, and the reason is written under "Attempts" before it is counted. After the first of the 81 runs nothing on this page above "Attempts" changes, and neither does what the PRD says about counting.

## When runs are made again

An attempt is all 81 runs, made by one new start of the workflow on `main`. "Re-run" on GitHub makes no evidence. An attempt is never stopped by hand.

- **The first whole attempt is the evidence.** It is whole when `verdict table` refuses none of its runs. A missing written reason for a slow twin does not make it less whole. No attempt is made after it, whatever it shows.
- **A no of a twin and runs that disagree are results.** They go into the table as they are. The workflow is red then, and the attempt can still be whole.
- **An attempt that is not whole** has a run that is missing, or refused for another reason, for example because it did not meet its situation. A no of a clean run is such a reason too, and its cause is found first. The reason is written under "Attempts". Then all 81 are made again.
- **What an earlier attempt showed stays.** A row counts only if all attempts together allow it. No twin in any of them got a no. And for one and the same question of 1, 2 and 4, every break in all of them answered no. Only "cannot judge" and runs without answers are left out. This holds for refused runs too, whatever the reason, and for a break of row 1 without a no. It is the strict side: it can cost a row for a twin that was held too long, but no result can disappear. `verdict stop-rule` sees one attempt only, so the rows that an earlier attempt took out are listed under "Attempts" and taken off by hand.
- **A mistake of ours** is the one exception. It is fixed in a pull request of its own, with a test that fails without the fix. The saved files of each run it touched must show that it made the wrong answer. Only the answers of those runs are set aside, and all others stay. If the mistake is in the judge, the same files are judged again and no run is made. Otherwise all 81 are made again. A slow machine, or a delay that turned out too long for a twin, is not a mistake of ours.

## Attempts

Every start on `main` is listed here with its link and what came of it, also one that was cancelled or broke off. None has been made yet.
