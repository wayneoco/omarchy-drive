SHELL := /bin/bash
.DEFAULT_GOAL := help
.NOTPARALLEL:
.PHONY: help build test test-ui test-install test-mount lint check release-check

help:
	@printf '%s\n' \
	  'make build          Build ./drive without installing it' \
	  'make test           Run Go tests with race detection and coverage' \
	  'make test-ui        Run Qt dialog tests offscreen' \
	  'make test-install   Exercise portable installation in a temporary home' \
	  'make lint           Check formatting, Go, shell scripts and local links' \
	  'make check          Run local checks without mounting anything' \
	  'make release-check  Run checks and verify the committed source archive' \
	  'make test-mount     Opt in to real FUSE tests using a temporary local alias'

build:
	go build -trimpath -buildvcs=false -mod=readonly -o drive ./cmd/drive

test:
	rclone version
	go test -race -count=1 -cover ./...

test-ui:
	./tests/ui.sh

test-install:
	./tests/install.sh --portable

test-mount:
	./tests/mount.sh --local-alias

lint:
	@files=$$(gofmt -l cmd) || exit 1; if [[ -n $$files ]]; then printf 'Run gofmt on:\n%s\n' "$$files"; exit 1; fi
	go vet ./...
	for script in install.sh uninstall.sh tests/*.sh lib/*.sh; do bash -n "$$script" || exit 1; done
	shellcheck -x install.sh uninstall.sh tests/*.sh lib/*.sh
	ruby tests/docs.rb

check: lint test test-ui test-install
	ruby tests/release.rb
	ruby tests/compat-report-test.rb

release-check: check
	./tests/archive.sh
