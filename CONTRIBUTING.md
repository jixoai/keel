# Contributing to Keel

Thanks for helping. Keel is an OpenSpec-driven repository: a change is a
proposal, a task list and spec deltas, and it is archived only after its
verification evidence exists.

## Before you start

- Read [`AGENTS.md`](AGENTS.md) for the project rules and pointers.
- Read the relevant specs under `openspec/specs/` and the change board in
  `openspec/changes/`.
- For any non-trivial change, create an OpenSpec change under
  `openspec/changes/<change-id>/` (`proposal.md`, `tasks.md`, `specs/**/spec.md`).
  Implementation without a change is a review blocker.
- The runtime baseline is Go 1.27.3; `gofmt`, `go vet ./...` and
  `go test -race -p 1 ./...` are the local gates.

## Plugin contributions

Plugins are a first-class extension surface, so they have their own standard
and review path:

| Contribution | Start here | Review path |
|---|---|---|
| An official plugin (code lives in this repository under `plugins/<id>/`) | [`docs/PLUGIN-AUTHORING.md`](docs/PLUGIN-AUTHORING.md) | OpenSpec change + maintainer review + the official release gates (`keel plugin validate --official`, `keel plugin catalog --check`) |
| A community plugin (code lives in your repository) | [`docs/PLUGIN-AUTHORING.md`](docs/PLUGIN-AUTHORING.md) then [`docs/COMMUNITY-PLUGINS.md`](docs/COMMUNITY-PLUGINS.md) | A PR that adds a `community` catalog entry and provenance; listing is not endorsement |
| A change to the plugin manifest/registry contract | [`docs/PLUGIN-CATALOG.md`](docs/PLUGIN-CATALOG.md), [`docs/PLUGIN-EXTENSIBILITY.md`](docs/PLUGIN-EXTENSIBILITY.md) | OpenSpec change; official entries are generated, never hand-edited |

Before opening a plugin PR:

```bash
keel plugin validate ./your-plugin
keel plugin validate --official ./your-plugin     # official packages only
keel plugin catalog --check                       # after changing plugins/ or the catalog
go test ./internal/pluginpkg ./internal/plugincatalog ./cmd/keel
```

Community entries must keep `support: "community"`, `endorsed: false` and a
non-`keel.` id. Do not commit third-party plugin code or binaries into this
repository; the community array is an index, not a vendoring directory.

## Pull requests

- One logical change per PR; reference the OpenSpec change id.
- Include the exact commands and exit codes you ran; a claim without a command
  is not evidence.
- Do not add compatibility shims for pre-alpha interfaces; replace the obsolete
  path instead.
- Keep secrets out of the repository: use `.env.team` / `.env.personal` locally
  and `${KEY}` placeholders in checked-in files.
- Run `gofmt -l .` (must be empty), `go vet ./...`, and the affected package
  tests before asking for review.

## Reviews

Reviews look for correctness first, then contract fit, then tests/evidence. A
P0/P1 finding blocks merge; a P2 is either fixed or recorded as a follow-up in
the change's task list. For plugin ecosystem changes, the reviewer also checks
that official and community listings stay distinguishable and that no listing
claims an endorsement, signature or audit that does not exist.

## License

By contributing you agree that your contribution is licensed under the
repository's [`LICENSE`](LICENSE) (MIT).
