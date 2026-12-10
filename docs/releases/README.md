# Release notes

Every `v*` release MUST add `docs/releases/v<version>.md` to the release commit
(for example `docs/releases/v0.13.0.md`). The file is the changelog users read
to accept that version on its own.

The release workflow publishes the GitHub Release for tag `v<version>` with the
contents of this file as the release body. If the file is absent from the
tagged tree the workflow fails with

```
::error::missing docs/releases/v<version>.md — every release must ship its changelog
```

so a release cannot be published without its changelog. Re-publishing an old
tag therefore requires adding that tag's notes file first.

Conventions:

- The first line is `keel <version>`.
- Organise changes under `## 自 <previous> 以来的变更` with topical subsections,
  followed by upgrade notes and install instructions.
- Reference issue or pull-request numbers where applicable.
- The notes MUST be part of the tagged commit; a release branch that only
  bumps `cmd/keel/main.go` is incomplete.
