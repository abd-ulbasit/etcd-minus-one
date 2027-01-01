#!/usr/bin/env bash
# Write the made runs of row 1 in internal/table/testdata/row1 again. Usage: scripts/made-row1.sh
# A test of package agree makes them, see internal/table/testdata/row1/README.md.
set -euo pipefail
cd "$(dirname "$0")/.."
dir=internal/table/testdata/row1
rm -rf "$dir"/{break,twin,clean}-*
MADE_RUNS=$PWD/$dir MADE_ROW=1 go test -p 2 -trimpath -count=1 -tags madeevidence -run '^TestWriteMadeRuns$' ./internal/agree
# Packed like the folders of real runs. -n leaves the name and the time out, so that the same runs give
# the same bytes with the same gzip.
find "$dir"/{break,twin,clean}-*/{a,b} -type f -exec gzip -n -9 {} +
