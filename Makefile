# One command per task. "make check" is what CI runs on every change.
SHELL := /usr/bin/env bash
.DEFAULT_GOAL := help

help: ## list the targets
	@grep -E '^[a-z0-9-]+:.*## ' Makefile | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'

check: fmt vet test coverage-test affected-test tested-tree-test short-runs-test scrub-test evidence evidence-test shellcheck check-text ## all the cheap checks, no cluster needed

fmt: ## fail if gofmt would change a Go file
	@out=$$(gofmt -l .) || exit 1; [ -z "$$out" ] || { echo "gofmt needed: $$out" >&2; exit 1; }

vet: ## run go vet
	go vet ./...

test: ## run the Go tests with -race; every package but main needs 85% covered
	scripts/coverage.sh

coverage-test: ## check that the coverage floor fails when it must
	scripts/coverage-test.sh

affected-test: ## check which CI jobs a draft pull request runs for which files
	scripts/affected-test.sh

tested-tree-test: ## check when a commit of main may skip the jobs that a pull request passed
	scripts/tested-tree-test.sh

short-runs-test: ## check the script that judges the short runs of row1.yml
	scripts/short-runs-test.sh

scrub-test: ## check what is taken out of the files of a failed run before the upload
	scripts/scrub-test.sh

evidence: ## judge the committed runs again: a change to the judge must not change a published answer
	scripts/evidence.sh

evidence-test: ## check that judging the committed runs again fails when it must
	scripts/evidence-test.sh

# The run folders of all nine rows, nine to a row.
RUNS ?= $(wildcard .lab/evidence/*)

table: ## write docs/TABLE.md from the runs of all nine rows (RUNS="DIR ...")
	@lab/fetch.sh rules
	@go run ./cmd/verdict table -rules ".lab/$$(sed -n 's/^ *chart=//p' lab/fetch.sh)" -o docs/TABLE.md $(RUNS)

# Not in "make check" yet: docs/evidence/rows.sha256 and docs/TABLE.md come with the 81 runs, and until
# then this fails. It takes the name "evidence" when the runs of row 1 go. "make baseline" tests it.
evidence-release: ## judge the runs of all nine rows again, from the GitHub release
	lab/evidence.sh

shellcheck: ## check the shell scripts
	@lab/fetch.sh shellcheck
	@source lab/env.sh && "$$SHELLCHECK" -x $$(git ls-files --cached --others --exclude-standard "*.sh")

check-text: ## look for em dashes, home paths, emails and tokens
	scripts/check-text.sh

mutants: ## change the judge one line at a time, then fuzz; slow, CI runs it in parts (PART="part 1 10")
	case "$(PART)" in part*) ;; *) scripts/mutants-test.sh ;; esac # once in CI, not in every part
	scripts/mutants.sh $(PART)

baseline: ## real API server and etcd: compare the request list, run etcd's checker, check the lab scripts
	lab/baseline.sh
	lab/test.sh
	lab/test-evidence.sh

row1-quick: ## row 1 in about 5 minutes: break and twin side by side. Too short to count
	@ROW1_MINUTES=2 lab/row1.sh break twin

row1: ## row 1 with 20 minutes before the restart: break, twin and clean side by side
	@ROW1_MINUTES=20 lab/row1.sh break twin clean

rows: ## any rows, 20 minutes: make rows ROWS="2 5". Break, twin and clean: 3 API servers a row
	@ROWS_ROW1= ROWS_QUICK= ROWS_MINUTES=20 lab/rows.sh $(foreach r,$(ROWS),$(r):break $(r):twin $(r):clean)

rows-quick: ## any rows, 2 minutes: make rows-quick ROWS="2 5". Break and twin: 2 API servers a row
	@ROWS_ROW1= ROWS_QUICK=1 ROWS_MINUTES=2 lab/rows.sh $(foreach r,$(ROWS),$(r):break $(r):twin)

contract: ## rewrite contract/requests.txt on purpose
	lab/baseline.sh write

specs: ## check the model (needs Java 21 and Node 22, or newer)
	specs/check.sh

clean: ## delete downloads and run files
	rm -rf .lab

.PHONY: help table evidence-release rows rows-quick row1-quick row1 evidence evidence-test check fmt vet test coverage-test affected-test tested-tree-test short-runs-test scrub-test shellcheck check-text mutants baseline contract specs clean
