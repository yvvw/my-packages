# sing-box

## Patch Overlay Build

- `patch/` is copied onto an upstream `SagerNet/sing-box` checkout in `.github/workflows/build-sing-box.yml` (triggered manually via `workflow_dispatch`).
- Before copying `patch/.` into upstream and running `go mod tidy`, CI deletes `patch/experimental/*/go.{mod,sum}`:
  - Keep `patch/experimental/{configgen,selfupgrade}` compatible with upstream `github.com/sagernet/sing-box` module paths; their local `go.mod`/`go.sum` and `sing-box/go.mod` `replace` directives exist only for standalone dev/testing.
  - `patch/cmd/sing-box/*.go` reference upstream `main` symbols (`commandTools`, `C.Version`) and GoReleaser build tags (`with_tools_generate`, `with_tools_upgrade`), so they cannot compile standalone outside the upstream overlay.

## Release Contract

- `patch/experimental/selfupgrade` depends on the rolling release tag (`sing-box`), archive naming (`sing-box-<version>-<os>-<arch>.{tar.gz,zip}`), and `checksums.txt` defined in `.goreleaser.yaml` and `.github/workflows/build-sing-box.yml`. Keep these in sync.

## Verification

- `selfupgrade`: `go vet -C sing-box/patch/experimental/selfupgrade ./...` and `go test -C sing-box/patch/experimental/selfupgrade ./...`
- `configgen` / `sing-box`: pass `-ldflags=-checklinkname=0` and match the Go version in `patch/experimental/configgen/go.mod` (upstream `sing-box` uses linkname symbols that fail under newer Go toolchains).
