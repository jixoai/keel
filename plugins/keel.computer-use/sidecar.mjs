#!/usr/bin/env node
// keel.computer-use sidecar: one aggregate `computer` tool over the documented
// FDE2E Omni command surface, plus the machine-local stopctl emergency stop.
// The shared implementation lives in bridge-core.mjs (byte-identical to the
// keel.browser-use copy; a Go test guards the drift).
import { runComputerSidecar } from "./bridge-core.mjs";

runComputerSidecar({ pluginId: "keel.computer-use", version: "1.0.0" });
