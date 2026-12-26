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

An attempt is all 81 runs, made by one start of the workflow.

- **A no is a result.** Runs are never made again because a twin answered no, or because runs of one variant disagree. They go into the table as they are.
- **A run refused for another reason,** for example because it did not meet its situation, is no result. Its reason is written under "Attempts" first. Then all 81 are made again.
- **What an earlier attempt showed stays.** A row in which a twin got a no, or in which the breaks disagreed, does not count, whatever a later attempt shows.
- **A mistake of ours** is the one exception. It is fixed in a pull request of its own that shows how it made the wrong answer. Then all 81 are made again, and the old ones stay listed with what they said.

## Attempts

Every attempt is listed here with its link and what came of it. None has been made yet.
