GO ?= go
BUN ?= bun
FORMULA_DIR ?= ../formula
LABEL_DIR ?= ../label
TRANSLATIONS_DIR ?= ../translations
AGENTS_DIR ?= ../agents

# modernc.org's translation of SQLite and its C runtime run without the race detector, about ten times faster.
# The driver around them stays instrumented; race-proof shows that races in our code are still found.
RACE_FLAGS = -gcflags=modernc.org/sqlite/lib=-race=false -gcflags=modernc.org/libc/...=-race=false -gcflags=modernc.org/memory=-race=false
SHARD ?= 1
SHARDS ?= 5

.PHONY: clean-web release check check-fast go-check ts-check lint vet test cross build fmt fuzz vuln holes-npm holes-image work formula it-podman it-backup it-apps it-shelf it-phone \
	install fmt-check ts-lint typecheck ts-test vendor-check label translations agents gen gen-check web it network \
	go-licences web-licences licence-check e2e load test-shard test-app test-slow test-full race-proof files-check strings-check

# The panel's build fills folders that Go embeds, so only what comes after it runs side by side.
check: clean-web gen-check licence-check vendor-check formula
	$(MAKE) -j4 test lint vet cross build ts-check

files-check: clean-web gen-check ts-check licence-check vendor-check formula

go-check: lint vet test cross build

ts-check: fmt-check ts-lint typecheck ts-test strings-check

check-fast:
	GOFLAGS="$(GOFLAGS) $(RACE_FLAGS)" bash scripts/check-fast.sh

lint:
	golangci-lint run ./...
	GOOS=linux golangci-lint run ./...
	golangci-lint fmt --diff ./...

vet:
	$(GO) vet ./...
	$(GO) vet -tags it,network,load ./...

test: node_modules race-proof
	$(GO) test -race $(RACE_FLAGS) -timeout 20m ./...

# CI runs these beside the shards: with them internal/backup takes ten minutes on a small runner.
TEST_SLOW = ^(TestAServerThatStopsAnywhereGoesOn|TestAnEngineThatStopsAtAnyCallGoesOn|TestAFullAccountAndALimit|TestALimitThatDoesNotPassIsTold)$$

test-shard: node_modules
	packages="$$($(BUN) scripts/test-shards.ts $(SHARD) $(SHARDS))" && $(GO) test -race $(RACE_FLAGS) -timeout 10m -skip '$(TEST_SLOW)' $$packages

# internal/app alone is longer than a job of CI may be, so its tests run in parts beside the shards.
test-app: node_modules
	GO="$(GO)" bash scripts/test-app.sh $(PART) $(PARTS) -race $(RACE_FLAGS)

test-slow:
	$(GO) test -race $(RACE_FLAGS) -timeout 10m -run '$(TEST_SLOW)' ./internal/backup

test-full: node_modules
	GO="$(GO)" bash scripts/race-proof.sh
	$(GO) test -race -count=1 -timeout 45m ./...

race-proof:
	GO="$(GO)" bash scripts/race-proof.sh $(RACE_FLAGS)

cross:
	GOOS=linux GOARCH=amd64 $(GO) vet ./...
	GOOS=linux GOARCH=arm64 $(GO) vet ./...

build:
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/ ./cmd/...

clean-web:
	find internal/webui/static internal/cards/static -mindepth 1 ! -name .gitignore ! -name .keep -exec rm -rf {} +

web: node_modules
	$(BUN) run --cwd web build

release: web build

fmt: node_modules
	golangci-lint fmt ./...
	$(BUN) run fmt

fuzz:
	bash scripts/fuzz.sh all $(or $(SECONDS_PER_TARGET),60)

vuln:
	$(GO) mod verify
	govulncheck ./...

holes-npm:
	osv-scanner scan source --lockfile bun.lock

holes-image:
	osv-scanner scan image $(or $(IMAGE),ghcr.io/popcan-app/popcan:main)

go-licences:
	$(BUN) scripts/go-licences.ts write

web-licences: web
	$(BUN) scripts/web-licences.ts write
	$(MAKE) clean-web

licence-check: node_modules
	$(BUN) run --cwd web pages
	$(BUN) scripts/go-licences.ts check
	$(BUN) scripts/web-licences.ts check
	$(MAKE) clean-web

it:
	$(GO) test -tags it -race -count=1 -timeout 45m ./...

it-podman:
	GO="$(GO)" bash scripts/it-podman.sh

it-backup:
	GO="$(GO)" bash scripts/it-backup.sh

it-apps:
	GO="$(GO)" bash scripts/it-apps.sh '^TestITServerApps' '^TestITServerApps(Put|Copy|Move|HaveFiles|Update|Share)'
	GO="$(GO)" bash scripts/it-apps.sh '^TestITServerApps(Put|Copy|Move|HaveFiles|Update|Share)'

it-shelf:
	GO="$(GO)" bash scripts/it-shelf.sh

it-phone:
	GO="$(GO)" bash scripts/it-phone.sh

network:
	$(GO) test -tags network -run '^TestTheReal' -count=1 -timeout 15m ./...

e2e:
	$(GO) test -tags e2e -count=1 -v -timeout 30m ./internal/e2e

load:
	$(GO) test -tags load -count=1 -v -timeout 30m ./internal/e2e
	$(GO) test -tags load -count=1 -v -run '^TestThePictureOnALine$$' ./internal/api/devicesapi
	$(GO) test -tags load -count=1 -v -run '^TestTheGateUnderLoad$$' ./internal/objects/gate
	$(GO) test -tags load -run '^$$' -bench . -benchtime 3x -cpu 2 ./internal/wgnet ./internal/machines/link

work:
	test -f go.work || $(GO) work init . $(SIBLINGS)

gen: node_modules
	sqlc generate
	GO="$(GO)" bash scripts/gvisor-tcp.sh
	$(GO) run ./cmd/popcan openapi > web/src/api/openapi.json
	$(GO) run ./cmd/popcan openapi-ts > web/src/api/api.gen.ts
	$(GO) run ./cmd/popcan compose-fields > web/src/pages/server-apps/fields.gen.ts
	$(BUN) scripts/kit-labels.ts
	$(BUN) scripts/widget-fit.ts
	$(BUN) scripts/widget-scene.ts
	$(BUN) scripts/path-vectors.ts

gen-check: gen
	git diff --exit-code -- internal/store/db internal/stats/statsdb internal/wgnet/tcp web/src/api web/src/pages/server-apps/fields.gen.ts web/src/i18n/kit.gen.ts web/src/i18n/kit-widgets.gen.ts internal/skills/widget-fit.gen.js internal/widgetimage/scene.gen.js internal/widgetimage/testdata/scenes.json internal/widgetdef/testdata/path-vectors.json

node_modules: package.json bun.lock $(wildcard web/package.json web/vendor/*/*/package.json)
	$(BUN) install --frozen-lockfile
	@touch node_modules

install: node_modules

fmt-check: node_modules
	$(BUN) run fmt:check

ts-lint: node_modules
	$(BUN) run lint

typecheck: node_modules
	$(BUN) run typecheck

ts-test: node_modules
	$(BUN) run test

strings-check: node_modules
	$(BUN) scripts/unused-strings.ts

vendor-check:
	bash scripts/label.sh check
	bash scripts/translations.sh check
	bash scripts/agents.sh check
	bash scripts/community.sh check

label:
	bash scripts/label.sh vendor $(LABEL_DIR)

region:
	$(BUN) scripts/region.ts

translations:
	bash scripts/translations.sh vendor $(TRANSLATIONS_DIR)

agents:
	bash scripts/agents.sh vendor $(AGENTS_DIR)

formula:
	@if command -v formula >/dev/null 2>&1; then formula check "$(CURDIR)"; \
	elif [ -f "$(FORMULA_DIR)/cmd/formula/main.go" ]; then mise exec -C "$(FORMULA_DIR)" -- go run ./cmd/formula check "$(CURDIR)"; \
	else echo "formula: not installed and no checkout at $(FORMULA_DIR); clone popcan-app/formula there or set FORMULA_DIR" >&2; exit 1; fi
