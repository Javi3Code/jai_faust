<!-- faust:begin -->
## faust

`faust.yml` at the repository root is the contract. Read it before running commands.

Commands:
- build: `go build ./greeter/... ./cmd/greeterd/...`
- test: `go test -count=1 ./greeter/... ./cmd/greeterd/...`

Denied paths:
- `ops/prod/**`
- `secret/**`
- `tools/gen/**`
<!-- faust:end -->
