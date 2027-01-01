---
paths:
  - "internal/config/**"
  - "internal/admin/catalog/**"
  - "internal/admin/editor/**"
  - "internal/admin/section/**"
  - "internal/admin/configuration.go"
  - "etc/**"
  - "tests/test_config.json"
  - "admin_ui/src/features/config/**"
  - "conformance/admin/test_config.py"
---

# config.json, its catalog and its editor

What a new setting needs, and what the Configuration page may change.

- **Config** — JSON at `WATA_CONFIG_PATH` path, validated strictly by `internal/config`
- **Every key of config.json is in the catalog of the Configuration page** (`internal/admin/catalog`, served by `GET /api/config/catalog`): what it does, which services read it at start (`readers`, the ones a change restarts), what else reads it (`consumers`), what it changes, what it works with, its bounds and its default, and whether the page may change it. **A key added to config.json, or to a section's own settings, needs its entry**: the tests of `internal/admin/catalog` and `internal/admin/editor` fail on a key of `etc/config_example.json`, a key a section reads or a path the code names that has none, on an entry nothing reads, on bounds the wrong way round, and on an `access` the editor contradicts. A save is previewed (`POST /api/config/validate` gives the changes, what they reach, and what works against what, `catalog.Warnings`: one that may be meant, as a trailing stop that arms above the day's target, names the settings it rests on, `Of`, and is said only when the save changes one of them), written down key by key, values masked (`<config>.changes.jsonl`, `GET /api/config/history`), and said in the audit entry. The page's model of it is `admin_ui/src/features/config/catalog.ts`. A parameter's `caveats` are its warnings: the first is on its row, read before anything is opened, the others under "What it changes", so the one that matters most comes first; an optional rule's are all under its title. Each group is under a section of the menu (a group's `section`, the `sections` of `catalog.json`, held to `MENU_SECTIONS` of `navigation.ts`), and each parameter under a block of its group (the `blocks` of `catalog.json`: the first whose paths hold it; a key nothing reads under "Read by nothing"): a key added needs its block too (`internal/admin/catalog/described_test.go`), and the guide's pages of the settings written anew (`guide.md`). The page's icons are `features/config/configIcons.tsx`; the services' marks are `components/BrandMark.tsx`, each listed in `public/third-party-notices.txt`. The page itself is sent with `Cache-Control: no-cache` (`internal/admin/pages.go`): kept by a browser, a page of before asks for assets a deploy replaced.
- **Admin config edits only touch `trade.rules`, `trade.config`, `reporting`, `logging.level` and the admin's limits** (`admin.session_*`, `backtests_enabled`/`backtests_max_queued`/`backtests_max_period_days`/`backtests_signal_cache_mb`, `mcp_enabled`, `admin.mcp`, `admin.ai_agent`; checked against the catalog's bounds by `checkOwn`, and by `checkLimits` of `internal/config`) (`internal/admin/editor`); everything else is merged back from disk, on save and on backup restore alike (both go through `merge`). `protected` lists the infrastructure keys inside those sections (service URLs, listen address): a new key there that says where a service connects must be added to it. Services read the config at start, so a saved change applies at each service's next start. One section can also be saved alone from another page (`Editor.SaveSection`, only for `sections`: the price recorder's, from its provider): it goes through `Editor.Save`, so the same merge, validation, revision check, backup and audit apply.
