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
**Decision:** `.nvmrc` pins the exact Node version, which also fixes the bundled npm, and the workflows read it through `node-version-file`. `devEngines` in `webui/package.json` makes `npm install` and `npm ci` fail on an older or different-major Node or npm. The Makefile installs with `npm ci` behind a stamp file, so builds never write the lockfile; only a deliberate `npm install` does.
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

## A Home You Live In Counts the Rent It Saves
**Date:** 2026-10-21
**Context:** The real-estate simulator gave a home you live in no rent, so its IRR would only have counted the costs. The page and the list showed "—" and Save stored 0, while the comparison chart and the year-1 yields still showed costs-only figures. Such a home couldn't be compared with a portfolio or a bond, whose owner still pays rent somewhere.
**Decision:** For a home you live in, `monthlyRent` is the rent you would pay to live there, and it counts as the home's rent everywhere: the IRR, the projection, the chart, the year-1 yields, the NOI, the cash flow, the DSCR and the rate stress test. Only what comes out of the owner's income leaves it out: Affordability. It is never taxed (the imputed rental value is), and it has no vacancy or management.
**Rationale:** Three approaches were considered:
1. ~~Keep no IRR for a home you live in~~ — rejected because the case couldn't be compared with anything, and the chart and the yields stayed costs-only
2. ~~Count the saving only in the IRR, the projection and the chart~~ — rejected because the Overview would show a costs-only year-1 yield right above an IRR that counts the rent
3. **The rent saved is the home's rent, but never received** — chosen. Every return on the page agrees, and the IRR becomes the buy-vs-rent break-even: buying wins when it beats what renting and investing the same money would earn. The checks of what you pay from your income stay cash-only.

## Affordability Uses the Case's Own Rates and Costs
**Date:** 2026-10-23
**Context:** The real-estate simulator showed two affordability figures: Affordability (Actual Cost), the mortgage payments and the recurring costs less the rent, and Affordability (Bank Check), a Swiss bank's check with the interest at an imputed rate (5% by default) and the bank's upkeep share (1% of the value, or 15% of the rent). For the default case they read 36.66% and 55.24%.
**Decision:** One Affordability figure, counted like the bank's check (interest on the whole mortgage and the part above 2/3 of the lending value amortized within the Swiss term, plus costs, less the rent a rental receives), but with each mortgage at its own rate and the recurring costs of the Cash Flow tab as the costs. The imputed rate (`bankImputedRatePct`), the upkeep shares (`bankUpkeepPct`, `bankRentUpkeepPct`) and Rent the Bank Needs are gone; a stored case keeps the old fields until it is saved again, and nothing reads them.
**Rationale:** Three approaches were considered:
1. ~~Keep both figures~~ — rejected because one figure was wanted, and the two could differ by 20 points
2. ~~Keep only the actual cost~~ — rejected because it counts an annuity's whole principal, which builds equity, as a cost, where the bank's check counts only the amortization the rules require
3. **The bank's check with the case's own rates and costs** — chosen. One figure, in the shape banks check, from the numbers the case already has. Trade-off: banks charge about 5% and their own upkeep estimate, so a case below 33% here can still fail at a bank; the help text says so.

## Features and the Date Format Are Runtime Settings
**Date:** 2027-01-02
**Context:** The config file turned the tools, the investment instruments and RSU on, and set the date format. A change needed access to the server and a restart.
**Decision:** The user changes them in the UI, and the database holds them. Currencies, the attachment size, auth and everything else stay in the config file. The old config keys are only initial values: Etna copies them on the first start, ignores them after that, and warns while they are set.
**Rationale:** Three approaches were considered for the old keys:
1. ~~Remove the keys~~ — rejected because an upgrade would turn off the features of every install, and a new install could not start with features on
2. ~~A key in the config file wins over the database~~ — rejected because a switch in the UI would then do nothing, or need a locked state
3. **Initial values only** — chosen. Existing installs keep their features, and only one place decides afterwards. Trade-off: a later change of a key has no effect, so Etna logs a warning.
