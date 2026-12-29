# realtime-entity-events delta (keel-liustack-kernel-only)

## MODIFIED Requirements

### Requirement: One tenant file has one probe shared by both surfaces

The cross-process identity probe MUST be reference-counted per tenant file for identity
subscribers only: the first identity subscriber starts at most one probe, additional identity
subscribers share it, and only the last identity cancel stops it. The probe MUST hold a
tenant-handle reference while it runs so the LRU cannot evict the file mid-subscription.
Session SSE no longer shares this probe: it uses the liustack cdc/queue Follow watcher
(`internal/store/cdc_watch.go`), which is reference-counted per tenant independently.

#### Scenario: identity and session subscribers overlap

- **WHEN** an identity subscriber and a session subscriber for the same tenant
  are both live
- **THEN** exactly one identity data_version probe and one session cdc/queue watcher run
- **WHEN** the identity subscriber cancels while the session subscriber remains
- **THEN** the identity probe stops while the session cdc/queue watcher keeps running
- **WHEN** the last subscriber cancels
- **THEN** both watches stop and release their tenant-handle references
