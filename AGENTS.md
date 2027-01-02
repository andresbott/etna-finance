# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Overview

Etna is an opinionated personal finance app (early stage, not production-ready) for tracking
expenses and investments. It is a Go backend serving a JSON API plus an embedded Vue 3 SPA.
It builds on top of the `go-bumbu` libraries (config, http, userauth, timeseries, closure-tree,
tempo). The module path is `github.com/andresbott/etna`.

## Commands

All targets are in the `Makefile` (`make help` lists them). Common ones:

| Task | Command |
| --- | --- |
| Run backend with the dev config `zarf/localdata/config.yaml` (data in `zarf/localdata/data`) | `make run` |
| Build UI + run backend | `make run-ui` |
| Frontend dev server | `cd webui && npm run dev` |
| Go tests | `make test` (`-race`, which needs a C compiler, and `-shuffle` with a fixed seed; writes `coverage.out`) |
| Frontend unit tests | `make ui-test` (`cd webui && npm test`; no type check) |
| Frontend lint, format and type checks | `make ui-lint`, `make ui-fmt-check`, `make ui-type-check` (they report only; fix with `npm run lint:fix` and `npm run format` in `webui/`) |
| Frontend tests with the coverage gate | `make ui-coverage` (the thresholds of `webui/vitest.config.ts`) |
| Frontend production build into `webui/dist` | `make ui-build` (`make package-ui` also copies it into `app/spa/files/ui`) |
| Go lint and format check | `make lint` (the pinned `golangci-lint`; `make fmt` fixes the format) |
| Shell script check | `make lint-sh` (the pinned `shellcheck`) |
| Check of the GitHub workflows | `make lint-actions` (the pinned `actionlint` and `zizmor`) |
| Typo check of docs and code | `make spell` (the pinned `typos`, with `_typos.toml`) |
| Secret scan of the working tree, or of the commits of a branch | `make secrets`, `make secrets-range BASE=<commit>` (the pinned `gitleaks`) |
| Tidy check of `go.mod` and `tools/go.mod` | `make tidy-check` |
| Check of the Go modules against `go.sum`, and of `vendor/` against `go mod vendor` | `make mod-verify`, `make vendor-check` |
| License check of the Go modules and the production npm packages | `make license-check` (the policy is `allowedLicenses.json`) |
| Coverage gate (70% per package and 75% in total, on `internal/` + `libs/`) | `make coverage` (reads the `coverage.out` of `make test`, so run that first) |
| Full verification suite | `make verify` (every gate of `VERIFY_TARGETS` in the `Makefile`) |
| Known vulnerabilities that the Go code reaches, per release platform | `make vuln` (the pinned `govulncheck`) |
| High and critical advisories of the production npm packages | `make ui-audit` (`npm audit`) |
| Fuzz the parsers of untrusted input | `make fuzz` (10 seconds per target, `FUZZTIME=5m` for more) |
| Download the pinned tools into `bin/` | `make tools` (optional: each target fetches the tool it needs) |
| Build the container image `etna-finance:dev`, or build it and check that it works | `make docker-build`, `make docker-test` (need Docker) |
| Seed sample data into a running instance | `make sampledata` |
| Publish a release | `make tag version=v1.2.3` (on a clean `main`) |

`make verify` runs every gate and names the failed ones at the end. To add a gate, write a make target and add it to
`VERIFY_TARGETS`. Never call a check tool from `PATH`: pin a release binary with a `*_VERSION` variable in the
`Makefile`, and a Go tool in `tools/go.mod` (`go -C tools get -tool <module>@<version>`).

The coverage thresholds live in `.testcoverage.yml` (Go) and `webui/vitest.config.ts` (web UI). Raise them as tests are
added; never lower them to get a green build.
After a change to `go.mod`, run `go mod tidy` and `go mod vendor`, and commit `vendor/` too: the release does not run them.
The `npmOverrides` of `allowedLicenses.json` give the license of an npm package whose metadata lacks it. A key names one
version, so check the license again when the package is updated. Never allow a new license without asking the user.
`webui/go.mod` is only a module boundary: it keeps the Go code of npm packages out of `./...`.

For a word that `make spell` flags wrongly, add an entry with a comment to `_typos.toml`. For a line that is no secret, add a
`gitleaks:allow` comment; make test keys at runtime. `.gitleaks.toml` holds the rules of both scans, and
`.gitleaks-worktree.toml` adds the gitignored paths that `make secrets` skips. All three checks leave out `vendor/`.
`make secrets-range` is not in `make verify`, because it needs a `BASE`. CI runs it on the commits of a pull request.

`.github/workflows/ci.yml` is the check of every pull request, shown as `ci / verify`. It runs `make verify`,
`make check-git-clean` and `make secrets-range`, so a new gate in `VERIFY_TARGETS` needs no workflow change. Run every
check of a workflow through a make target. Pin each action to a commit SHA, with its version in a comment
(`uses: actions/checkout@<sha> # v7.0.1`), and take the SHA from the repository of the action. The release uses no caches.

`make vuln` and `make ui-audit` are not in `make verify`, because their databases change over time;
`.github/workflows/vuln.yml` runs both daily. `make vuln` scans the Go of the `toolchain` line of `go.mod`: raise that
line to fix a finding in the standard library. Keep `VULN_PLATFORMS` in sync with `.goreleaser.yaml`.

`make tag` pushes the tag that starts `.github/workflows/release.yml`. It first checks the version (`vX.Y.Z` or `vX.Y.Z-pre`),
the branch and a clean tree, untracked files included. Then it runs `make verify`, `make vuln` and `make ui-audit`. A failed
check leaves all tags as they were. The tag points to the commit that was `HEAD` at the start. Do not edit or commit while it
runs, because the gates read the working tree. To retry a failed release, run it again with the same version: it deletes the
tag and pushes it again.

The release also pushes the container image `ghcr.io/andresbott/etna-finance` (`dockers_v2` in `.goreleaser.yaml`, files in
`zarf/docker/`). The image has its own GoReleaser build, `docker`, without cgo, because Alpine has no glibc: a dependency that
needs cgo breaks it. Keep `RUN` out of the last stage of the `Dockerfile`, so that the arm64 image needs no emulation.
`make docker-test` is not in `make verify`, because it needs Docker; `ci.yml` runs it on every pull request as `ci / docker`.
GitHub creates the package as private: after the first release, the owner makes it public once in the package settings.
A new config key with an unsafe default in a container needs a value in `zarf/docker/config.yaml`.

`make fuzz` is not in `make verify`, because fuzzing is random; `.github/workflows/fuzz.yml` runs it daily. `make test`
runs the seeds. Fuzzing writes a failing input to `testdata/fuzz/` of its package, and the workflow uploads it as an
artifact: commit it with its fix. A new parser of untrusted input needs a fuzz target; `make fuzz` finds it by its name,
`FuzzXxx`.

Run a single Go test: `go test ./internal/accounting -run TestName`.
Run a single frontend test: `cd webui && npx vitest run path/to/file.test.ts`.
The frontend `npm test` does not check types: run `make ui-type-check` too.

`.git-blame-ignore-revs` lists the commits that only change formatting. Add the full hash of a new one, as it is on main.

## Architecture

### Backend layering

The backend has a strict three-layer structure:

1. **`internal/*`** — domain logic and persistence ("stores"). Each domain package
   (`accounting`, `appsettings`, `marketdata`, `csvimport`, `toolsdata`, `papertrading`, `filestore`, `backup`,
   `taskrunner`)
   exposes a `Store` struct created with `NewStore(db, ...)`. Stores own their GORM models
   (`dbXxx` structs, unexported) and run `db.AutoMigrate(...)` plus inline data migrations in
   their constructor. Public domain types (e.g. `Account`) are mapped to/from `dbAccount`.
2. **`app/router/handlers/*`** — HTTP handlers grouped by domain (`finance`, `marketdata`,
   `stats`, `backup`, `tasks`, `csvimport`, `toolsdata`, `papertrading`). A `Handler` struct holds the stores it
   needs as fields; methods return `http.Handler`. Handlers decode JSON payloads, call store
   methods with `r.Context()`, and encode responses.
3. **`app/router`** — wiring. `main.go` defines `MainAppHandler` and `Cfg`; `api_v0.go` mounts
   all API routes under `/api/v0` behind auth middleware. `app/cmd/server.go` (`runServer`)
   constructs the DB, all stores, the task runner/scheduler, and the router.

`make lint` checks the imports with `depguard`: `internal/` and `libs/` never import `app/`, `libs/` never imports
`internal/`, and a module of `internal/` never imports another one. Tests follow the same rules. A module that needs
another one declares a small interface with its own types and errors, and `app/adapter` implements it (see `MarketData` in
`internal/accounting/marketdata.go`). Only `internal/backup` may import other modules, because it needs the data of all
of them: name each module it needs in `.golangci.yaml`. `internal/marketdata` has its own rule there, so that it can import
its subpackage `importer`. Another module that imports its own subpackage, or whose external tests (`package x_test`) import
the module itself, needs a rule like `module-marketdata` too, and its path excluded from the files of the rule `modules`.

`app/cmd` is the Cobra CLI entrypoint (`main.go` → `cmd.Execute()`). The single SQLite DB file is
`carbon.db`. The SPA is embedded via `go:embed` in `app/spa` and served from `files/ui`.

### Settings

The user changes the date format and the optional features (instruments, RSU, paper trading and each simulator) at runtime:
`internal/appsettings` stores them in one row, and `PATCH /api/v0/settings` changes them. Their config keys
(`initialSettingsKeys` in `app/cmd/config.go`) are only the values of the first start. All other settings stay in the config
file. `featureGate` in `app/router/api_v0.go` checks a feature for each request, so never read a feature at startup. The
store turns a feature on while the data or another feature needs it, and gives the reason in `State.Required`. A new feature
needs a field in the store, the handler, the backup (`internal/backup/settings.go`), the config keys and the UI.

### Auth

Etna has no login. `Auth.Method` is `none` (default: every request is the user `admin`) or `proxy`
(a trusted reverse proxy sends the user name in a header). The config loader in `app/cmd/config.go`
checks the section and refuses unsafe settings; under `none`, an empty `Server.BindIp` means
`127.0.0.1`. `app/router/auth.go` builds one guard for the whole `/api/v0` subrouter, so a new route
needs no auth code of its own. Read the user name with `headerauth.CtxGetRequestData(r)`
(`go-bumbu/userauth`); `GET /api/v0/me` returns it to the UI. All users share all data: never filter
data by user name.

In the UI, `userStore` loads the identity once, and `lib/authReload.ts` handles a 401. To develop with
`proxy`, start the backend with `ETNA_AUTH_METHOD=proxy` and
`ETNA_AUTH_PROXYHEADER_TRUSTEDPROXIES_0=127.0.0.1`, and Vite with `DEV_USER=alice npm run dev`.

### Stores pass `context.Context`

Store methods take `ctx` first and use `db.WithContext(ctx)`. Handlers pass `r.Context()`.
Categories use `go-bumbu/closure-tree` (a tenant-scoped tree). Market data (prices, FX, EPS) is
stored as time series via `go-bumbu/timeseries`, keyed by name prefixes (`price:`, `eps:`); see
`internal/marketdata`.

A store whose data belongs in a backup needs a `WithTx` method and a field in `backup.Stores`
(`internal/backup/stores.go`): the export reads all stores in one transaction, and the restore replaces
them in one. Set `AccountingMarketData` of `backup.Stores` to `adapter.MarketData`: it gives the accounting store the
market data of the same transaction.

### Paper trading

`internal/papertrading` stores scenarios of hypothetical trades, and nothing else: each request replays the trades with
the stored prices, splits and rates (`replay.go`, `results.go`). It gets them through its `MarketData` interface, which
`app/adapter` implements, and never touches real accounts. Quantities and prices are the ones of the trade date, before
later splits. The annualized return is the internal rate of return (`libs/irr`), unlike the one of the investment report.
When a price or a rate is missing, return a `Problem`, never an estimate: the UI shows a dash with the reason.
`webui/src/components/investment/` holds the result tables that the tool shares with the investment report.

### Tasks and scheduling

`app/tasks` defines `TaskDef`s (backup, financial import/backfill, FX import/backfill, EPS import,
plus dev-only debug tasks) run by `internal/taskrunner`. Dev-only tasks are hidden in production
via `DevOnlyTaskIDs`. External market data comes through `internal/marketdata/importer`: stock data from the
`massive` client, with rate limiting and worker pools, and exchange rates from the source of
`MarketDataImporters.FXProvider` (`frankfurter` by default, or `massive`), which `newFXClient` in `app/cmd` builds.
The tasks search the text of a fetch error for `401` and `429`, so an importer must keep URLs out of it, and any response
text that contains one of these codes.

### Frontend

Vue 3 + TypeScript + Vite, PrimeVue 4 + PrimeFlex, TanStack Query (vue-query), Pinia, ECharts
(`vue-echarts`), Zod for validation, `@tabler/icons-webfont` for icons. `@` aliases `webui/src`.
Layout structure under `webui/src`: `views/`, `components/`, `composables/`, `lib/api/`, `store/`
(Pinia), `types/` (shared DTOs), `utils/`.

## Conventions

These are enforced by Cursor rules (`.cursor/rules/`) and project docs (`docs/project/`):

- **API layer** (`webui/src/lib/api/**`): always use `apiClient` from `@/lib/api/client` (never raw
  axios). Exported API functions are **camelCase** (`getEntries`, `createEntry`). Shared DTOs live
  in `webui/src/types/`. Use `with404Null(apiCall)` from `@/lib/api/helpers` for optional resources
  that may 404.
- **Dates**: all user-visible dates must use `useDateFormat()` from `@/composables/useDateFormat`
  (`formatDate(date)` for display, `pickerDateFormat` for PrimeVue pickers). Never
  `toLocaleDateString()` or hardcoded formats.
- **Composables**: prefer `useQuery`/`useMutation` with a single query key; invalidate on mutation
  success via `invalidateAndRefetch` from `@/composables/queryUtils`.
- **PrimeVue 4 Tabs**: use the new `Tabs` > `TabList` > `Tab` + `TabPanels` > `TabPanel` API, not
  the old `TabView`. Import PrimeVue components locally in `<script setup>` (not globally).
- **Partial updates (backend)**: update payloads use pointer fields (`*bool`, `*string`) so the
  handler distinguishes "field not sent" (nil) from "set to zero value". Only non-nil fields are
  added to GORM's `Select()`. See `docs/project/patterns.md` for the full full-stack recipe for
  adding an account type/field.
- **Linting**: `golangci-lint` v2; `gocyclo`/`gocognit`/`nestif` thresholds are tightened (20/20/5).
  `gocognit` and `nestif` skip test files. Split a function that is over a limit, do not silence the linter.
  `nolint` directives require a specific linter and an explanation. The correctness, idiom, test and
  doc linters and the formatters (gofumpt, gci) check test files too. A Go lookup that can find nothing
  returns `(value, found, error)`, and work that must outlive its caller's context uses
  `context.WithoutCancel(ctx)` with a comment that says why. A package needs a doc comment, an exported
  name does not. Go names use initialisms (`BindIP`), and a renamed config field keeps its key with a tag
  (`config:"BindIp"`). A test helper takes `ctx` before `t`. The web UI uses the recommended sets of
  ESLint, typescript-eslint and eslint-plugin-vue in full (`webui/eslint.config.js`), and a warning
  fails `make ui-lint` too. An `eslint-disable` comment names its rule and gives a reason.
- **Node/npm toolchain**: the version is pinned in `.nvmrc` (`nvm use`) and enforced by `devEngines`
  in `webui/package.json`. Install with `make install-ui` (`npm ci`); run `npm install` only to add
  or update dependencies, and commit the lockfile it writes.

`docs/project/patterns.md` and `docs/project/decisions.md` document multi-step full-stack patterns
(adding account types/fields across store → handler → backup → frontend) and notable decisions
(e.g. the Tabler filled-icon `@font-face` approach). Read them before cross-cutting changes.

## Notes

- Per global user instructions: leave changes uncommitted (the user commits); use single-line
  commit messages with no Co-Authored-By line; run `git add` separately from `git commit`.
- `docs/superpowers/{plans,specs}/` contain dated design specs and implementation plans for
  features — useful context when working on a feature area.
