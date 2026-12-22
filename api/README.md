# API Contract

`openapi.yaml` is the normative OpenAPI 3.1 contract. Transport models, the strict server interface,
chi adapter, and client are generated; do not hand-write copies under `internal/api/gen/`.

With `PATH="/home/user/.bun/bin:/home/user/go/bin:/home/user/go-sdk/bin:$PATH"`, run:

```sh
go generate ./internal/api/gen
go test ./internal/api/... ./tests/contract/...
```

The generator directive uses `go tool oapi-codegen` pinned via `go.mod` (`v2.9.0`) because the
generated output, runtime module, and `kin-openapi` dependency shape are coupled. Do not run an
unpinned generator when checking determinism.

The repository Taskfile has extension points, so `task generate` runs generation and `task api-test`
runs the contract suite. `Idempotency-Key` is an application draft header, not an RFC claim.
