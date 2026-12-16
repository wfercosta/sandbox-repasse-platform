SHELL := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := build

export PODMAN_COMPOSE_PROVIDER ?= podman-compose
export REPASSE_ARTIFACTS ?= $(CURDIR)/artifacts

.PHONY: build fmt fmt-check lint test-unit test-integration test-component test-race test test-compose verify ci up down logs clean

build:
	mkdir -p bin
	cd app && go build -trimpath -o ../bin/repasse ./cmd/repasse

fmt:
	gofmt -w app

fmt-check:
	unformatted=$$(gofmt -l app) && test -z "$$unformatted" || { printf '%s\n' "$$unformatted"; exit 1; }

lint:
	mkdir -p "$(REPASSE_ARTIFACTS)"
	cd app && { go mod tidy -diff && go vet -tags=integration,component ./...; } 2>&1 | tee "$(REPASSE_ARTIFACTS)/lint.log"

test-unit:
	./scripts/check.sh unit

test-integration:
	./scripts/check.sh integration

test-component:
	./scripts/check.sh component

test-race:
	./scripts/check.sh race

test-compose:
	mkdir -p "$(REPASSE_ARTIFACTS)"
	./scripts/check.sh compose 2>&1 | tee "$(REPASSE_ARTIFACTS)/compose.log"

test: test-unit test-integration test-component

verify: fmt-check lint build test-unit

ci: verify test-integration test-component test-race test-compose

up:
	podman compose up -d --build

down:
	podman compose down

logs:
	podman compose logs --tail=100

clean:
	podman compose down -v
