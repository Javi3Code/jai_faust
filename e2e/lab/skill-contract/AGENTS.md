<!-- jai_faust:begin -->
## jai_faust

Commands:
- build: `go run ./tools/materialize`
- test: `go test -count=1 ./catalog/... ./meta/...`

Attribution:
- baseline: `jai_faust baseline` records what each declared check returned at this tree.
- delta: `jai_faust delta` names the declared checks that newly fail against that record.
- check: `jai_faust check` measures the declared checks and attributes them against that record in one invocation.
<!-- jai_faust:end -->
