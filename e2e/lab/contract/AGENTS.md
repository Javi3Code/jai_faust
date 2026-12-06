<!-- faust:begin -->
## faust

`faust.yml` at the repository root is the contract. Read it before running commands.

Commands:
- build: `go build ./greeter/... ./cmd/greeterd/...`
- test: `go test -count=1 ./greeter/... ./cmd/greeterd/...`

Services:
- greeterd: http://127.0.0.1:18321/health

`faust up` starts the declared services and `faust down` stops them. Starting them requires a grant (`faust grant --all`); without one `faust up` exits 5 (`capability_not_granted`).

Denied paths:
- `ops/prod/**`
- `secret/**`
- `tools/gen/**`
<!-- faust:end -->
