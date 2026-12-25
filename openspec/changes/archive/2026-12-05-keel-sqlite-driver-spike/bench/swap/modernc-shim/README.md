# modernc API shim over liustack (spike only)

This module is **not** a production adapter and must not be shipped. It exists
only so the unmodified `internal/store/sqliteadapter` compiles against
`github.com/liustack/sqlite v0.5.0` for the conformance run. It deliberately
weakens the modernc contract in four ways:

1. **No authorizer.** `RegisterConnectionHook` is recorded and invoked with a
   fake connection whose `RegisterAuthorizer` discards the policy. A faithful
   shim would fail `Open` because liustack has no public authorizer hook. The
   adapter's `TestTenantGuard*` failures are therefore part of the evidence,
   not shim bugs.
2. **`Error.Code()` returns the primary code.** `Error` aliases
   `liustack.Error`, whose `Code()` is primary and `ExtendedCode()` is
   extended; modernc's `Code()` is extended. Keel's `Classify` and
   `ConstraintInvalid` compare extended codes, so duplicate/foreign-key/CHECK
   mapping fails by construction. This is an adapter-local change, not a
   liustack defect.
3. **DSN differences.** `cleanDSN` strips modernc-only
   `_time_integer_format`/`_inttotime` and sets liustack `_wal_limit=0` so the
   adapter's WAL governor is the only governor. The swap run therefore does not
   test modernc's time-binding extension or liustack's own WAL restart.
4. **Hooks are called manually.** `Driver.Open` calls the recorded hooks after
   `liustack.NewConnector(...).Connect`, with a `hookConn` that only implements
   `RegisterAuthorizer`. This mirrors call order, not a real driver capability.

Use `../run.sh` to reproduce. Do not use this module as a dependency, and do
not treat its pass counts as a production swap result.
