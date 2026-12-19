<!-- jai_faust:begin -->
## jai_faust

Commands:
- build: `go build ./greeter/... ./cmd/greeterd/...`
- test: `go test -count=1 ./greeter/... ./cmd/greeterd/...`

Attribution:
- baseline: `jai_faust baseline` records what each declared check returned at this tree.
- delta: `jai_faust delta` names the declared checks that newly fail against that record.
- check: `jai_faust check` measures the declared checks and attributes them against that record in one invocation.

Services:
- greeterd: http://127.0.0.1:18321/health

`jai_faust up [service...]` starts the named services (all when none are named) and returns only once the declared readiness passes; a service that fails readiness is killed and `jai_faust up` exits 4. `jai_faust down [service...]` stops them together with the processes they started. Starting them requires a grant; without one `jai_faust up` exits 5 (`capability_not_granted`).

Denied paths:
- `ops/prod/**`
- `secret/**`
- `tools/gen/**`
<!-- jai_faust:end -->
