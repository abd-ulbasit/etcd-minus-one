# One command per task. "make check" is what CI runs on every change.
SHELL := /usr/bin/env bash
.DEFAULT_GOAL := help

help: ## list the targets
	@grep -E '^[a-z0-9-]+:.*## ' Makefile | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'

check: fmt vet test coverage-test affected-test tested-tree-test short-runs-test held-test scrub-test cluster-job-test evidence shellcheck check-text ## all the cheap checks, no cluster needed

fmt: ## fail if gofmt would change a Go file
	@out=$$(gofmt -l .) || exit 1; [ -z "$$out" ] || { echo "gofmt needed: $$out" >&2; exit 1; }

vet: ## run go vet
	go vet ./...

test: ## run the Go tests with -race; every package but main needs 85% covered
	@lab/fetch.sh rules # one test counts the alert names of the chart, and is skipped without it
	scripts/coverage.sh

coverage-test: ## check that the coverage floor fails when it must
	scripts/coverage-test.sh

cluster-job-test: ## check the scripts and the workflow of the evidence runs in a cluster
	scripts/cluster-job-test.sh

affected-test: ## check which CI jobs a draft pull request runs for which files
	scripts/affected-test.sh

tested-tree-test: ## check when a commit of main may skip the jobs that a pull request passed
	scripts/tested-tree-test.sh

short-runs-test: ## check rows.yml and the scripts that judge its runs
	scripts/short-runs-test.sh

held-test: ## check the script that says how long the twins were held
	scripts/held-test.sh

scrub-test: ## check what is taken out of the files of a failed run before the upload
	scripts/scrub-test.sh

# "make baseline" tests the script, with runs that are made up.
evidence: ## judge the published runs again: a change to the judge must not change a published answer
	lab/evidence.sh

# The run folders of all nine rows, nine to a row.
RUNS ?= $(wildcard .lab/evidence/*)

table: ## write docs/TABLE.md from the runs of all nine rows (RUNS="DIR ...")
	@lab/fetch.sh rules
	@go run ./cmd/verdict table -rules ".lab/$$(sed -n 's/^ *chart=//p' lab/fetch.sh)" -o docs/TABLE.md $(RUNS)

shellcheck: ## check the shell scripts
	@lab/fetch.sh shellcheck
	@source lab/env.sh && "$$SHELLCHECK" -x $$(git ls-files --cached --others --exclude-standard "*.sh")

check-text: ## look for em dashes, home paths, emails and tokens
	scripts/check-text.sh

mutants: ## change the judge one line at a time, then fuzz; slow, CI runs it in parts (PART="part 1 12")
	case "$(PART)" in part*) ;; *) scripts/mutants-test.sh ;; esac # once in CI, not in every part
	scripts/mutants.sh $(PART)

baseline: ## real API server and etcd: compare the request list, run etcd's checker, check the lab scripts
	lab/baseline.sh
	lab/test.sh
	lab/test-evidence.sh
	lab/test-cluster.sh quick
	lab/cluster/render-rules.sh check
	lab/test-rules.sh
	lab/test-alerts.sh quick

rows: ## any rows, 20 minutes: make rows ROWS="2 5". Break, twin and clean: 3 API servers a row
	@ROWS_QUICK= ROWS_MINUTES=20 lab/rows.sh $(foreach r,$(ROWS),$(r):break $(r):twin $(r):clean)

rows-quick: ## any rows, 2 minutes: make rows-quick ROWS="2 5". Break and twin: 2 API servers a row
	@ROWS_QUICK=1 ROWS_MINUTES=2 lab/rows.sh $(foreach r,$(ROWS),$(r):break $(r):twin)

# Break, then twin: a laptop has room for one cluster. A run that a signal ended stops the second.
cluster: ## a row in a whole cluster: make cluster ROW=4. About 74 minutes
	@$(call both,)

cluster-quick: ## the same with 4 minutes for each step, which does not count: make cluster-quick ROW=4
	@$(call both,1)

both = [ -n "$(ROW)" ] || { echo 'say which row: make $@ ROW=4' >&2; exit 2; }; failed=0; \
	for variant in break twin; do \
	  CLUSTER_QUICK=$(1) lab/cluster/run.sh "$(ROW):$$variant" || { failed=$$?; [ $$failed -lt 129 ] || exit $$failed; }; \
	done; exit $$failed

contract: ## rewrite contract/requests.txt on purpose
	lab/baseline.sh write

specs: ## check the model (needs Java 21 and Node 22, or newer)
	specs/check.sh

clean: ## delete downloads and run files
	rm -rf .lab

.PHONY: help table rows rows-quick cluster cluster-quick evidence check fmt vet test coverage-test affected-test tested-tree-test short-runs-test held-test scrub-test cluster-job-test shellcheck check-text mutants baseline contract specs clean
