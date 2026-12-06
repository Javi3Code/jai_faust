<!-- faust:begin -->
## faust

`faust.yml` at the repository root is the contract; this block is its summary, and the manifest carries detail beyond it.

Commands:
- build: `go build ./greeter/... ./cmd/greeterd/...`
- test: `go test -count=1 ./greeter/... ./cmd/greeterd/...`

Services:
- greeterd: http://127.0.0.1:18321/health

`faust up [service...]` starts the named services (all when none are named) and returns only once the declared readiness passes; a service that fails readiness is killed and `faust up` exits 4. `faust down [service...]` stops them together with the processes they started. Starting them requires a grant (`faust grant --all`); without one `faust up` exits 5 (`capability_not_granted`).

Denied paths:
- `ops/prod/**`
- `secret/**`
- `tools/gen/**`
<!-- faust:end -->
