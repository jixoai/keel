# slice 1a evidence — Work roster: teams → Bots, stable order

Script: `capture.mjs` (drives the packaged `?fixture=1` build in headless
Chrome; before = `/tmp/keel-roster-before`, after = `/tmp/keel-roster-after`).
The report's `checks` are fail-able; this file names what each shot asserts.

| shot | asserts |
|---|---|
| `before-1280x900.png` | before 1280x900: Work > Bots, initial order (1280×900) |
| `before-1280x900-clicked.png` | before 1280x900: after opening 管家 (1280×900) |
| `before-390x844.png` | before 390x844: Work > Bots, initial order (390×844) |
| `before-390x844-clicked.png` | before 390x844: after opening 管家 (390×844) |
| `after-1280x900.png` | after 1280x900: Work > Bots, initial order (1280×900) |
| `after-1280x900-clicked.png` | after 1280x900: after opening 知识库 (1280×900) |
| `after-390x844.png` | after 390x844: Work > Bots, initial order (390×844) |
| `after-390x844-clicked.png` | after 390x844: after opening 知识库 (390×844) |

Measured first-level order:

- **before 1280x900**: initial 客服一号 → 订单查询 → 售后升级 → 知识库 → 退款专员 → 管家; after opening 管家: 管家 → 客服一号 → 订单查询 → 售后升级 → 知识库 → 退款专员
- **before 390x844**: initial 订单查询 → 客服一号 → 售后升级 → 知识库 → 退款专员 → 管家; after opening 管家: 管家 → 订单查询 → 客服一号 → 售后升级 → 知识库 → 退款专员
- **after 1280x900**: initial 管家 → 订单查询 → 客服一号 → 售后升级 → 退款专员 → 知识库; after opening 知识库: 管家 → 订单查询 → 客服一号 → 售后升级 → 退款专员 → 知识库
- **after 390x844**: initial 管家 → 订单查询 → 客服一号 → 售后升级 → 退款专员 → 知识库; after opening 知识库: 管家 → 订单查询 → 客服一号 → 售后升级 → 退款专员 → 知识库

Checks: 32/32 passed.
