# Design: owner-bot-bootstrap

## Decisions

1. **Owner Bot is an independent Bot account, never a super admin.**
   The first super admin is a human account. Delegating that flag to a Bot would
   make every Owner Bot session cross-tenant. The seed therefore creates a
   `kind=bot` account and puts it in the built-in `tenant-admin` group, whose
   grants are every tenant-scope key. The Bot key principal still resolves
   `IsSuperAdmin=false` by construction.

2. **The `owner` handle is reserved by the idempotent seed.**
   The Bot handle is `owner`; the account username is `owner-bot`; the Role is
   `Owner`. The account/role/profile ids are deterministic UUIDv5 values derived
   from the tenant, so repeated startup converges. If a Bot with handle `owner`
   already exists, the seed leaves it and its account/profile untouched.

3. **Maximum authority is account grants ∩ Harness permissions.**
   The Owner Bot's Harness permission list is the full `tenant-admin` grant set
   (every key that `KeySpec.AllowsScope(tenant)` accepts). Its Harness tools are
   the current assembly's model-facing tool names. An empty/missing registry or
   model does not silently grant a blank surface; the seed skips with a warning
   until a complete default model exists.

4. **Default model comes from the active tenant model document.**
   `Runtime.Models().DefaultSelection()` is the same selection the next run
   resolves. The seed stores its provider/model on the Bot. A deployment with no
   complete default selection is not usable for any Bot; the seed logs
   `owner bot seed deferred: no complete default model` and retries on a later
   boot after the operator configures a model.

5. **Bootstrap has no separate code path.**
   Local-only/off startup uses `LocalAdmin`; auth=required startup finds the
   existing first super admin; the bootstrap handler calls the same seed with
   the newly created account. The seed's actor is always that human admin, so
   `CreateAccountAudited` and the Bot audit row name a real person.

6. **The roster path is a model tool, not hidden HTTP access.**
   `owner` is a product-extra aggregate tool with four actions. `create_bot`
   mints a new independent bot account/Role/Profile/Bot and an owner relation
   for the caller; it validates every input and every requested grant before the
   first write. The delegation rule is explicit: the caller must hold the
   account/Role/Profile/Bot creation keys, and every requested permission must
   already be in the caller's effective grants (capped at tenant). A caller
   cannot use the tool to grant itself or its new Bot more than it holds.
   `create_team` reuses the same
   `bot.invoke` check the HTTP TeamBot route uses. The tool's permission map is
   part of the runtime surface, so `account.permission.grant` (not the weaker
   `bot.create`) is the gate for `create_bot`.

7. **Only the deterministic seed is reconciled.**
   A previous assembly may have created the deterministic Owner Bot without the
   `owner` tool, or a partial seed may have left the reserved Role stale. On
   boot the seed recognizes its own Account/Profile/Role ids and refreshes the
   tenant-admin membership, Harness tools (read from the live assembly),
   tenant permissions, instruction and an incomplete/fake default model. A Bot
   with handle `owner` but a different Profile, Role, Account shape or disabled
   account is operator-managed and is left untouched; an archived Owner Bot
   stays archived. This makes in-place upgrades converge without violating the
   "never overwrite an operator-created Bot" rule. The seed is seed-managed:
   an operator who wants a least-privilege Owner Bot should create a different
   Bot or rebind/disable the seeded one.

## Flow

```text
serve starts
  → tenant + built-in groups seeded
  → runtime assembled (default model + tool registry available)
  → product layer:
      ExtraTools: owner tool (create_bot/create_team/list_bots/list_teams)
      local-only/off: ensureOwnerBot(local admin)
      auth=required: ensureOwnerBot(first enabled super admin), if any
      OnBootstrap: ensureOwnerBot(new super admin)
  → Owner Bot appears in GET /v1/bots with `owner` in its Harness
  → owner calls owner.create_bot / owner.create_team
```

The seed is best-effort at boot: a model-less deployment still serves its admin
surface. A seed error is logged and does not abort the listener; a later boot or
bootstrap retries because every write is idempotent.

## Risks

- Adding the Owner Bot account to `tenant-admin` gives it the same tenant-wide
  authority as a human tenant administrator. That is the requested "owner"
  semantics; the super-admin flag and cross-tenant reach remain unavailable.
- The tool list is a snapshot of the assembly at seed time. A later plugin that
  adds tools does not retroactively enter the existing Harness; the operator can
  edit the Bot through the normal Harness UI or a future change can widen it.
- Auto-issuing a plaintext Bot key would be a credential leak. This change does
  not do that; keys remain an explicit operator action.
