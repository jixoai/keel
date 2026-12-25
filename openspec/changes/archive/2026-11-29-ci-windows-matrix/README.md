# ci-windows-matrix

Add a native Windows CI job (gofmt/vet/test/build) so Windows compile and unit
regressions stop landing on `main` silently. Unix-only signal/process harnesses
are excluded by build tags; the real-asset launch acceptance remains separate.
