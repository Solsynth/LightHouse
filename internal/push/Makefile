BINARY := push
CONFIG ?= config.example.toml

.PHONY: build run test lint tidy

build:
	go build -o bin/$(BINARY) ./cmd/push

run:
	CONFIG_PATH=$(CONFIG) go run ./cmd/push

test:
	go test ./...

lint:
	go vet ./...

tidy:
	go mod tidy
