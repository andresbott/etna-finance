# Decisions

## Tabler Icons Filled Variant Approach
**Date:** 2026-03-25
**Context:** Needed both outline and filled star icons for the account favorite feature. Tabler Icons provides separate font files for outline (`tabler-icons-300`) and filled (`tabler-icons-filled`) variants.
**Decision:** Custom `@font-face` in `_tabler-filled.scss` with per-icon codepoint overrides, applied via `.ti-filled` CSS class modifier.
**Rationale:** Three approaches were considered:
1. ~~Import `tabler-icons-filled.min.css` globally~~ — rejected because it sets `.ti { font-family: "tabler-icons-filled" }` which overrides ALL icons to filled
2. ~~Switch to SVG icons (`@tabler/icons-vue`)~~ — rejected because it requires changing icon usage throughout the codebase; PrimeVue Button's `icon` prop expects CSS classes
3. **Custom `@font-face` + scoped codepoint overrides** — chosen. Only loads the font file and maps specific icons we need. Minimal footprint, no global side effects. Trade-off: manual codepoint lookup per icon.

## Balance Report Returns Both Native and Main-Currency Balances
**Date:** 2026-10-13
**Context:** `GET /fin/report/balance` returned a single `sum`. #68 changed it from the account's own currency to the main currency, but the account entries view, the accounts page and the revaluation dialog kept treating it as the account's currency. A EUR account then showed its opening balance converted to CHF (25,689.66 instead of 27,309.96).
**Decision:** Every balance point carries `nativeBalance` (account currency) and `mainCurrencyBalance` (main currency), plus `hasUnconvertedAmounts` and `entryCount`. `sum` was removed so no caller keeps reading the old meaning.
**Rationale:** Three approaches were considered:
1. ~~Always return the account currency~~ — rejected because the overview chart and the account-type totals add up accounts in different currencies and need each step converted at its historical rate, which belongs in the backend
2. ~~A `native=true` query flag~~ — rejected because the same field would hold different currencies depending on the request, which is the ambiguity that caused the bug
3. **Both values, named by currency** — chosen. Both are already computed for every step, so the cost is negligible, and each caller picks the field it needs. Investment accounts convert positions from the instrument currency to the account currency through the main-currency rates.

## Node and npm Versions Pinned for a Stable Lockfile
**Date:** 2026-10-14
**Context:** CI built the web UI with Node 22 (npm 10) while development used Node 24 (npm 11). npm 11 drops optional peer dependencies from `package-lock.json` that npm 10's `npm ci` requires, so a lockfile rewritten by a local `make run-ui` (which ran `npm install`) failed CI. The reverse also broke: with npm 11 in CI and an npm 10 lockfile, `make package-ui` rewrote the lockfile and GoReleaser would refuse the dirty tree.
**Decision:** `.nvmrc` pins the exact Node version, which also fixes the bundled npm, and both workflows read it through `node-version-file`. `devEngines` in `webui/package.json` makes `npm install` and `npm ci` fail on an older or different-major Node or npm. The Makefile installs with `npm ci` behind a stamp file, so builds never write the lockfile; only a deliberate `npm install` does.
**Rationale:** Three approaches were considered:
1. ~~Bump the hardcoded `node-version`~~ — rejected because a floating major lets CI move to a newer npm before developers do, which is how the mismatch happened
2. ~~`packageManager` + Corepack~~ — rejected because Corepack only manages npm when opted in, and Node stopped bundling Corepack in v25
3. **`.nvmrc` + `devEngines` + `npm ci` in builds** — chosen. One file sets the version for local and CI, npm itself rejects the wrong toolchain, and the lockfile only changes when dependencies do.

## Auth Methods `none` and `proxy` Replace the Login
**Date:** 2026-12-18
**Context:** Etna had its own login with passwords and session cookies. It was off by default, and the server then listened on all network interfaces. The go-bumbu reference app uses two methods instead: `none`, and `proxy` with a user name from a trusted proxy header.
**Decision:** `Auth.Method` is `none` or `proxy`, and the login is gone. One guard covers the whole `/api/v0` subrouter. The config loader refuses settings that would open Etna without a sign: `Auth.Enabled: true`, `proxy` without `TrustedProxies`, `TrustedProxies` without a `Method` (a mistyped key such as `method` is ignored), `TenantHeader`, and a wildcard `BindIp` under `none`. Under `none`, an empty `BindIp` means `127.0.0.1`. All users share all data.
**Rationale:** Three approaches were considered:
1. ~~Copy the whole auth stack of the reference app~~ — rejected because it adds tenants and user tables that nothing in Etna reads. Separate data per user would need a data migration later
2. ~~Add `proxy` next to the login~~ — rejected because it keeps password and session code, and needs a header check of our own that `go-bumbu/userauth` already has
3. **Replace the login** — chosen. It is the least code, and the config keys match the reference app. Etna is stricter in two points: the reference app trusts every peer when `TrustedProxies` is empty, and it wraps each route. With one guard, a forgotten route stays closed. Trade-off: an old config with a login no longer starts, and an install without `BindIp` is no longer reachable from other devices. The "Upgrading" section of `README.md` covers both.
