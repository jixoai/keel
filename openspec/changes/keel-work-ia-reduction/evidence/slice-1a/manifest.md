# slice 1a evidence — Work roster: teams → Bots, stable order

Script: `capture.mjs` (drives the packaged `?fixture=1` build in headless
Chrome; before = `/tmp/keel-roster-before`, after = `/tmp/keel-roster-after`).
It waits until the auth gate is gone and the roster has settled, asserts each
PNG's size and mean luminance (a dark login card fails), asserts the DOM
content, and binds the report to the commits and the clean-tree fact.

Commit binding: base `d26c4eb0`, main `47b0ba4b`, code
`0548ef0b`, sourceDirtyAtCapture `false`.

| shot | asserts | size | mean lum |
|---|---|---|---|
| `before-1280x900.png` | before 1280x900: Work > Bots, initial order | 1280×900 | 28.76 |
| `before-1280x900-clicked.png` | before 1280x900: after opening 管家 | 1280×900 | 30.18 |
| `before-390x844.png` | before 390x844: Work > Bots, initial order | 390×844 | 33.53 |
| `before-390x844-clicked.png` | before 390x844: after opening 管家 | 390×844 | 38.99 |
| `after-1280x900.png` | after 1280x900: Work > Bots, initial order | 1280×900 | 29.27 |
| `after-1280x900-clicked.png` | after 1280x900: after opening 退款专员 | 1280×900 | 30.42 |
| `after-390x844.png` | after 390x844: Work > Bots, initial order | 390×844 | 35.29 |
| `after-390x844-clicked.png` | after 390x844: after opening 退款专员 | 390×844 | 38.04 |

Measured first-level order:

- **before 1280x900**: initial 订单查询 → 客服一号 → 售后升级 → 知识库 → 退款专员 → 管家; after opening 管家: 管家 → 订单查询 → 客服一号 → 售后升级 → 知识库 → 退款专员
- **before 390x844**: initial 订单查询 → 客服一号 → 售后升级 → 知识库 → 退款专员 → 管家; after opening 管家: 管家 → 订单查询 → 客服一号 → 售后升级 → 知识库 → 退款专员
- **after 1280x900**: initial 管家 → 知识库 → 售后升级 → 客服一号 → 订单查询 → 退款专员; after opening 退款专员: 管家 → 知识库 → 售后升级 → 客服一号 → 订单查询 → 退款专员
- **after 390x844**: initial 管家 → 知识库 → 售后升级 → 客服一号 → 订单查询 → 退款专员; after opening 退款专员: 管家 → 知识库 → 售后升级 → 客服一号 → 订单查询 → 退款专员

Checks: 51/51 passed
(fail-able: any failed check exits non-zero; `report.json` lists every check).
