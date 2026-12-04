# Tasks: keel-ui-form-contracts

> Fast release lane: the provider-credential fix ships first; the full input
> sweep follows in the same change before release.

## 1. Dialog frame

- [x] 1.1 Rewrite `web/src/ui/kit/components/dialog.tsx` so the card is a flex
      column: fixed header, body region, fixed footer; only the body Scroll
      scrolls. Preserve existing props (`maxHeight`, `fill`, safe area, close).
      Evidence: `dialog.tsx` renders header/body(Scroll)/footer; `nsh test
      --target tui src/ui/kit/components/overlay.test.tsx` 7/7 pass (short,
      long, nav, fill, open/close).
- [x] 1.2 Add optional `nav` / `navWidth`; when present, only the right body
      scrolls. Add testIDs for header/body/nav/footer.
      Evidence: `nav`/`navWidth`; IDs `${testID}-header|body|scroll|nav|footer`.
- [x] 1.3 Tests: header/footer stay put while body content overflows; nav stays
      fixed; short dialog stays compact; `fill` and `maxHeight` behavior.
      Evidence: overlay.test.tsx layout assertions; TUI does not carry an
      explicit card height, so the fill test pins region order + fixed footer and
      the web/native hosts own the definite height.
- [x] 1.4 Audit long dialogs and add `maxHeight`/`fill` or nav where needed;
      remove any nested whole-card Scroll.
      Evidence: Bot/Team/Group/Account create and picker dialogs no longer nest
      a bounded ScrollArea; the Dialog body is the only scroll. Bot/Team/Group
      create and picker dialogs carry an explicit `maxHeight` (560/640 desktop,
      520/600 at 390); the account create/key dialogs are short and stay on the
      Dialog window cap. The provider editor keeps `maxHeight={720}`. The model
      picker's list keeps its own viewport as a deliberate, commented exception
      (a picker with a fixed selection summary above it). The search field now
      scrolls with the body in the three pickers; that is the accepted cost of
      one scroll region. `web/scripts/ui-form-evidence.mjs` measures the
      header/footer and left-nav geometry before/after scrolling.

## 2. Credential input

- [x] 2.1 Add `web/src/screens/settings-credential.tsx` with the
      mode switch (`服务密钥` / `凭据引用`), service-key field + save action,
      reference Combobox with inline-start env/secret select, suggestions and
      one error slot.
      Evidence: mode switch (product Segmented), service-key InputGroup,
      reference Combobox with inline-start env/secret Select and suggestions;
      one Field error slot.
- [x] 2.2 Add secret-storage availability handling: disabled service-key
      option, neutral explanation, default to reference when unavailable,
      map `KEEL_SECRET_KEY` server failures to setup guidance.
      Evidence: unavailable option disabled, neutral copy without the internal
      key name; reference mode remains usable; test "密钥库禁用时切到引用模式".
- [x] 2.3 Replace `DirectCredentialField` and the separate `凭据引用` Field in
      `web/src/screens/settings.tsx` with `CredentialInput`; derive mode/kind
      from the stored credential; keep `secret:provider_<id>` on save.
      Evidence: `settings.tsx` uses CredentialField; `settings-models.test.tsx`
      direct-key, prefill, save and unavailable scenarios pass.
- [x] 2.4 Tests: default mode, mode switch, env/secret prefix, suggestion
      commit, free-text env, preview after save, unavailable state has no red
      error, error appears once in the credential block.
      Evidence: `nsh test --target tui src/screens/settings-models.test.tsx`
      (full file) green after the migration.
- [x] 2.5 Verify against the real provider dialog with no `KEEL_SECRET_KEY`
      (dev server start without it) and with it set.
      Evidence (2026-12-04, main `84ae4228`, two real `keel serve` instances on
      SQLite with `auth = "local-only"`): without the key the dialog renders the
      neutral unavailable explanation in reference mode and no service-key
      field, and never mentions `KEEL_SECRET_KEY`; with a 32-byte key the
      service-key mode switches in and the paste field renders. Both 1440 and
      390, 0 page/console errors. Details and commands:
      `evidence/real-server.md`; screenshots `evidence/screens/uf-real-*.png`.

## 3. Shared composite controls

- [x] 3.1 Add `InputGroup` (+ Input/Addon/Text/Button) to the kit, following
      shadcn-nsh; export from `index.ts`.
      Evidence: `input-group.tsx` + `input-group.test.tsx` 7/7 pass.
- [x] 3.2 Extend kit `Combobox` with `prefix`/`suffix` slots (default search
      icon) without changing existing call sites.
      Evidence: `combobox.tsx` prefix/suffix props; default-prefix and custom
      slot tests pass.
- [x] 3.3 Run the full input audit (credential references, MCP headers/env,
      secrets, search/filter, inline addons) and migrate repeated one-offs to
      `CredentialInput`, `InputGroup` or `Combobox`; leave a comment for each
      intentional exception.
      Audit (2026-12-02) found P1/P2 migrations still open; all are closed now:
      issued Bot/account one-time secrets and the account create/reset
      password+regenerate rows use `InputGroup` readonly+copy/regenerate;
      provider add-model and `CredentialField` save row were already done;
      nested ScrollAreas in the Bot/Team/Group/Account create and picker dialogs
      and the board needs picker are gone (Dialog body scroll + `maxHeight`);
      the page-level Bot/Team action/save errors stay silent while the overlay
      that reports them is open, so one failure renders once.
      Evidence: books 33/33, bots-teams 29/29, `nsh check` exit 0; the two
      account-key tests read the issued key through the input's value.
- [x] 3.4 Kit tests for InputGroup addons/focus and Combobox prefix.

## 4. Gates

- [x] 4.1 `nsh check`, `nsh test --target tui`, `nsh package --target web`.
      Evidence (2026-12-03, main after the ChatView merge): `nsh check` exit 0;
      full `nsh test --target tui` 590/590; `nsh package --target web` built
      Keel, 13.9 MB.
- [x] 4.2 Visual evidence at 390 px and desktop: provider dialog credential
      modes, long dialog fixed header/footer, left-nav dialog body scroll.
      Evidence: `web/scripts/ui-form-evidence.mjs` regenerates
      `openspec/changes/keel-ui-form-contracts/evidence/index.html` from the
      packaged build (10 shots / 3 steps, 0 failed checks, 0 errors): S2API
      credential reference/service-key modes at 1440 and 390, the provider
      long form with the body scrolled while the header/footer stay fixed, and
      the kit overlay harness at 1440/390 for the long and left-nav dialogs
      (0 failed checks; nav/header/footer rectangles unchanged after scrolling).
      One P2 is recorded: at 390 the settings page's model-fact summary behind
      the modal overflows to 427px; the dialog card itself does not overflow.
- [x] 4.3 Independent subagent review; fix P0/P1 before release.
      Review found no P0 and four P1s; all fixed:
      (1) service-key mode no longer saves a hidden reference draft;
      (2) `maxHeight` caps a content-sized card (short stays compact), `fill`
      owns the definite height; a capped-short TUI test covers it;
      (3) the unavailable explanation renders in reference mode; the harness
      now simulates `secretsUnavailable` and the test asserts the copy without
      the internal key name;
      (4) TUI cannot drive a nested Scroll, so the long/nav tests pin the
      body-vs-card geometry, clipped last line and fixed footer instead of a
      synthetic scroll offset; the web host owns actual wheel scrolling.
      New regression tests: stale hidden reference, capped short dialog,
      secret-unavailable default reference.
- [ ] 4.4 Bump the product version, publish a patch release with the normal CI
      release workflow, verify assets and the site/version references.
