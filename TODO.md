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

- [x] **Buy vs Rent never saves** — The auto-save PUT (`handleAutoSave` in `BuyVsRentSimulatorView.vue`) omits `name`, so the backend answers 400 "name cannot be empty" and no edit persists. Every page load also logs two console errors.
- [x] **Splits stay unbalanced after removing a mortgage** — `removeMortgage` (both simulator views) rebalances the splits only when one mortgage is left. Adding then removing a 3rd mortgage leaves 33% / 33%, and the page warns "Split total: 66%". Fixed: the split rules moved to `splitsAfterAdd` / `splitsAfterRemove` / `splitsAfterChange` in `property.ts`. Removing scales the others back to 100% in proportion; adding takes the new share from the others in proportion, so add then remove restores the splits. The last mortgage can no longer be removed.
- [x] **Cleared Term on an amortizing mortgage gives negative interest** — With the Term field cleared, the interest/principal ratio shows −100% and the total interest goes negative: `calcMonthlyPayment` returns 0, so `calcTotalInterest` returns 0 − principal. Fixed: `calcTotalInterest` never goes below 0, so a cleared Term shows 0 interest and 0%. This also stops a 0% rate from showing −0.0% through rounding.
- [ ] exiting simulation with unstaged changes should warn

### Comparison chart

- [ ] **Comparison chart compounds yield on initial equity** — `computeCumulativeGrowth` (`FinancialSimulatorView.vue`) compounds `computeRealEstateAnnualYield`, but each year's yield is that year's gain ÷ the *initial* equity, so compounding assumes every year's gain is reinvested at the original leverage. Over 20 years Basel shows 30.7× equity vs 6.3× actual (value − debt + cumulative cash flow); Casa sarah 55k shows 298× vs 5.5×. Plot the real equity path instead (appreciation there is also linear: market value × g every year).
- [ ] **ROI column mixes definitions** — Real estate saves the year-1 Total Levered Yield (pre-tax, without purchase costs); the portfolio simulator saves an after-fee, after-tax annual growth rate (`computePortfolioExpectedReturn`). Both sit in the same "ROI" column but aren't comparable. The stored value is only refreshed on Save, so it also goes stale after formula changes.
- [x] **Maintenance base differs between page and chart** — The view computes maintenance as % of market value (`maintenanceCost`), the library (`deriveMaintenanceCost`, used by the comparison chart) as % of purchase price. They diverge in detailed-costs mode whenever market value ≠ price. Fixed: the library now uses market value too.
- [x] **Dead projection code** — `computeRealEstateProjection`, `computeRealEstateNetWorth20Y`, `computeRealEstateExpectedReturn` and `computeNetWorth20Y` in `projection.ts` are never called. Delete them, or fix them and use them for the comparison chart: the projection treats interest-only debt as paid off once a schedule shorter than 20 years ends, and ignores purchase costs at year 0. Done: deleted, along with `computeBuyVsRentNetWorth20Y` and `computePortfolioNetWorth20Y`, which only fed `computeNetWorth20Y`.

### ROI

- [ ] **Headline ROI is a year-1 snapshot driven by appreciation** — 88% of Basel's 18.28% comes from the 4% appreciation input; at 0% appreciation it's 2.3%. The 20-year IRR (incl. purchase costs and a 3% selling cost) is 9.0%. Replace the saved ROI with an IRR (see Missing metrics).
- [ ] **Purchase costs excluded from all yields** — "Total Invested (Equity + Costs)" is shown, but every yield divides by equity only. With costs included, Basel drops from 18.3% to 17.0% and Casa sarah 55k (8% transfer tax) from 29.3% to 19.4%.
- [ ] **ROI ignores market value below purchase price** — Casa sarah 55k was bought at 55k but is worth 35k: an instant −20k (2.2× the equity) that no yield reflects; ROI still shows 29.3%.

### Inconsistent calculations

- [x] **Gross Annual Return label vs formula** — Help and print text say "Annual Rent / Purchase Price", the code divides by market value. Casa sarah 55k shows 12.0%; on the price paid it's 7.6%. Pick one base and align label and code. Fixed: kept market value, corrected the help and print text.
- [ ] **Unfunded mortgage gap silently ignored** — Mortgage principal = (price − equity) × split %. If the splits don't add up to 100% (or there is no mortgage), the gap isn't financed by anything and the yields go up. The split warning only shows with 2+ mortgages; with a single mortgage the split field is hidden, so a bad split can't be fixed. The legacy migration in `legacySplitPct` (called by `normalizeRealEstateParams` in `realEstate.ts`; principal → splitPct) also ignores additional equity.
- [ ] **Owner-occupier and investor views mixed** — In detailed mode, vacancy and management fees (rental-only) count as the owner's dead money in Rent Equivalent (218/mo for Basel) and as housing cost in Affordability, while rent income is ignored in Affordability. Consider an owner-occupied / rental toggle that selects the relevant metrics.
- [ ] **Breakeven rent formula in detailed mode** — Vacancy and management are taken as % of the current rent instead of the breakeven rent. Correct: `(fixed costs + mortgage payments) / (12 × (1 − vacancy% − management%))`.
- [ ] **Buy vs Rent charges landlord fees to the buyer** — In detailed-costs mode, vacancy and management are taken as % of the rent the buyer pays today (`computeBuyVsRentSummary`), but someone who buys to live in the home pays neither. Drop them from Buy vs Rent, or pass 0 as their base.
- [x] **Interest-only payment ignores a cleared term** — `calcMonthlyPayment` (`property.ts`) returns 0 when `termYears <= 0`, even for an interest-only mortgage, where the term doesn't matter. With the Term field cleared, "Mortgage payments" and the cash flow show no interest, while the schedule-based ROI subtracts it. Check the term only when amortizing. Fixed: the term is now checked only for amortizing mortgages. This also fixes Buy vs Rent, whose payments and projection left out the interest in the same case.

### Modeling assumptions

- [ ] **Affordability ratio uses the actual rate against the bank's 33% threshold** — Swiss banks compute affordability with an imputed ~5% rate + amortization of the part above 2/3 within 15 years + ~1% of the value for upkeep. Basel shows 16.7% on the page vs 30.8% with the bank method. Show the bank-style ratio next to the actual-cost one.
- [ ] **Rent Equivalent excludes the opportunity cost of equity** — Basel shows 2,186/mo vs a 2,729 market rent. Without the rental-only fees and with 4% on the 309,700 cash invested, owning costs ~3,000/mo before appreciation. Add the opportunity cost with a configurable rate.
- [ ] **Rent and costs flat while value grows** — Over long horizons the gross yield on value shrinks unrealistically. Add rent growth and cost inflation inputs.
- [ ] **Amortization type** — Always modeled as an annuity; Swiss direct amortization is usually a fixed yearly amount (Basel 2nd tranche, year-1 principal: 6,789 annuity vs 7,667 linear). Add a per-mortgage option (the Spanish cases do use annuities).
- [ ] **Taxes** — "Simplified Taxable Income" (20% of gross rent) doesn't use the interest and maintenance entered, and taxes never reach cash flow or ROI. Model after-tax cash flow (rental income tax net of interest and maintenance at the marginal rate; property gains tax on sale).

### Swiss rules

- [x] **Swiss reference card ignores the actual financing** — `swissFirstMortgage` / `swissSecondMortgage` always assume 80% loan-to-value on the purchase price. Basel (75% LTV) shows a 153,333 second mortgage when only 95,833 sits above 2/3; Piso Ungolaing (58% LTV) still shows 167,333. Compute from the actual mortgage and the lending value = min(price, valuation). Won't fix.
- [x] **Wrong help text for the second mortgage** — "1/3 of the financed portion" is wrong: the second mortgage is the part between 2/3 and 80% of the lending value. Fixed: the help defines the 2nd mortgage as the part of the loan above 2/3, and says the card shows the limits at the minimum 20% down payment (a bigger down payment shrinks the 2nd mortgage); the labels now read "Maximum".
- [x] **Swiss rule checks** — Flag: hard equity < 10% of the price (cash, not pension funds); amortizing portion smaller than the part above 2/3, or amortization term > 15 years / past retirement; investment properties: 25% equity and amortization to 2/3 within 10 years (2020 SBA rules — verify against the 2025 changes).

### Missing metrics

- [ ] **IRR and equity multiple over a holding period** — Include purchase costs, selling costs and the remaining debt at exit. This is the number comparable to the portfolio's return; use it as the saved ROI.
- [ ] **Interest-rate stress test** — Break-even interest rate and cash flow at +1/+2%. Basel breaks even at 1.67% (already paying 1.7%); cash flow is −8.3k/yr at 2.7% and −16.5k/yr at 3.7%.
- [ ] **Debt service coverage ratio** — NOI ÷ mortgage payments. Basel is at 0.99: the rent doesn't cover the mortgage.
- [ ] **Cash-on-cash return** — Cash flow ÷ total cash invested (equity + purchase costs). Basel is at −0.07%.
- [x] **Loan-to-value against the lending value** — Mortgage ÷ min(price, valuation), and base Equity Contribution on the lending value. Casa sarah 55k's loan is 131% of the market value while the page shows 16% equity. Done: LTV replaces Equity Contribution on the page and in the print view.
- [ ] **Appreciation sensitivity** — Show ROI/IRR across appreciation rates, or the share of the return that comes from appreciation.
- [ ] **Net yield on total acquisition cost** — (rent − non-recoverable costs) ÷ (price + purchase costs).

### Code health

- [x] **Single source of truth for derived values** — The view re-implements derivations (equity, costs, maintenance, principals) instead of calling `realEstate.ts`; that's how the maintenance base drifted. Move them into the library. Done: the page reads every value from `computeRealEstateSnapshot`, and `normalizeRealEstateParams` holds the defaults and old-case conversion for the page, the comparison chart and Buy vs Rent's import.
- [x] **Unit tests for `realEstate.ts`** — None exist (bonds and portfolio have tests). Done: `realEstate.test.ts` pins every page value, the chart yields and how old cases load; `property.test.ts` covers the shared math.
- [ ] **Remaining view-side math** — Buy vs Rent still derives `crossoverYear`, the final difference and the tooltip difference in `BuyVsRentSimulatorView.vue`. Both simulator views keep the split helpers: the percent inverse in `updatePrincipal` and the split-total warning. Move them into `buyVsRent.ts` / `property.ts`.
