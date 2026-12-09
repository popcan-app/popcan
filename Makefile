GO ?= go
BUN ?= bun
FORMULA_DIR ?= ../formula
LABEL_DIR ?= ../label
TRANSLATIONS_DIR ?= ../translations
LINK_CRATE := crates/popcan-link
IROH_VERSION := $(shell sed -n 's/^iroh = { version = "=\([0-9.]*\)".*/\1/p' $(LINK_CRATE)/Cargo.toml)
IROH_RELAY := target/tools/iroh-relay-$(IROH_VERSION)/bin/iroh-relay
export CARGO_TARGET_DIR := $(CURDIR)/target

.PHONY: clean-web release check check-fast go-check ts-check lint vet test cross build fmt fuzz vuln work formula \
	install fmt-check ts-lint typecheck ts-test vendor-check label translations gen gen-check web it \
	rust-check link link-it crate-licences go-licences web-licences licence-check e2e load

check: clean-web gen-check go-check rust-check ts-check licence-check vendor-check formula

go-check: lint vet test cross build

ts-check: fmt-check ts-lint typecheck ts-test

check-fast:
	bash scripts/check-fast.sh

lint:
	golangci-lint run ./...
	GOOS=linux golangci-lint run ./...
	golangci-lint fmt --diff ./...

vet:
	$(GO) vet ./...

test:
	$(GO) test -race ./...

cross:
	GOOS=linux GOARCH=amd64 $(GO) vet ./...
	GOOS=linux GOARCH=arm64 $(GO) vet ./...

build:
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/ ./cmd/...

clean-web:
	find internal/webui/static -mindepth 1 ! -name .gitignore ! -name .keep -exec rm -rf {} +

web: node_modules
	$(BUN) run --cwd web build

release: web build

fmt: node_modules
	golangci-lint fmt ./...
	cd $(LINK_CRATE) && cargo fmt
	$(BUN) run fmt

fuzz:
	bash scripts/fuzz.sh all $(or $(SECONDS_PER_TARGET),60)

vuln:
	$(GO) mod verify
	govulncheck ./...

rust-check:
	cd $(LINK_CRATE) && cargo fmt --check
	cd $(LINK_CRATE) && cargo clippy --locked --all-targets -- -D warnings
	cd $(LINK_CRATE) && cargo test --locked
	$(BUN) scripts/crate-licences.ts check

crate-licences:
	$(BUN) scripts/crate-licences.ts write

go-licences:
	$(BUN) scripts/go-licences.ts write

web-licences: web
	$(BUN) scripts/web-licences.ts write
	$(MAKE) clean-web

licence-check: web
	$(BUN) scripts/go-licences.ts check
	$(BUN) scripts/web-licences.ts check
	$(MAKE) clean-web

link:
	cd $(LINK_CRATE) && cargo build --release --locked
	mkdir -p bin && cp target/release/popcan-link bin/popcan-link

$(IROH_RELAY):
	cargo install iroh-relay --version $(IROH_VERSION) --locked --features server --root $(CURDIR)/target/tools/iroh-relay-$(IROH_VERSION)

link-it: link $(IROH_RELAY)
	IROH_RELAY_BIN=$(CURDIR)/$(IROH_RELAY) POPCAN_LINK_BIN=$(CURDIR)/bin/popcan-link $(GO) test -tags it -race -count=1 -run TestRealHelpers ./internal/link/iroh ./internal/app

it: link-it
	$(GO) test -tags it -race -count=1 ./...

e2e:
	$(GO) test -tags e2e -count=1 -v -timeout 30m ./internal/e2e

load:
	$(GO) test -tags load -count=1 -v -timeout 30m ./internal/e2e

work:
	test -f go.work || $(GO) work init . $(SIBLINGS)

gen: node_modules
	sqlc generate
	$(GO) run ./cmd/popcan openapi > web/src/api/openapi.json
	$(GO) run ./cmd/popcan openapi-ts > web/src/api/api.gen.ts
	$(BUN) scripts/kit-labels.ts

gen-check: gen
	git diff --exit-code -- internal/store/db web/src/api web/src/i18n/kit.gen.ts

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
	$(BUN) test

vendor-check:
	bash scripts/label.sh check
	bash scripts/translations.sh check

label:
	bash scripts/label.sh vendor $(LABEL_DIR)

translations:
	bash scripts/translations.sh vendor $(TRANSLATIONS_DIR)

formula:
	@if command -v formula >/dev/null 2>&1; then formula check "$(CURDIR)"; \
	elif [ -f "$(FORMULA_DIR)/cmd/formula/main.go" ]; then mise exec -C "$(FORMULA_DIR)" -- go run ./cmd/formula check "$(CURDIR)"; \
	else echo "formula: not installed and no checkout at $(FORMULA_DIR); clone popcan-app/formula there or set FORMULA_DIR" >&2; exit 1; fi
