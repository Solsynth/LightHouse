BIN_DIR := bin

# Every service owns its directory under internal/: one module, its own cmd/,
# and its example config. Local configs are the same paths without `.example`.
SOCIAL_CONFIG ?= internal/social/config.example.toml
CHAT_CONFIG ?= internal/chat/config.example.toml
SCROBBLES_CONFIG ?= internal/scrobbles/config.example.toml
AUTH_CONFIG ?= internal/auth/config.example.toml
PUSH_CONFIG ?= internal/push/config.example.toml
GATEWAY_CONFIG ?= internal/gateway/configs/config.toml
RELAY_CONFIG ?= internal/gateway/configs/relay.toml
FILESYSTEM_CONFIG ?= internal/filesystem/config.example.toml

# internal/filesystem is not in go.work (see go.work): it pins go1.26.2, and
# its grpc/x-net pair does not compile under go1.27. Every filesystem command
# below therefore runs outside the workspace with that toolchain.
FS_GO := GOWORK=off GOTOOLCHAIN=go1.26.2 go

.PHONY: all build build-social build-chat build-scrobbles build-auth build-push build-gateway build-relay build-filesystem \
	run-social run-chat run-scrobbles run-auth run-push run-gateway run-relay run-filesystem \
	web-auth web-auth-check web-auth-dev web-auth-test \
	web-filesystem web-filesystem-check web-filesystem-dev web-filesystem-test \
	test test-social test-scrobbles test-auth test-push test-gateway test-filesystem lint tidy fmt \
	migrate-social migrate-chat migrate-auth migrate-scrobbles-presence migrate-filesystem-legacy \
	auth-hash-password auth-module-import

all: build

build: build-social build-chat build-scrobbles build-auth build-push build-gateway build-relay build-filesystem

# Children are built from inside their module so relative config/web paths and
# their own Makefile defaults keep working.
build-social:
	go build -o $(BIN_DIR)/social ./internal/social/cmd/social

build-chat:
	go build -o $(BIN_DIR)/chat ./internal/chat/cmd/chat

build-scrobbles:
	go build -o $(BIN_DIR)/scrobbles ./internal/scrobbles/cmd/scrobbles

build-scrobbles-migrate:
	go build -o $(BIN_DIR)/scrobbles-migrate ./internal/scrobbles/cmd/scrobbles-migrate

build-auth:
	cd internal/auth && go build -o ../../$(BIN_DIR)/auth ./cmd/auth

build-push:
	cd internal/push && go build -o ../../$(BIN_DIR)/push ./cmd/push

build-gateway:
	cd internal/gateway && go build -o ../../$(BIN_DIR)/gateway ./cmd

build-relay:
	cd internal/gateway && go build -o ../../$(BIN_DIR)/relay ./cmd/relay

build-filesystem:
	cd internal/filesystem && $(FS_GO) build -o ../../$(BIN_DIR)/dysonfs ./cmd

run-social:
	CONFIG_PATH=$(SOCIAL_CONFIG) go run ./internal/social/cmd/social

run-chat:
	CONFIG_PATH=$(CHAT_CONFIG) go run ./internal/chat/cmd/chat

run-scrobbles:
	CONFIG_PATH=$(SCROBBLES_CONFIG) go run ./internal/scrobbles/cmd/scrobbles

run-auth:
	cd internal/auth && CONFIG_PATH=$(AUTH_CONFIG) go run ./cmd/auth

run-push:
	cd internal/push && CONFIG_PATH=$(PUSH_CONFIG) go run ./cmd/push

run-gateway:
	cd internal/gateway && CONFIG_PATH=$(GATEWAY_CONFIG) go run ./cmd

run-relay:
	cd internal/gateway && RELAY_CONFIG_PATH=$(RELAY_CONFIG) go run ./cmd/relay

run-filesystem:
	cd internal/filesystem && CONFIG_PATH=$(FILESYSTEM_CONFIG) $(FS_GO) run ./cmd --mode master

# SPAs — bun, each in its child directory.
web-auth:
	$(MAKE) -C internal/auth web

web-auth-check:
	$(MAKE) -C internal/auth web-check

web-auth-dev:
	$(MAKE) -C internal/auth dev

web-auth-test:
	$(MAKE) -C internal/auth web-test

web-filesystem:
	$(MAKE) -C internal/filesystem web

web-filesystem-check:
	$(MAKE) -C internal/filesystem web-check

web-filesystem-dev:
	$(MAKE) -C internal/filesystem web-dev

web-filesystem-test:
	$(MAKE) -C internal/filesystem web-test

test: test-shared test-social test-scrobbles test-auth test-push test-gateway test-filesystem

test-shared:
	cd shared && go test ./...

test-social:
	go test ./...

test-scrobbles:
	go test ./internal/scrobbles/...

# internal/auth/store needs a reachable PostgreSQL (dyson_stargate); it
# fails fast without one.
test-auth:
	cd internal/auth && go test ./...

test-push:
	cd internal/push && go test ./...

test-gateway:
	cd internal/gateway && go test ./...

# internal/filesystem/service has two known failures inherited from the
# FileSystem repo (TestOverwriteFileSwapsObjectAndDeletesDereferencedSource,
# TestFastOverwriteFileUpdatesExistingObject).
test-filesystem:
	cd internal/filesystem && $(FS_GO) test ./...

lint:
	cd shared && go vet ./...
	go vet ./...
	cd internal/auth && go vet ./...
	cd internal/push && go vet ./...
	cd internal/gateway && go vet ./...
	cd internal/filesystem && $(FS_GO) vet ./...

tidy:
	cd shared && go mod tidy
	go mod tidy
	cd internal/auth && go mod tidy
	cd internal/push && go mod tidy
	cd internal/gateway && go mod tidy
	cd internal/filesystem && $(FS_GO) mod tidy

fmt:
	gofmt -l -w internal shared

# Boot each service once before importing so the schema exists.
migrate-social:
	go run ./internal/social/cmd/social-migrate --source-dsn "$$SPHERE_SOURCE_DSN" --target-dsn "$$SPHERE_TARGET_DSN"

migrate-chat:
	go run ./internal/chat/cmd/chat-migrate --source-dsn "$$MESSAGER_SOURCE_DSN" --target-dsn "$$MESSAGER_TARGET_DSN"

migrate-auth:
	cd internal/auth && go run ./cmd/auth-migrate

migrate-scrobbles-presence:
	go run ./internal/scrobbles/cmd/scrobbles-migrate

# Imports the legacy C# drive database; set LEGACY_DATABASE_DSN.
migrate-filesystem-legacy:
	cd internal/filesystem && CONFIG_PATH=$(FILESYSTEM_CONFIG) $(FS_GO) run ./cmd migrate-legacy

auth-hash-password:
	cd internal/auth && go run ./cmd/auth-hash-password

auth-module-import:
	cd internal/auth && go run ./cmd/auth-module-import $(ARGS)
