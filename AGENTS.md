# Working notes

## Branches

- `dev` is the working branch. Do day-to-day development there; never commit
  directly to `main`.
- `main` is releases only. At release time, merge `dev` into `main`
  (fast-forward while `main` has no unique commits), tag `vX.Y.Z` on `main`,
  and push `main` plus the tag.

## Places that carry the version

Bump these together for a release:

- `internal/app/mcp.go` (`serverVersion`)
- `internal/extension/manifest.json` (`version`)
- `README.md` ("Version X.Y.Z." line)
- `CHANGELOG.md` (new section)

The release workflow verifies the tag against the extension manifest.

## Checks

- `go vet ./... && go test ./...`
- `make build` for the local binary
- `cd scripts && npm install` once, then `node extension-smoke.mjs` for the
  extension/bridge/DOM smoke test and `node screenshots-fixture.mjs` to
  regenerate the generic screenshots in `docs/images/`
- After changing `assets/logo-small.svg`, run `node scripts/render-icons.mjs`
  to regenerate the extension icons
