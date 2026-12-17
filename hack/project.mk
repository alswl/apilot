SHELL := /bin/bash -eu -o pipefail
PROJECT := apilot
ROOT := github.com/alswl/apilot
CMD_DIR := ./cmd
OUTPUT_DIR := ./bin
BUILD_DIR := ./build
TARGETS ?= apilot apilot-app
GOOS ?= $(shell go env GOOS)
GOARCH ?= $(shell go env GOARCH)
VERSION ?= $(shell python3 -c 'import json; print(json.load(open("desktop/mygo.json"))["version"])')
export GOTOOLCHAIN := local
export GOEXPERIMENT := jsonv2
export CGO_ENABLED := 1
# Go 1.26 can see an enclosing checkout instead of a linked worktree.
export GOFLAGS ?= -mod=readonly -trimpath $(if $(wildcard .git/),,-buildvcs=false)
