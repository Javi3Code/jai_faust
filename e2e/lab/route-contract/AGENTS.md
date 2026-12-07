<!-- faust:begin -->
## faust

Commands:
- build: `go run ./tools/materialize`
- test: `go test -count=1 ./catalog/... ./meta/...`

Attribution:
- baseline: `faust baseline` records what each declared check returned at this tree.
- delta: `faust delta` names the declared checks that newly fail against that record.
- check: `faust check` measures the declared checks and attributes them against that record in one invocation.
<!-- faust:end -->
