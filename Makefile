.PHONY: all clean ui sql-lint yaml-lint md-lint lint test build publish
SQLFLUFF ?= sqlfluff
YAMLLINT ?= yamllint
MDLINT ?= markdownlint-cli2
VERSION := $(shell cat version.txt)
LDFLAGS := -s -w -X github.com/anton-dev-telecom/sim-registry/internal/version.Version=$(VERSION)

all: build

clean:
	rm -rf build
	find ui/dist -mindepth 1 ! -name .gitkeep -delete

ui:
	cd ui && { [ -d node_modules ] || npm ci; } && npm run build

sql-lint:
	$(SQLFLUFF) lint migrations deploy/Create.sql

yaml-lint:
	$(YAMLLINT) .

md-lint:
	$(MDLINT) '**/*.md'

lint:
	cd ui && { [ -d node_modules ] || npm ci; } && npm run lint
	go vet ./...
	$(MAKE) sql-lint
	$(MAKE) yaml-lint
	$(MAKE) md-lint

test:
	go test ./...

build: ui
	mkdir -p build
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o build/sim-register .

publish: ui
	@set -e; \
	rm -rf build/publish; \
	mkdir -p build/publish/Linux; \
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o build/publish/Linux/sim-register .; \
	cp deploy/Create.sql deploy/sim.conf.example deploy/sim-register.service build/publish/Linux/; \
	chmod 755 build/publish/Linux/sim-register; \
	cp LICENSE NOTICE README.md build/publish/; \
	cp deploy/Template.xlsx build/publish/; \
	cp -R docs licenses build/publish/
