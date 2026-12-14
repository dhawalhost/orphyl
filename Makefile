UI_DIR := studio/ui
BINARY := orphyl
VERSION ?= dev
PACK ?= ./packs/traffic_routing
ADDR ?= 127.0.0.1:8080

.DEFAULT_GOAL := help

.PHONY: help ui-install ui-typecheck ui-build ui-dev build build-go vet test check studio clean

help:
	@printf "Orphyl Monorepo Targets:\n"
	@printf "  make help          Show this help message\n"
	@printf "  make ui-install    Install Studio UI npm dependencies (npm ci)\n"
	@printf "  make ui-typecheck  Run TypeScript typechecking for Studio UI\n"
	@printf "  make ui-build      Typecheck and bundle Studio UI into studio/web/dist\n"
	@printf "  make ui-dev        Start Vite dev server for Studio UI\n"
	@printf "  make build         Build Studio UI and compile the $(BINARY) CLI binary\n"
	@printf "  make build-go      Compile the $(BINARY) CLI binary using checked-in studio/web/dist\n"
	@printf "  make vet           Run go vet across all Go packages\n"
	@printf "  make test          Run go test -race across all Go packages\n"
	@printf "  make check         Run full local verification (ui-build + vet + test)\n"
	@printf "  make studio        Launch Orphyl Studio server (PACK=$(PACK) ADDR=$(ADDR))\n"
	@printf "  make clean         Remove compiled $(BINARY) binary (preserves studio/web/dist)\n"

ui-install:
	npm --prefix $(UI_DIR) ci

ui-typecheck:
	npm --prefix $(UI_DIR) run typecheck

ui-build:
	npm --prefix $(UI_DIR) run build

ui-dev:
	npm --prefix $(UI_DIR) run dev

build: ui-build
	go build -ldflags="-X main.buildVersion=$(VERSION)" -o $(BINARY) ./cmd/orphyl

build-go:
	go build -ldflags="-X main.buildVersion=$(VERSION)" -o $(BINARY) ./cmd/orphyl

vet:
	go vet ./...

test:
	go test -race ./...

check: ui-build vet test

studio:
	go run ./cmd/orphyl studio --pack $(PACK) --addr $(ADDR)

clean:
	rm -f $(BINARY)
