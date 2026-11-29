#!/usr/bin/env node
// keel.browser-use sidecar: one aggregate `browser` tool over the documented
// FDE2E Omni command surface. The shared implementation lives in
// bridge-core.mjs (byte-identical to the keel.computer-use copy; a Go test
// guards the drift).
import { runBrowserSidecar } from "./bridge-core.mjs";

runBrowserSidecar({ pluginId: "keel.browser-use", version: "1.0.0" });
