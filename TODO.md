<!-- todo:guide — managed by todo; this block is rewritten on save. Docs: https://github.com/candy-tools/todo
This file is a todo list managed by "todo", a terminal TODO app:
https://github.com/candy-tools/todo

todo watches this file and reloads it automatically when it changes on disk, so
you — human or agent — can edit it directly in any editor. Keep to this format
so todo can parse what you write:

  # Heading           Headings ("#" to "######") are categories; they nest by
                      heading level.
  - [ ] Open task     A "- [ ]" line is an open task; "- [x]" marks it done.
  - [/] In progress   "- [/]" flags a task in progress, "- [>]" defers it.
  - [x] Done task     Tasks must live under a category heading.
    - [ ] Subtask     Indent by two spaces to nest a subtask under a task.
    Description text  An indented, non-checkbox line is the task's description.

Notes for editors:
- Text above the first heading (this block included) is preserved on save.
- todo rewrites the file into the canonical form above on every change, so any
  other free-form markdown placed between items is not kept.

Prefer the CLI over editing by hand: it writes this file in the exact format
above. `todo add`, `todo done|progress|defer|reopen`, `todo edit`, `todo rm`
and `todo list --json` cover the common actions — run `todo --help`.
-->

# TODO — Future items to check / implement

## Deferred items

- [ ] **Timeseries series orphaned on instrument rename/delete** — The relational store (GORM) and the `go-bumbu/timeseries` store have no transactional relationship. Series are keyed by symbol (`price:SYMBOL`, and `eps:SYMBOL` once EPS lands), so deleting or renaming an instrument leaves orphaned timeseries series with no migration path. Need a strategy for: (a) timeseries data lifecycle when instrument metadata changes, (b) whether symbol is the right join key or a stable instrument ID should be used in the series name, (c) garbage collection / `Wipe` of orphaned series. (Inherited from market-data TODO #13; applies to the existing price series today and to EPS when migrated.)
- [ ] **Return the opening balance from `/fin/entries`** — The account entries view (`AccountEntriesView.vue`) makes a second call to `/fin/report/balance` for the day before `from` to get its opening balance, then adds the `priorBalance` returned by `/fin/entries`. Returning the opening balance (in the account's own currency) from `/fin/entries` next to `priorBalance` would give the view everything in one consistent response and remove the day-before date arithmetic in the frontend.

## Missing features

- [ ] **Scheduled operations** — Recurring transactions, e.g. rent payment, salary income
- [ ] Mortgage tracking
- [ ] Adjust the dashboard to inflation

## Fin calculator

### NEW

- [ ] New buy VS rent analysis
  i want to refactor the buy vs rent analysis in a way that we compare the money we put in into both

### Bugs

- [ ] exiting simulation with unstaged changes should warn
- [ ] **A new bond case lists 0.00%** — The list computes the real-estate and portfolio ROIs from the case but keeps a bond's saved YTM, which runs from the day it was saved, so a bond case created with "Add Simulation" shows 0.00% until it's saved.

### Comparison chart

- [x] **Comparison chart compounds yield on initial equity** — `computeCumulativeGrowth` (`FinancialSimulatorView.vue`) compounds `computeRealEstateAnnualYield`, but each year's yield is that year's gain ÷ the *initial* equity, so compounding assumes every year's gain is reinvested at the original leverage. Over 20 years Basel shows 30.7× equity vs 6.3× actual (value − debt + cumulative cash flow); Casa sarah 55k shows 298× vs 5.5×. Plot the real equity path instead (appreciation there is also linear: market value × g every year). Fixed: the chart plots the growth from `computeRealEstateProjection`: value − debt − the gains tax of a sale + the after-tax cash flow so far, against the cash put in (equity + purchase costs), with the value compounding. Basel: 6.1× after 20 years with the default rent growth and cost inflation; the Casa sarah cases start underwater. `computeRealEstateAnnualYield` is gone.
- [x] **ROI column mixes definitions** — Real estate saves the year-1 Total Levered Yield after tax (without purchase costs); the portfolio simulator saves an after-fee, after-tax annual growth rate (`computePortfolioExpectedReturn`). Both sit in the same "ROI" column but aren't comparable. The stored value is only refreshed on Save, so it also goes stale after formula changes. Fixed: every ROI is an after-tax IRR from `irrPct` (`lib/simulators/irr.ts`): real estate over its holding period, the portfolio from its own projection (the straight-line tax estimate is gone), and the bond's YTM. The list computes the real-estate and portfolio ones from the case, so they don't go stale or show 0.00% before the first save; a bond keeps the YTM saved with it.

### ROI

- [x] **Headline ROI is a year-1 snapshot driven by appreciation** — 88% of Basel's 18.28% comes from the 4% appreciation input; at 0% appreciation it's 2.3%. The 20-year IRR (incl. purchase costs and a 3% selling cost) is 9.0%. Replace the saved ROI with an IRR (see Missing metrics). Fixed: the saved ROI is the after-tax IRR of buying, holding for the case's holding period (default 20 years) and selling with its selling costs (default 3%), from `computeRealEstateReturn`. The page shows it next to the IRR with the value flat: Basel 9.38%, 2.25% without appreciation (the 9.0% above had flat rent and costs).
- [x] **Purchase costs excluded from all yields** — "Total Invested (Equity + Costs)" is shown, but every yield divides by equity only. With costs included, Basel drops from 18.3% to 17.0% and Casa sarah 55k (8% transfer tax) from 29.3% to 19.4%. Fixed: the year-1 yields divide by the cash put in (equity and purchase costs), and the IRR pays the purchase costs at the start. Basel's year-1 yield is 16.97%, Casa sarah 55k's 19.40%.
- [x] **ROI ignores market value below purchase price** — Casa sarah 55k was bought at 55k but is worth 35k: an instant −20k (2.2× the equity) that no yield reflects; ROI still shows 29.3%. Fixed: the IRR sells at the market value, so the gap counts: Casa sarah 55k earns 12.96% a year over 20 years and about 5% over 10, against the 29.26% saved before.
- [ ] **Own-use IRR** — A home you live in shows no IRR ("—", saved as 0): without the rent it saves, its return would only count the costs. Count the rent saved (show the rent field for own use, as the rent you'd pay to live there); see the buy vs rent analysis under NEW.

### Inconsistent calculations

- [x] **Unfunded mortgage gap silently ignored** — Mortgage principal = (price − equity) × split %. If the splits don't add up to 100% (or there is no mortgage), the gap isn't financed by anything and the yields go up. The split warning only shows with 2+ mortgages; with a single mortgage the split field is hidden, so a bad split can't be fixed. The legacy migration in `legacySplitPct` (called by `normalizeRealEstateParams` in `realEstate.ts`; principal → splitPct) also ignores additional equity. Fixed: a new case (stored without mortgages) gets the default 100% mortgage, so it no longer opens at a 28% ROI; a single mortgage always finances 100%; legacy principals keep their ratio and add up to 100%. Both simulators warn whenever the mortgages don't finance exactly price − equity (`financingGap`), whatever the number of mortgages. With 3+ mortgages, changing one split still leaves the others alone.
- [x] **Owner-occupier and investor views mixed** — In detailed mode, vacancy and management fees (rental-only) count as the owner's dead money in Rent Equivalent (218/mo for Basel) and as housing cost in Affordability, while rent income is ignored in Affordability. Consider an owner-occupied / rental toggle that selects the relevant metrics. Fixed: Rent Equivalent leaves out vacancy and management (Basel: 1,968/mo), and affordability is the part of the housing cost the rent doesn't cover, as a share of gross income (Basel: 0.11%; unchanged for own use). Own-use ROI still leaves out the rent saved, and the page still shows every metric for both uses.
- [x] **Breakeven rent formula in detailed mode** — Vacancy and management are taken as % of the current rent instead of the breakeven rent. Correct: `(fixed costs + mortgage payments) / (12 × (1 − vacancy% − management%))`. Fixed: uses that formula, and shows — when vacancy and management take the whole rent.

### Modeling assumptions

- [x] **Affordability ratio uses the actual rate against the bank's 33% threshold** — Swiss banks compute affordability with an imputed ~5% rate + amortization of the part above 2/3 within 15 years + ~1% of the value for upkeep. Basel as own use shows 15.3% on the page vs 30.8% with the bank method. Show the bank-style ratio next to the actual-cost one. For a rental, banks check the rent instead: it must cover 5% interest, the amortization and ~15% of the rent for upkeep (Basel would need 5,167/mo). Fixed: the page shows the bank check next to the actual cost, and only the bank check gets the 25%/33% colours. It charges the imputed rate on the mortgage, the part above 2/3 of the lending value over the Swiss term (15 years own use, 10 rental) and the upkeep (% of the value own use, % of the rent rental); the rate and both upkeep shares are per-case inputs (5%, 1%, 15%). As with the actual cost, the rent pays first; the Affordability tab also shows the rent the bank needs. Basel: 30.8% own use; as a rental 12.6%, needing 5,167/mo.
- [x] **Rent Equivalent excludes the opportunity cost of equity** — Basel shows 1,968/mo vs a 2,729 market rent. With 4% on the 309,700 cash invested, owning costs ~3,000/mo before appreciation. Add the opportunity cost with a configurable rate. Fixed: the Rent Equivalent adds the opportunity cost of the cash put in (equity + purchase costs) at a per-case rate, default 4%; Basel: 3,000/mo. Appreciation stays out of it.
- [x] **Rent and costs flat while value grows** — Over long horizons the gross yield on value shrinks unrealistically. Add rent growth and cost inflation inputs. Fixed: rent growth (also for the imputed rental value) and cost inflation inputs, default 1.5%. `computeRealEstateProjection` grows them year by year and compounds the value; it drives a new Projection tab and the comparison chart. Vacancy and management follow the rent; the other costs, the maintenance reserve included, follow the cost inflation rather than the value (the value growth is mostly land).
- [x] **Amortization type** — Always modeled as an annuity; Swiss direct amortization is usually a fixed yearly amount (Basel 2nd tranche, year-1 principal: 6,789 annuity vs 7,667 linear). Add a per-mortgage option (the Spanish cases do use annuities). Fixed: each amortizing mortgage is an annuity or linear (`amortizationType`, older cases load as annuities); a linear mortgage reports its year-1 payments and its total interest. Indirect amortization (pillar 3a) is left out: it only pays off through the 3a tax deduction and returns.
- [x] **Taxes** — "Simplified Taxable Income" (20% of gross rent) doesn't use the interest and maintenance entered, and taxes never reach cash flow or ROI. Model after-tax cash flow (rental income tax net of interest and maintenance at the marginal rate; property gains tax on sale). Fixed: a marginal income tax rate taxes the rent net of the recurring costs and the year's interest (a loss lowers the tax on other income); for own use it taxes an imputed rental value net of them (0 means none: Spain, or Switzerland once the Eigenmietwert goes on 1 Jan 2029). A property gains tax applies to the gain over the price and purchase costs. The page shows the tax, the after-tax cash flow and the after-tax ROI, which is what Save stores; the projection takes the gains tax off a sale each year. Both rates default to 0, so stored numbers only move once a case gets its rates. "Simplified Taxable Income" is gone.

### Swiss rules

- [x] **Swiss Mortgage Reference used the purchase price** — The maximum 1st and 2nd mortgages and the minimum equity were computed on the price, while their help text and the LTV use the lending value (the lower of price and market value). Fixed: they use the lending value, and the minimum equity adds what the price is above the market value.

### Missing metrics

- [x] **IRR and equity multiple over a holding period** — Include purchase costs, selling costs and the remaining debt at exit. This is the number comparable to the portfolio's return; use it as the saved ROI. Fixed: `computeRealEstateReturn`, shown in the Overview tab with the equity multiple and saved as the ROI.
- [ ] **Interest-rate stress test** — Break-even interest rate and cash flow at +1/+2%. Basel breaks even at 1.67% (already paying 1.7%); cash flow is −8.3k/yr at 2.7% and −16.5k/yr at 3.7%.
- [ ] **Debt service coverage ratio** — NOI ÷ mortgage payments. Basel is at 0.99: the rent doesn't cover the mortgage.
- [ ] **Cash-on-cash return** — Cash flow ÷ total cash invested (equity + purchase costs). Basel is at −0.07%.
- [x] **Appreciation sensitivity** — Show ROI/IRR across appreciation rates, or the share of the return that comes from appreciation. Fixed: the Overview tab shows the IRR with the value flat next to the IRR (Basel: 2.25% against 9.38%).
- [ ] **Net yield on total acquisition cost** — (rent − non-recoverable costs) ÷ (price + purchase costs).

### Code health

- [ ] **Remaining view-side math** — `RealEstateSimulatorView.vue` keeps the split helpers: the percent inverse in `updatePrincipal` and the split-total warning. Move them into `property.ts`.
