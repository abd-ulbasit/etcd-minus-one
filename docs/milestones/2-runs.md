# The 81 runs of milestone 2

Break, twin and clean of nine rows, three times, made by [`rows.yml`](../../.github/workflows/rows.yml) on `main`. This page says what counts, and lists every attempt.

If you want to predict rows 2 to 9 yourself, skip the table below. It says what a wrong answer would look like in each row, not whether there was one.

## Would a user notice?

The [PRD](../PRD.md#risks-and-when-to-stop) stops the work when fewer than 4 of the 9 rows show anything a user would notice. `verdict stop-rule` says whether at least 4 rows *can* count: question 1, 2 or 4 is answered no in all three breaks. Whether a user would notice is a judgement, so its rule is fixed here, before the first of the 81 runs. Claude wrote it. Short trial runs had been seen by then, so it is not a blind prediction.

**The rule.** Of the rows that can count, one counts when a person or a program that uses the API as usual is given a wrong answer about its own object, and gets no error or warning with it. A version number is not a warning. A watch that repeats a change does not count by itself. The PRD does not say whether a row can count when question 1, 2 or 4 is no in a twin too. Such a row is not counted before the PRD says how.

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

If the runs of a row show something else than its line, the row counts only if the rule above is met as it stands, and the reason is written here first. The rule and the table do not change after the first of the 81 runs.

## Attempts

A refused run is not made again until its reason is written here. Only a first attempt of a workflow run is evidence. None has been made yet.
