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

### Comparison chart

### ROI

- [ ] **Own-use IRR** — A home you live in shows no IRR ("—", saved as 0): without the rent it saves, its return would only count the costs. Count the rent saved (show the rent field for own use, as the rent you'd pay to live there); see the buy vs rent analysis under NEW.

### Missing metrics

### Code health
