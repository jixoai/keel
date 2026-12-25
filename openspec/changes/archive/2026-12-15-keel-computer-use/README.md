# keel-computer-use

Issue #350: upstream the omni.computer-use bridge as `keel.computer-use` — one closed
CU command per call to a locally installed `computer-adapter/0.1` CLI, plus three
read-only probes. The execution core stays out of repo; this change delivers the
bridge, its fake-CLI conformance suite, the package lifecycle test and the docs.
