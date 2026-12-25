# Catalog notes (deferred to the merging agent)

This change deliberately does **not** edit `plugins/keel.plugin-market/catalog.json`
or `plugins/COVERAGE.md`: a concurrent agent owns those files. Apply the following
after the merge, then run `node scripts/plugin-catalog.mjs --write` and `--check`.

## 1. `catalog.json` — `dsh.skill` entry

Current (around the `dsh.skill` entry):

```json
"coverage": {
  "covered": false,
  "status": "planned",
  "keelPluginId": "keel.skills",
  "tools": [],
  "note": "由 keel.skill 改名（复数统一），能力面不变"
}
```

Suggested:

```json
"coverage": {
  "covered": true,
  "status": "delivered",
  "keelPluginId": "keel.skills",
  "tools": [
    "keel.skills.ls",
    "keel.skills.view",
    "keel.skills.manage",
    "keel.skills.sources"
  ],
  "note": "由 keel.skill 改名（复数统一）；内建插件 keel.skills 交付，linked-file 读取（references/templates/scripts/assets）"
}
```

## 2. `catalog.json` — `keel.skills` entry

Current:

```json
"coverage": {
  "covered": false,
  "status": "planned",
  "keelPluginId": "keel.skills",
  "tools": []
}
```

Suggested:

```json
"coverage": {
  "covered": true,
  "status": "delivered",
  "keelPluginId": "keel.skills",
  "tools": [
    "keel.skills.ls",
    "keel.skills.view",
    "keel.skills.manage",
    "keel.skills.sources"
  ],
  "note": "内建插件（internal/pluginpkg/builtin/keel.skills.yaml）；工具是 Internal，模型面仍是 harness 所有的 skills 聚合工具"
}
```

Notes for the merger:

- The four tool names are the **declared internal** names
  (`permissions.tools` in the manifest). They are never published to the model:
  `toolsurface` keeps the constant `skills` aggregate tool, and the plugin tools
  are reachable only through the plugin manager / bridge. If the catalog gate
  requires published wire spellings instead, use
  `keel_skills_ls`, `keel_skills_view`, `keel_skills_manage`, `keel_skills_sources`
  (`pluginpkg.NormalizePublishedToolName`), but the change tasks name the declared
  spelling.
- `keel.skills` must name itself as `keelPluginId` (the validator enforces this
  for `keel.*` rows).

## 3. `plugins/COVERAGE.md` §A row

Current (line 49):

```
| skill | 技能发现/装载/工具 | `keel.skills` | in-process | W1 | planned（由 `keel.skill` 改名） |
```

Suggested:

```
| skill | 技能发现/装载/工具 | `keel.skills` | in-process | W1 | delivered（内建插件 `keel.skills`；linked-file 读取与 linkedFiles 清单） |
```

## 4. `plugins/COVERAGE.md` §E rows

Current:

```
| `dsh.skill` | `keel.skills` | planned | W1 | `dsh.skill` |
| `keel.skills` | `keel.skills` | planned | W1 | `dsh.skill` |
```

Suggested:

```
| `dsh.skill` | `keel.skills` | delivered | W1 | `dsh.skill` |
| `keel.skills` | `keel.skills` | delivered | W1 | `dsh.skill` |
```

## 5. §H

§H is generated from the catalog (`node scripts/plugin-catalog.mjs --write`);
do not hand-edit it after the two §A/§E rows change.

## Evidence of the current gate state

`node scripts/plugin-catalog.mjs --check` currently fails on the concurrent
`plugins/keel.memory` package ("installed official plugin keel.memory has no
catalog entry"), not on this change. Re-run after both catalog updates land.
