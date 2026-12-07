<!-- faust:begin -->
## faust

`faust.yml` at the repository root is the contract; this block is its summary, and the manifest carries detail beyond it.

Commands:
- build: `go build ./...`
- test: `go test -count=1 ./notes/... ./archive/...`

Attribution:
- baseline: `faust baseline` records what each declared check returned at this tree.
- delta: `faust delta` names the declared checks that newly fail against that record.
<!-- faust:end -->
