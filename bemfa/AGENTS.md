# bemfa

## Build & Release

- Pushes to `main` touching `bemfa/**` automatically trigger `.github/workflows/build-bemfa.yml`, build `linux/arm64`, `linux/amd64`, and `windows/amd64` with `CGO_ENABLED=0` via `.goreleaser.yaml`, and overwrite the rolling `bemfa` GitHub Release.
- Keep `bemfa` cross-platform buildable across Linux and Windows without CGO.

## Verification

- `go vet -C bemfa ./...`
- `go test -C bemfa ./...` (CI runs `go test -race ./...` on `ubuntu-latest` before releasing).
