# One command per task. "make check" is what CI runs on every change.
SHELL := /usr/bin/env bash
.DEFAULT_GOAL := help

help: ## list the targets
	@grep -E '^[a-z-]+:.*## ' Makefile | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'

check: fmt vet test coverage-test affected-test shellcheck check-text ## all the cheap checks, no cluster needed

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

shellcheck: ## check the shell scripts
	@lab/fetch.sh shellcheck
	@source lab/env.sh && "$$SHELLCHECK" -x $$(git ls-files --cached --others --exclude-standard "*.sh")

check-text: ## look for em dashes, home paths, emails and tokens
	scripts/check-text.sh

mutants: ## change the judge one line at a time, then fuzz; slow, CI runs it in parts (PART="part 1 2")
	case "$(PART)" in part*) ;; *) scripts/mutants-test.sh ;; esac # once in CI, not in every part
	scripts/mutants.sh $(PART)

baseline: ## real API server and etcd: compare the request list, run etcd's checker, check the lab scripts
	lab/baseline.sh
	lab/test.sh

contract: ## rewrite contract/requests.txt on purpose
	lab/baseline.sh write

specs: ## check the model (needs Java 21 and Node 22, or newer)
	specs/check.sh

clean: ## delete downloads and run files
	rm -rf .lab

.PHONY: help check fmt vet test coverage-test affected-test shellcheck check-text mutants baseline contract specs clean
