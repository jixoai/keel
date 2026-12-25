# keel-sandbox

Issue #159: sandbox capability mapping (host directory views, command views, guardian),
with the Bot workspace kept private. This change is the design + slice 1 + slice 2
(guardian decision chain) + slice 1c (host capability mapping) + slice 1d (host-root
protection binding, #179); no UI, and OS-level syscall containment is not claimed.
