COMMIT_SHA_SHORT ?= $(shell git rev-parse --short=12 HEAD)
PWD_DIR := ${CURDIR}

#==========================================================================================
#  Tool versions: the one place the pins of the release binaries live
#==========================================================================================
# `make tools` (or the first target that needs one) downloads them into TOOLS_BIN, with the version in the file name, and
# checks their sha256. Bump a version here and the next run fetches it.
GOLANGCI_LINT_VERSION := v2.13.2
GORELEASER_VERSION := v2.20.5
# shellcheck, typos and zizmor publish no checksums file, so the sha256 of each platform is pinned here. Update it with
# the version: hash a download of your own and compare it with the digest GitHub lists for the release asset
# (gh release view --repo koalaman/shellcheck <version> --json assets, or --repo crate-ci/typos or zizmorcore/zizmor).
SHELLCHECK_VERSION := v0.12.0
SHELLCHECK_SHA256_linux_amd64 := 11b3672390576d2dc9d7172d52d51a90f917100b07e0f840a1a96bcc6bc9294e
SHELLCHECK_SHA256_linux_arm64 := 67c620344c90f87fe229844d537bc45499c9e6bb93efeb136d0ccf05b6f51aed
SHELLCHECK_SHA256_darwin_amd64 := 5d7d970bb3b1f4bbc085bb832931732628969873df9e13678cd0204ab540fc65
SHELLCHECK_SHA256_darwin_arm64 := c014f7e5f766d68c9ce6f2cd322f8c2b7e531dc7ad7f008b30ec76b6d606a307
TYPOS_VERSION := v1.53.0
TYPOS_SHA256_linux_amd64 := e9f7ad767336661a22b4977e929bdb8fef3d3d1ddb630e0cace651058e762681
TYPOS_SHA256_linux_arm64 := 836dc050ba38f728ec8ed35ecb6d47d2959a8a6a9f22003c2dac0e08e605f7e6
TYPOS_SHA256_darwin_amd64 := 5324d78ad8e0ee0579e515fdfb473c5730b5c76ebbc3da99832f5c48bd08e3b2
TYPOS_SHA256_darwin_arm64 := a4877e9ec7062dcd4115a65184c31452dbdc59f06e42c81e13a2230710d92717
ZIZMOR_VERSION := v1.33.1
ZIZMOR_SHA256_linux_amd64 := 3e6a301c7a820a2501915f5a9de8c0486da82bdec7965f068477538a98743d43
ZIZMOR_SHA256_linux_arm64 := aa487c792a7cbbe86e4f8dccd3b66de33b3b51813c090aaa0842d7ea08a3fc35
ZIZMOR_SHA256_darwin_amd64 := 8b609d38243c6dd6ddd29bf93d02d886eb507383fe4735b1cde73e66e4de4f29
ZIZMOR_SHA256_darwin_arm64 := 68516d45723aac36e9c87c47d56e8418009fcb919c6ceb44514d85b9d0c1c011

# Where and for which platform `make tools` downloads. To fetch for another platform, set another TOOLS_BIN as well:
# make tools TOOLS_OS=darwin TOOLS_ARCH=arm64 TOOLS_BIN=/tmp/darwin-tools
TOOLS_BIN ?= $(CURDIR)/bin
TOOLS_OS ?= $(shell uname -s | tr '[:upper:]' '[:lower:]')
TOOLS_ARCH ?= $(shell uname -m | sed -e 's/^x86_64$$/amd64/' -e 's/^aarch64$$/arm64/')
SHA256 ?= $(shell command -v sha256sum >/dev/null 2>&1 && echo sha256sum || echo 'shasum -a 256')

GOLANGCI_LINT := $(TOOLS_BIN)/golangci-lint-$(GOLANGCI_LINT_VERSION)
GORELEASER := $(TOOLS_BIN)/goreleaser-$(GORELEASER_VERSION)
# goreleaser names its archives goreleaser_<Os>_<arch> with Darwin/Linux and x86_64.
GORELEASER_OS = $(patsubst darwin,Darwin,$(patsubst linux,Linux,$(TOOLS_OS)))
GORELEASER_ARCH = $(patsubst amd64,x86_64,$(TOOLS_ARCH))
SHELLCHECK := $(TOOLS_BIN)/shellcheck-$(SHELLCHECK_VERSION)
TYPOS := $(TOOLS_BIN)/typos-$(TYPOS_VERSION)
# shellcheck and typos name the architectures x86_64 and aarch64; typos names its archives after Rust targets.
UNAME_ARCH = $(patsubst arm64,aarch64,$(patsubst amd64,x86_64,$(TOOLS_ARCH)))
TYPOS_TARGET = $(UNAME_ARCH)-$(patsubst darwin,apple-darwin,$(patsubst linux,unknown-linux-musl,$(TOOLS_OS)))
ZIZMOR := $(TOOLS_BIN)/zizmor-$(ZIZMOR_VERSION)
# zizmor uses Rust targets too, with no version in the archive name, and publishes only glibc builds for linux.
ZIZMOR_TARGET = $(UNAME_ARCH)-$(patsubst darwin,apple-darwin,$(patsubst linux,unknown-linux-gnu,$(TOOLS_OS)))

# Go tools are pinned in tools/go.mod, a separate module, so the main go.mod gets no tool dependencies. This command
# builds the tool NAME if needed and prints the path of its binary: tool=$$($(GO_TOOL_PATH) NAME) || exit 1. Run that
# binary from the repo root. Do not use `go tool -modfile=tools/go.mod`: it fails next to the committed vendor/.
# Change the tools with `go -C tools get -tool <module>@<version>` and `go -C tools mod tidy`.
GO_TOOL_PATH := go -C tools tool -n

default: help

#==========================================================================================
##@ Testing
#==========================================================================================
# Cover profile written by `make test` and read by `make coverage`, so verify runs the tests once.
COVER_PROFILE ?= coverage.out
# Test order seed: a fixed seed makes every run use the same order, so an order-dependent test fails every time, not
# by chance. TEST_SHUFFLE=on picks a random seed (printed as -test.shuffle) to explore other orders locally.
TEST_SHUFFLE ?= 1

# -race needs cgo (CGO_ENABLED=1 and a C compiler); -covermode=atomic is the mode -race requires. go test writes a profile
# also when a test fails, so the profile gets its final name only after a passing run: make coverage never reads the
# profile of a failed or interrupted run.
.PHONY: test
test: ## run go tests with -race and -shuffle, writing the cover profile make coverage reads
	@rm -f $(COVER_PROFILE)
	@go test ./... -race -shuffle=$(TEST_SHUFFLE) -covermode=atomic -coverprofile=$(COVER_PROFILE).partial
	@mv $(COVER_PROFILE).partial $(COVER_PROFILE)

# The web UI gates. The npm tools (ESLint, Prettier, vue-tsc, Vitest) are pinned in webui/package-lock.json; the stamp
# installs them when needed.
.PHONY: ui-lint
ui-lint: webui/node_modules/.installed ## run ESLint on the web UI (webui/eslint.config.js); a warning fails it too
	@cd webui && npm run -s lint
	@echo "✅ eslint found no issues"

.PHONY: ui-fmt-check
ui-fmt-check: webui/node_modules/.installed ## check that Prettier formatted the web UI (make -C webui fmt fixes it)
	@cd webui && npm run -s format:check

.PHONY: ui-type-check
ui-type-check: webui/node_modules/.installed ## check the types of the web UI, tests included, with vue-tsc
	@cd webui && npm run -s type-check
	@echo "✅ vue-tsc found no type errors"

.PHONY: ui-test
ui-test: webui/node_modules/.installed ## run the web UI unit tests
	@cd webui && npm test

.PHONY: ui-coverage
ui-coverage: webui/node_modules/.installed ## run the web UI unit tests and gate on the thresholds of webui/vitest.config.ts
	@cd webui && npm run -s test:coverage

# golangci-lint (https://github.com/golangci/golangci-lint) is the pinned release binary of bin/, fetched on first use.
lint: $(GOLANGCI_LINT) ## run go linter
	@$(GOLANGCI_LINT) run

# The fix for the formatting issues of `make lint`: it rewrites the files with the formatters of .golangci.yaml. Not part
# of verify, which only checks.
.PHONY: fmt
fmt: $(GOLANGCI_LINT) ## format the Go code in place (gofumpt and gci, the formatters of .golangci.yaml)
	@$(GOLANGCI_LINT) fmt

# shellcheck (https://github.com/koalaman/shellcheck) is the pinned release binary of bin/, fetched on first use. It
# checks the shell scripts git tracks, except those of vendor/. The list is read first, so a failing git ls-files fails
# the target instead of checking nothing.
.PHONY: lint-sh
lint-sh: $(SHELLCHECK) ## run shellcheck on every committed shell script outside vendor/
	@list=$$(git -c core.quotePath=false ls-files -- '*.sh' ':!vendor/') || exit 1; \
	if [ -z "$$list" ]; then echo "❌ git lists no shell script"; exit 1; fi; \
	printf '%s\n' "$$list" | tr '\n' '\0' | xargs -0 $(SHELLCHECK)
	@echo "✅ shellcheck found no issues"

# The GitHub workflows of .github/workflows. actionlint (https://github.com/rhysd/actionlint), pinned in tools/go.mod,
# checks their syntax and expressions, and the shell of the run: blocks with the pinned shellcheck. -pyflakes= turns off
# the Python check, so nothing on PATH changes the result. zizmor (https://github.com/zizmorcore/zizmor), the pinned
# release binary of bin/, checks their security: actions pinned to a commit SHA, checkout credentials, permissions, caches
# in a release. --offline makes no GitHub API call, so the result depends on the files alone. Both run, then the target
# fails if either failed.
.PHONY: lint-actions
lint-actions: $(SHELLCHECK) $(ZIZMOR) ## check the GitHub workflows with actionlint and zizmor
	@actionlint=$$($(GO_TOOL_PATH) actionlint) || exit 1; \
	failed=; \
	"$$actionlint" -shellcheck=$(SHELLCHECK) -pyflakes= || { echo "❌ actionlint found issues"; failed=1; }; \
	$(ZIZMOR) --offline .github/workflows || { echo "❌ zizmor found issues"; failed=1; }; \
	if [ -n "$$failed" ]; then exit 1; fi; \
	echo "✅ actionlint and zizmor found no issues"

# typos (https://github.com/crate-ci/typos) is the pinned release binary of bin/, fetched on first use. It checks every
# file git does not ignore; _typos.toml holds the exclusions (vendor/ is one) and the allowed words. The brief format prints
# only the flagged word: the default prints its whole line, which can hold a secret.
.PHONY: spell
spell: $(TYPOS) ## check docs and code for typos (_typos.toml)
	@$(TYPOS) --format brief
	@echo "✅ typos found no typos"

# gitleaks (https://github.com/gitleaks/gitleaks) is pinned in tools/go.mod. --redact keeps a found secret out of the
# output, which a CI log would publish. This scan reads the files on disk, so it also catches a new file before it is
# committed. .gitleaks-worktree.toml skips gitignored paths.
.PHONY: secrets
secrets: ## scan the working tree, untracked files included, for secrets (.gitleaks-worktree.toml)
	@gitleaks=$$($(GO_TOOL_PATH) gitleaks) || exit 1; \
	"$$gitleaks" dir . --config=.gitleaks-worktree.toml --no-banner --redact --verbose
	@echo "✅ gitleaks found no secrets in the working tree"

# Scans each commit of BASE..HEAD, so it also finds a secret that one commit adds and a later one removes. --remerge-diff
# (git 2.36+) shows what a merge commit changed against the automatic merge, so a secret added in a conflict resolution is
# found too. It uses the strict .gitleaks.toml: a gitignored file that git add -f forced into a commit is scanned. A BASE
# that is not a local commit fails, since gitleaks would scan nothing. Not part of verify: it needs BASE and the history.
# ci.yml runs it on the commits of a pull request.
.PHONY: secrets-range
secrets-range: ## scan the commits BASE..HEAD for secrets (BASE=<commit>, .gitleaks.toml)
	@if [ -z "$(BASE)" ]; then echo "❌ BASE is not set: run make secrets-range BASE=<commit>"; exit 1; fi
	@git rev-parse --quiet --verify "$(BASE)^{commit}" >/dev/null || { echo "❌ BASE $(BASE) is not a local commit"; exit 1; }
	@gitleaks=$$($(GO_TOOL_PATH) gitleaks) || exit 1; \
	"$$gitleaks" git . --config=.gitleaks.toml --no-banner --redact --verbose --log-opts="--remerge-diff $(BASE)..HEAD"
	@echo "✅ gitleaks found no secrets in the commits $(BASE)..HEAD"

# go-test-coverage (https://github.com/vladopajic/go-test-coverage) is pinned in tools/go.mod. It reads the profile of
# `make test` (no test run of its own) and checks it against the thresholds and exclusions of COVERAGE_CONFIG.
COVERAGE_CONFIG ?= .testcoverage.yml
.PHONY: coverage
coverage: ## gate package and total coverage (.testcoverage.yml) on the cover profile of make test
	@if [ ! -f $(COVER_PROFILE) ]; then \
		echo "❌ $(COVER_PROFILE) not found: run make test first, it writes the profile when every test passes"; \
		exit 1; \
	fi
	@coverage=$$($(GO_TOOL_PATH) go-test-coverage) || exit 1; \
	"$$coverage" --config=$(COVERAGE_CONFIG) --profile=$(COVER_PROFILE)

benchmark: ## run go benchmarks
	@go test -run=^$$ -bench=. ./...

# go test -fuzz takes one package and one target per run, so this lists the targets per package (go test -list prints the
# names of a package, then its "ok" line), runs each one, then fails if any failed. The inputs that fuzzing explored stay
# in the Go build cache. A failing input goes to testdata/fuzz/ of its package, where make test runs it too, and the target
# names every new file there: commit it with its fix. Not part of verify: fuzzing is random. fuzz.yml runs it daily.
FUZZTIME ?= 10s
.PHONY: fuzz
fuzz: ## run every fuzz target for FUZZTIME (10s) each (random, so not in verify)
	@list=$$(go test -list '^Fuzz' ./...) || { printf '%s\n' "$$list"; exit 1; }; \
	set -- $$(printf '%s\n' "$$list" | awk '/^Fuzz/ { names[n++] = $$1; next } $$1 == "ok" { for (i = 0; i < n; i++) print $$2, names[i]; n = 0 }'); \
	if [ $$# -eq 0 ]; then echo "❌ no fuzz target found"; exit 1; fi; \
	failed=; \
	while [ $$# -gt 0 ]; do \
		echo "==================== fuzz $$2 in $$1 ===================="; \
		go test "$$1" -run='^$$' -fuzz="^$$2$$" -fuzztime=$(FUZZTIME) || failed="$$failed $$2"; \
		shift 2; \
	done; \
	new=$$(git ls-files --others --exclude-standard -- '*/testdata/fuzz/*'); \
	if [ -n "$$new" ]; then printf '⚠️  failing inputs that are not committed yet:\n%s\n' "$$new"; fi; \
	if [ -n "$$failed" ]; then echo "❌ fuzz failed:$$failed"; exit 1; fi; \
	echo "✅ fuzz found no failing input"

# go mod tidy -diff changes nothing: it prints the diff tidy would make and fails when there is one. tools/go.mod is a
# module of its own. Both are checked, then the target fails if either is not tidy.
.PHONY: tidy-check
tidy-check: ## check that go.mod and tools/go.mod, with their go.sum, are tidy
	@failed=; \
	go mod tidy -diff || { echo "❌ go.mod/go.sum are not tidy: run go mod tidy"; failed=1; }; \
	go -C tools mod tidy -diff || { echo "❌ tools/go.mod/go.sum are not tidy: run go -C tools mod tidy"; failed=1; }; \
	if [ -n "$$failed" ]; then exit 1; fi; \
	echo "✅ go.mod and tools/go.mod are tidy"

# go mod verify skips modules that are not in the module cache, so they are downloaded first. It does not look at
# vendor/: that is vendor-check.
.PHONY: mod-verify
mod-verify: ## check that the downloaded Go modules match go.sum
	@go mod download
	@go mod verify

# Builds and tests read vendor/, so an edited or stale file there ships. The fresh copy goes into a temp folder of its
# own, so the checkout stays as it is.
.PHONY: vendor-check
vendor-check: ## check that vendor/ equals the output of go mod vendor
	@tmp=$$(mktemp -d) || exit 1; \
	trap 'rm -rf "$${tmp:?}"' EXIT; \
	go mod vendor -o "$$tmp/vendor" || exit 1; \
	if ! diff -rq vendor "$$tmp/vendor"; then \
		echo "❌ vendor/ differs from the output of go mod vendor: run go mod vendor"; \
		exit 1; \
	fi; \
	echo "✅ vendor/ equals the output of go mod vendor"

# One policy for both ecosystems, allowedLicenses.json. go-licence-detector
# (https://github.com/elastic/go-licence-detector), pinned in tools/go.mod, checks the Go modules, indirect ones included.
# The module list is read first, so a failing go list fails the target: the detector passes on empty input.
# webui/scripts/license-check.mjs checks the production npm packages. Both run, then the target fails if either failed.
.PHONY: license-check
license-check: webui/node_modules/.installed ## check the licenses of the Go modules and the production npm packages
	@detector=$$($(GO_TOOL_PATH) go-licence-detector) || exit 1; \
	modules=$$(go list -m -mod=readonly -json all) || exit 1; \
	failed=; \
	printf '%s\n' "$$modules" | "$$detector" -includeIndirect -rules allowedLicenses.json -overrides overrideLicenses.json \
		|| { echo "❌ a Go module has a license that allowedLicenses.json does not allow"; failed=1; }; \
	(cd webui && npm run -s license-check) || failed=1; \
	if [ -n "$$failed" ]; then exit 1; fi; \
	echo "✅ every Go module and production npm package has an allowed license"

# The platforms the release ships, which make vuln scans one by one, as GOOS/GOARCH/CGO_ENABLED. Keep them in sync with
# the goos/goarch of .goreleaser.yaml. The release builds with CGO_ENABLED=1 (release.yml), so linux/amd64 is scanned
# like that, which covers the files that need cgo; it needs a C compiler. The others would need a cross compiler and are
# scanned with 0.
VULN_PLATFORMS := linux/amd64/1 linux/arm64/0 windows/amd64/0 windows/arm64/0

# govulncheck (https://go.dev/doc/security/vuln) is pinned in tools/go.mod. It fails only on a vulnerability that the
# code can reach, in a module or in the standard library of the Go it finds on PATH. That must be the Go that CI and the
# release build with, so the Go of the toolchain line of go.mod goes first on PATH, also when a newer Go is installed
# (the go command downloads it when needed). Every platform is scanned, then the target names the ones that failed. Not
# part of verify: the database changes over time, so the same commit can pass today and fail tomorrow. vuln.yml runs it
# daily.
.PHONY: vuln
vuln: ## find known vulnerabilities that the Go code reaches, per release platform (not in verify)
	@toolchain=$$(awk '$$1 == "toolchain" { print $$2 }' go.mod); \
	if [ -z "$$toolchain" ]; then echo "❌ go.mod has no toolchain line"; exit 1; fi; \
	goroot=$$(GOTOOLCHAIN=$$toolchain go env GOROOT) || exit 1; \
	govulncheck=$$($(GO_TOOL_PATH) govulncheck) || exit 1; \
	failed=; \
	for platform in $(VULN_PLATFORMS); do \
		cgo=$${platform##*/}; target=$${platform%/*}; \
		echo "==================== govulncheck $$target, CGO_ENABLED=$$cgo, $$toolchain ===================="; \
		PATH="$$goroot/bin:$$PATH" GOROOT="$$goroot" GOTOOLCHAIN=local \
			GOOS=$${target%/*} GOARCH=$${target#*/} CGO_ENABLED=$$cgo \
			"$$govulncheck" -show version ./... || failed="$$failed $$target"; \
	done; \
	if [ -n "$$failed" ]; then \
		echo "❌ govulncheck found reachable vulnerabilities, or could not scan, on:$$failed"; \
		exit 1; \
	fi; \
	echo "✅ govulncheck found no reachable vulnerabilities"

# npm audit of the packages the release ships (--omit=dev), as the lockfile pins them. Not part of verify, like make vuln.
.PHONY: ui-audit
ui-audit: ## find high and critical advisories in the production npm packages (not in verify)
	@cd webui && npm audit --omit=dev --audit-level=high
	@echo "✅ npm audit found no high or critical advisories"

# The gates of `make verify`. To add a gate, write a target that exits non-zero on failure and add its name here.
# coverage reads the cover profile of test, so it comes after it. ui-coverage runs the web UI tests itself, so there is no
# ui-test.
VERIFY_TARGETS := tidy-check mod-verify vendor-check test license-check lint lint-sh lint-actions spell secrets coverage ui-lint ui-fmt-check ui-type-check ui-coverage ui-build

# run-gates: run every make target of the list 1 in order, then fail if any failed, so one run reports every failure.
# 2 names the run in the result line. The + runs the loop under make -n too, so make -n lists the commands of every gate.
define run-gates
@+failed=; \
for target in $(1); do \
	echo "==================== make $$target ===================="; \
	$(MAKE) --no-print-directory $$target || failed="$$failed $$target"; \
done; \
if [ -n "$$failed" ]; then \
	echo "❌ $(2) failed:$$failed"; \
	exit 1; \
fi; \
echo "✅ $(2) passed"
endef

.PHONY: verify
verify: ## run every gate of VERIFY_TARGETS, then fail and name the ones that failed
	$(call run-gates,$(VERIFY_TARGETS),verify)

coverage-report: ## generate a coverage report
	go test -covermode=count -coverpkg=./... -coverprofile coverage.cover.out  ./...
	@go tool cover -func=coverage.cover.out | tee coverage_internal.report
	go tool cover -html coverage.cover.out -o cover.html
	open cover.html

#==========================================================================================
##@ Running
#==========================================================================================
run: ## start the GO service with the dev config (zarf/localdata/config.yaml)
	@go run main.go start -c zarf/localdata/config.yaml

run-ui: package-ui run## build the UI and start the GO service

sampledata: ## create sample data on a running instance
	@go run zarf/sampleData/*.go

#==========================================================================================
##@ Building
#==========================================================================================
package-ui: ui-build ## build the web and copy into Go package
	rm -rf ./app/spa/files/ui*
	mkdir -p ./app/spa/files/ui
	cp -r ./webui/dist/* ./app/spa/files/ui/
	touch ./app/spa/files/ui/.gitkeep

# Writes only webui/dist (gitignored); package-ui copies that into app/spa/files/ui.
.PHONY: ui-build
ui-build: webui/node_modules/.installed ## build the web UI into webui/dist, without touching the embedded UI
	@cd webui && npm run build

install-ui: webui/node_modules/.installed ## install webui dependencies from the lockfile (npm ci)

# npm ci never rewrites package-lock.json; the stamp re-runs it only when package.json or the lockfile change.
webui/node_modules/.installed: webui/package.json webui/package-lock.json
	@cd webui && npm ci
	@touch $@

build: package-ui $(GORELEASER) ## use goreleaser to build to current OS/Arch
	@$(GORELEASER) build --snapshot --clean --single-target

#==========================================================================================
##@ Tools
#==========================================================================================
# fetch-release: download a release archive, check its sha256, and install one binary from it. Arguments: 1 release
# download URL, 2 archive name, 3 the expected sha256, as the name of the release's checksums file ("<sha256>  <file>"
# lines) or as sha256:<hex> for a release that has none, 4 path of the binary in the archive, 5 target file. The binary is
# copied next to the target and renamed onto it, so an interrupted run never leaves a half-written tool behind.
define fetch-release
@case "$(TOOLS_OS)/$(TOOLS_ARCH)" in \
	linux/amd64|linux/arm64|darwin/amd64|darwin/arm64) ;; \
	*) echo "❌ no pinned $(notdir $(5)) for $(TOOLS_OS)/$(TOOLS_ARCH): only linux and darwin on amd64 and arm64"; exit 1 ;; \
esac; \
tmp=$$(mktemp -d) && trap 'rm -rf "$$tmp"' EXIT && \
echo "downloading $(1)/$(2)" && \
curl -fsSL --retry 3 -o "$$tmp/$(2)" "$(1)/$(2)" && \
case "$(3)" in \
	sha256:*) want="$(3)"; want="$${want#sha256:}" ;; \
	*) curl -fsSL --retry 3 -o "$$tmp/checksums" "$(1)/$(3)" && \
		want=$$(awk -v f="$(2)" '$$2 == f || $$2 == "*" f { print $$1 }' "$$tmp/checksums") ;; \
esac && \
got=$$($(SHA256) "$$tmp/$(2)" | awk '{ print $$1 }') && \
if [ -z "$$want" ] || [ "$$want" != "$$got" ]; then \
	echo "❌ checksum mismatch for $(2): want '$$want', got '$$got'"; \
	exit 1; \
fi && \
tar -xf "$$tmp/$(2)" -C "$$tmp" "$(4)" && \
chmod +x "$$tmp/$(4)" && \
mkdir -p "$(dir $(5))" && \
cp "$$tmp/$(4)" "$(5).partial" && \
mv -f "$(5).partial" "$(5)" && \
echo "✅ $(5)"
endef

$(GOLANGCI_LINT):
	$(call fetch-release,https://github.com/golangci/golangci-lint/releases/download/$(GOLANGCI_LINT_VERSION),golangci-lint-$(GOLANGCI_LINT_VERSION:v%=%)-$(TOOLS_OS)-$(TOOLS_ARCH).tar.gz,golangci-lint-$(GOLANGCI_LINT_VERSION:v%=%)-checksums.txt,golangci-lint-$(GOLANGCI_LINT_VERSION:v%=%)-$(TOOLS_OS)-$(TOOLS_ARCH)/golangci-lint,$@)

$(GORELEASER):
	$(call fetch-release,https://github.com/goreleaser/goreleaser/releases/download/$(GORELEASER_VERSION),goreleaser_$(GORELEASER_OS)_$(GORELEASER_ARCH).tar.gz,checksums.txt,goreleaser,$@)

$(SHELLCHECK):
	$(call fetch-release,https://github.com/koalaman/shellcheck/releases/download/$(SHELLCHECK_VERSION),shellcheck-$(SHELLCHECK_VERSION).$(TOOLS_OS).$(UNAME_ARCH).tar.gz,sha256:$(SHELLCHECK_SHA256_$(TOOLS_OS)_$(TOOLS_ARCH)),shellcheck-$(SHELLCHECK_VERSION)/shellcheck,$@)

$(TYPOS):
	$(call fetch-release,https://github.com/crate-ci/typos/releases/download/$(TYPOS_VERSION),typos-$(TYPOS_VERSION)-$(TYPOS_TARGET).tar.gz,sha256:$(TYPOS_SHA256_$(TOOLS_OS)_$(TOOLS_ARCH)),./typos,$@)

$(ZIZMOR):
	$(call fetch-release,https://github.com/zizmorcore/zizmor/releases/download/$(ZIZMOR_VERSION),zizmor-$(ZIZMOR_TARGET).tar.gz,sha256:$(ZIZMOR_SHA256_$(TOOLS_OS)_$(TOOLS_ARCH)),zizmor,$@)

.PHONY: tools
tools: $(GOLANGCI_LINT) $(GORELEASER) $(SHELLCHECK) $(TYPOS) $(ZIZMOR) ## download the pinned tools into bin/ (and the Go tools of tools/go.mod)
	@go -C tools mod download

# Prints a make variable, so release.yml finds the pinned goreleaser: make -s print-GORELEASER. An unknown name fails.
print-%:
	@if [ "$(origin $*)" = undefined ]; then echo "❌ make variable $* is not defined" >&2; exit 1; fi
	@printf '%s\n' '$($*)'

#==========================================================================================
##@ Docker
#==========================================================================================
docker-base: ## build the base docker image used to build the project
	@docker build ./ -t bumbu-todo-builder:latest -f zarf/Docker/base.Dockerfile

docker-test: docker-base ## run tests in docker
	@docker build ./ -f zarf/Docker/test.Dockerfile

docker-build: docker-base ## build a snapshot release within docker
	@docker build ./ -t bumbu-todo-build:${COMMIT_SHA_SHORT} -f zarf/Docker/build.Dockerfile
	@./zarf/Docker/dockerCP.sh bumbu-todo-build:${COMMIT_SHA_SHORT} /project/dist/ ${PWD_DIR}


#==========================================================================================
##@ Release
#==========================================================================================

#check_env: # check for needed envs
#ifndef GITHUB_TOKEN
#	$(error GITHUB_TOKEN is undefined, create one with repo permissions here: https://github.com/settings/tokens/new?scopes=repo,write:packages)
#endif
#	@[ "${version}" ] || ( echo ">> version is not set, usage: make release version=\"v1.2.3\" "; exit 1 )
#
#release: clean check_env check-branch check-git-clean docker-test ## release a new version
#	@git diff --quiet || ( echo 'git is in dirty state' ; exit 1 )
#	@[ "${version}" ] || ( echo ">> version is not set, usage: make release version=\"v1.2.3\" "; exit 1 )
#	@git tag -d $(version) || true
#	@git tag -a $(version) -m "Release version: $(version)"
#	@git push --delete origin $(version) || true
#	@git push origin $(version) || true
#	@GITHUB_TOKEN=${GITHUB_TOKEN} docker build -t etna-finance:${COMMIT_SHA_SHORT} --secret id=GITHUB_TOKEN ./ -f zarf/Docker/release.Dockerfile
#	@ echo "using goreleaser config in zarf/.goreleaser-all.yaml"
#	@./zarf/Docker/dockerCP.sh bumbu-todo-release:${COMMIT_SHA_SHORT} /project/dist/ ${PWD_DIR}

.PHONY: check-branch
check-branch:
	@current_branch=$$(git symbolic-ref --short HEAD) && \
	if [ "$$current_branch" != "main" ]; then \
		echo "Error: You are on branch '$$current_branch'. Please switch to 'main'."; \
		exit 1; \
	fi

.PHONY: check-git-clean
check-git-clean: # check that git has no staged, unstaged or untracked change
	@dirty=$$(git status --porcelain --untracked-files=normal) || exit 1; \
	if [ -n "$$dirty" ]; then \
		echo "❌ the git tree is not clean:"; \
		printf '%s\n' "$$dirty"; \
		exit 1; \
	fi; \
	echo "✅ the git tree is clean"

# Publishes a release: the pushed tag starts release.yml. The checks run one after the other, the cheap ones first, and the
# first that fails stops the target before any tag is deleted or created. They are recipe lines, not prerequisites, which
# make -j would run in parallel. TAG_SHA is HEAD when make starts, and the tag points at it, so a commit made during the
# run is never tagged. An existing tag is deleted and pushed again, to retry a failed release. The deletes may fail, since
# there may be no such tag. The final push may not: the remote tag can already be gone by then.
# version comes from the user, so the recipe reads it from the environment ("$$version") and never puts it into the shell
# text. $(value) keeps make from expanding a $(...) in it.
.PHONY: tag
tag: export override version := $(value version)
tag: TAG_SHA := $(shell git rev-parse --verify HEAD 2>/dev/null)
tag: ## verify HEAD (verify, vuln, ui-audit), then create and push the tag that publishes a release (version=v1.2.3)
	@[ -n "$$version" ] || { echo "❌ version is not set, usage: make tag version=v1.2.3"; exit 1; }
	@{ printf '%s\n' "$$version" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$$' && \
		git check-ref-format "refs/tags/$$version"; } || \
		{ printf '❌ version "%s" must look like v1.2.3 or v1.2.3-rc.1\n' "$$version"; exit 1; }
	@[ -n "$(TAG_SHA)" ] || { echo "❌ could not read the HEAD commit"; exit 1; }
	@$(MAKE) --no-print-directory check-branch
	@$(MAKE) --no-print-directory check-git-clean
	@$(MAKE) --no-print-directory verify
	@$(MAKE) --no-print-directory vuln
	@$(MAKE) --no-print-directory ui-audit
	@git tag -d "$$version" || true
	@git tag -a "$$version" $(TAG_SHA) -m "Release version: $$version"
	@git push --delete origin "refs/tags/$$version" || true
	@git push origin "refs/tags/$$version"


clean: ## clean build env
	@rm -rf dist


#==========================================================================================
#  Help
#==========================================================================================
.PHONY: help
help: # Display this help.
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make \033[36m<target>\033[0m\n"} /^[a-zA-Z_0-9-]+:.*?##/ { printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2 } /^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) } ' $(MAKEFILE_LIST)
