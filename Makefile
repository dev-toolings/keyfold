.DEFAULT_GOAL := help
SHELL := /bin/sh

LISTEN ?= 127.0.0.1:8717
DATA   ?= ./data
# YES=1 answers the confirmation of seed, reset and reseed.
YES    ?=
# Owner email of the local server: the web login asks it. No email leaves the
# machine: the SMTP address is the local Mailpit.
DEV_EMAIL ?= demo@example.test
DEV_SERVER_ENV := KEYFOLD_ENV=development KEYFOLD_OWNER_EMAIL="$(DEV_EMAIL)" \
	KEYFOLD_SMTP_ADDR=127.0.0.1:1025 KEYFOLD_SMTP_FROM=keyfold@example.test

PROD_DIR := deploy/prod

# Operator-local, excluded from Git: VAULT_HOST (ssh destination of the vault
# host) and VAULT_URL (its HTTPS address).
-include deploy/vault.mk
# Handed to recipes through the environment, never pasted into shell code.
export VAULT_HOST VAULT_URL

C_SECTION := \033[1;33m
C_TARGET  := \033[36m
C_OK      := \033[32m
C_WARN    := \033[33m
C_ERR     := \033[31m
C_RESET   := \033[0m
# Read by tools/dev-vault, so its messages use the same colors.
export C_TARGET C_OK C_WARN C_ERR C_RESET

.PHONY: help install seed reset reseed reset-password dev server web-dev site-dev build image web-build site-build fmt vet test typecheck lint ts-test check fuzz deploy-prod deploy-site-dry-run deploy-site clean

# ─── Install / Setup ──────────────────────────────────────────────────────────

install: ## Check the toolchain, then install and verify the locked Go modules and web packages
	@missing=""; for tool in go gofmt bun; do \
		command -v $$tool >/dev/null 2>&1 || missing="$$missing $$tool"; \
	done; \
	if [ -n "$$missing" ]; then \
		printf "$(C_ERR)[make] missing tools:%s$(C_RESET)\n" "$$missing"; exit 1; \
	fi
	@command -v shuttle >/dev/null 2>&1 || \
		printf "$(C_WARN)[make] shuttle not found: only the deploy targets need it$(C_RESET)\n"
	@go version
	@printf "bun version %s\n" "$$(bun --version)"
	@go mod download
	@go mod verify
	@bun install --frozen-lockfile
	@printf "$(C_OK)[make] dependencies installed and verified$(C_RESET)\n"

seed reset reseed reset-password: export KEYFOLD_DEV_DATA = $(DATA)
seed reset reseed: export KEYFOLD_DEV_YES = $(YES)
seed reseed reset-password: export KEYFOLD_DEV_EMAIL = $(DEV_EMAIL)

seed: ## Fill an empty local vault with fake entries and print its login (DATA, DEV_EMAIL, YES=1 skips the question)
	@go run ./tools/dev-vault seed

reset: ## Empty the local vault after confirmation (DATA, YES=1 skips the question)
	@go run ./tools/dev-vault reset

reseed: ## Replace the local vault with the demo vault after confirmation and print its login (DATA, DEV_EMAIL, YES=1)
	@go run ./tools/dev-vault reseed

reset-password: ## Set the local vault's master password back to the demo one, items kept, and print its login (DATA, DEV_EMAIL)
	@go run ./tools/dev-vault reset-password

# ─── Run ──────────────────────────────────────────────────────────────────────

dev: ## Start the local vault server and the web UI on it (Ctrl-C stops both; login: make seed)
	@go build -o bin/keyfold-server ./apps/server
	@printf "$(C_OK)[make] vault server on http://$(LISTEN), web UI on the URL printed below$(C_RESET)\n"
	@$(DEV_SERVER_ENV) ./bin/keyfold-server -listen $(LISTEN) -data $(DATA) & pid=$$!; \
		trap 'kill $$pid 2>/dev/null' EXIT INT TERM; \
		cd apps/web && KEYFOLD_SERVER=http://$(LISTEN) bun run dev

server: ## Start the vault server (LISTEN, DATA), serving apps/web/dist if built
	@$(DEV_SERVER_ENV) go run ./apps/server -listen $(LISTEN) -data $(DATA) -web apps/web/dist

web-dev: ## Start the web UI dev server (proxies /api to the vault server)
	@cd apps/web && bun run dev

site-dev: ## Start the public product site dev server (apps/site, Next.js)
	@cd apps/site && bun run dev

# ─── Build ────────────────────────────────────────────────────────────────────

COMMIT ?= $(shell git rev-parse --short=7 HEAD 2>/dev/null)

ifeq ($(origin VERSION),undefined)
VERSION := $(shell git describe --tags --exact-match --match 'v*' HEAD 2>/dev/null || printf '%s\n' dev)
else
# Keep overrides literal before make can expand them in a recipe or export.
override VERSION := $(value VERSION)
endif

override define version_newline


endef

# Reject newlines before make passes the validation command to the shell.
override version_valid := $(if $(findstring $(version_newline),$(VERSION)),,$(shell LC_ALL=C; export LC_ALL; \
	case '$(subst ','"'"',$(VERSION))' in \
		(dev) printf yes ;; \
		(*[!A-Za-z0-9.+-]*|v) ;; \
		(v*) printf yes ;; \
	esac))

ifeq ($(version_valid),yes)
build: ## Build the kf and keyfold-server binaries into bin/
	@ldflags="-X keyfold/internal/version.Version=$(VERSION) -X keyfold/internal/version.Commit=$(COMMIT)"; \
		go build -trimpath -ldflags "$$ldflags" -o bin/kf ./apps/cli && \
		go build -trimpath -ldflags "$$ldflags" -o bin/keyfold-server ./apps/server
	@printf "$(C_OK)[make] built bin/kf and bin/keyfold-server$(C_RESET)\n"

image: ## Build the vault container image tagged keyfold:$(VERSION)
	@docker build --file packaging/Dockerfile --build-arg VERSION="$(VERSION)" \
		--build-arg COMMIT="$(COMMIT)" --tag "keyfold:$(VERSION)" .
	@printf "$(C_OK)[make] built image %s$(C_RESET)\n" "keyfold:$(VERSION)"
else
build image:
	@printf "$(C_ERR)[make] invalid VERSION: expected dev or v followed by letters, digits, dots, hyphens or plus signs$(C_RESET)\n"; exit 1
endif

web-build: ## Build the web UI into apps/web/dist
	@cd apps/web && bun run build
	@printf "$(C_OK)[make] web UI built in apps/web/dist$(C_RESET)\n"

site-build: ## Build the public product site (apps/site, static export) into apps/site/out
	@cd apps/site && bun run build
	@printf "$(C_OK)[make] product site built in apps/site/out$(C_RESET)\n"

# ─── Check ────────────────────────────────────────────────────────────────────

fmt: ## Fail if a Go file is not gofmt formatted
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then \
		printf "$(C_ERR)[make] not formatted:$(C_RESET)\n%s\n" "$$out"; exit 1; \
	fi
	@printf "$(C_OK)[make] gofmt ok$(C_RESET)\n"

vet: ## Run go vet
	@go vet ./...
	@printf "$(C_OK)[make] go vet ok$(C_RESET)\n"

test: ## Run the Go tests
	@go test -count=1 ./...
	@printf "$(C_OK)[make] go tests ok$(C_RESET)\n"

typecheck: ## Typecheck the web UI, the product site and the shared TypeScript package
	@cd apps/web && bunx tsc --noEmit
	@cd apps/site && bun run typecheck
	@cd packages/vault-core && bunx tsc --noEmit
	@printf "$(C_OK)[make] typecheck ok$(C_RESET)\n"

lint: ## Lint the TypeScript code with Biome
	@bunx biome check apps packages
	@printf "$(C_OK)[make] lint ok$(C_RESET)\n"

ts-test: ## Run the TypeScript tests: vault statistics, and Go/TypeScript vault interop
	@cd packages/vault-core && bun test
	@printf "$(C_OK)[make] TypeScript tests ok$(C_RESET)\n"

check: fmt vet test typecheck lint ts-test ## Run every check
	@printf "$(C_OK)[make] all checks passed$(C_RESET)\n"

FUZZTIME ?= 30s
# One package:target per parser that reads a file Keyfold did not write.
FUZZ_TARGETS := \
	./internal/transfer:FuzzImportKeyfold \
	./internal/transfer:FuzzImportBitwarden \
	./internal/transfer:FuzzImport1PUX \
	./internal/transfer:FuzzImportCSV \
	./internal/client:FuzzParseRef \
	./internal/mcp:FuzzParseEnv

fuzz: ## Fuzz each parser of untrusted input for FUZZTIME (default 30s), one after the other; stops at the first crash
	@for entry in $(FUZZ_TARGETS); do \
		pkg=$${entry%%:*}; target=$${entry##*:}; \
		printf "[make] fuzzing %s (%s) for %s\n" "$$target" "$$pkg" "$(FUZZTIME)"; \
		go test -run '^$$' -fuzz "^$$target\$$" -fuzztime "$(FUZZTIME)" "$$pkg" || { \
			printf "$(C_ERR)[make] %s failed: a crashing input is kept under %s/testdata/fuzz/%s$(C_RESET)\n" "$$target" "$$pkg" "$$target"; \
			exit 1; }; \
	done
	@printf "$(C_OK)[make] fuzz ok: no crash$(C_RESET)\n"

# ─── Deploy ───────────────────────────────────────────────────────────────────

ifeq ($(version_valid),yes)
deploy-prod: ## Update the vault host (deploy/vault.mk) to the pushed HEAD; the vault data stays
	@[ -n "$$VAULT_HOST" ] && [ -n "$$VAULT_URL" ] || { \
		printf "$(C_ERR)[make] set VAULT_HOST and VAULT_URL in deploy/vault.mk$(C_RESET)\n"; exit 1; }
	@changes=$$(git status --porcelain) && [ -z "$$changes" ] || { \
		printf "$(C_ERR)[make] uncommitted or untracked files: commit before deploying$(C_RESET)\n"; exit 1; }
	@git rev-parse --verify --quiet @{u} >/dev/null && unpushed=$$(git log @{u}.. --oneline) && [ -z "$$unpushed" ] || { \
		printf "$(C_ERR)[make] HEAD is not pushed to its upstream branch: push before deploying$(C_RESET)\n"; exit 1; }
	@sh packaging/deploy-host.sh "$$VAULT_HOST" "$$VAULT_URL" "$(VERSION)" "$(COMMIT)"
	@printf "$(C_OK)[make] vault host updated to %s (%s)$(C_RESET)\n" "$(COMMIT)" "$$VAULT_URL"
else
deploy-prod:
	@printf "$(C_ERR)[make] invalid VERSION: expected dev or v followed by letters, digits, dots, hyphens or plus signs$(C_RESET)\n"; exit 1
endif

deploy-site-dry-run: ## Preview the production deployment of the public site (changes nothing)
	@cd $(PROD_DIR) && shuttle deploy --config config.json --dry-run

deploy-site: ## Deploy the public site (keyfold.pulseview.app) to production with Shuttle
	@git diff --quiet && git diff --cached --quiet || { \
		printf "$(C_ERR)[make] uncommitted changes: commit before deploying$(C_RESET)\n"; exit 1; }
	@[ -z "$$(git log @{u}.. --oneline 2>/dev/null)" ] || { \
		printf "$(C_ERR)[make] local commits not pushed: push before deploying$(C_RESET)\n"; exit 1; }
	@cd $(PROD_DIR) && shuttle deploy --config config.json
	@printf "$(C_OK)[make] public site deployed to https://keyfold.pulseview.app$(C_RESET)\n"

# ─── Clean ────────────────────────────────────────────────────────────────────

clean: ## Remove built binaries, apps/web/dist and the apps/site build (never the vault data)
	@if [ -e bin ] || [ -e apps/web/dist ] || [ -e apps/site/.next ] || [ -e apps/site/out ]; then \
		rm -rf bin apps/web/dist apps/site/.next apps/site/out; \
		printf "$(C_OK)[make] build outputs removed$(C_RESET)\n"; \
	else \
		printf "$(C_WARN)[make] nothing to clean$(C_RESET)\n"; \
	fi

# ─── Help ─────────────────────────────────────────────────────────────────────

help: ## Show this help
	@awk -v s="$(C_SECTION)" -v t="$(C_TARGET)" -v r="$(C_RESET)" ' \
		/^# ─── / { name = $$0; sub(/^# ─── /, "", name); sub(/ ─.*$$/, "", name); \
			printf "\n%s%s%s\n", s, name, r; next } \
		/^[a-zA-Z0-9_-]+:.*## / { target = $$1; sub(/:.*/, "", target); \
			desc = $$0; sub(/^.*## /, "", desc); \
			printf "  %s%-20s%s %s\n", t, target, r, desc } \
	' $(MAKEFILE_LIST)
