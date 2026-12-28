.PHONY: all clean ui sql-lint yaml-lint md-lint lint test build build-windows publish
SQLFLUFF ?= sqlfluff
YAMLLINT ?= yamllint
MDLINT ?= markdownlint-cli2
PLATFORM ?= all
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

build-windows: ui
	mkdir -p build
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o build/SimRegister.exe .

publish: ui
	@set -e; \
	case "$(PLATFORM)" in \
	  all|linux|windows) ;; \
	  *) echo "PLATFORM: all | linux | windows" >&2; exit 2 ;; \
	esac; \
	rm -rf build/publish; \
	mkdir -p build/publish; \
	case "$(PLATFORM)" in \
	  all|linux) \
	    mkdir -p build/publish/Linux; \
	    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o build/publish/Linux/sim-register .; \
	    cp deploy/Create.sql deploy/sim.conf.example deploy/sim-register.service build/publish/Linux/; \
	    chmod 755 build/publish/Linux/sim-register ;; \
	esac; \
	case "$(PLATFORM)" in \
	  all|windows) \
	    mkdir -p build/publish/Windows; \
	    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o build/publish/Windows/SimRegister.exe .; \
	    cp deploy/Create.sql deploy/sim.conf.example deploy/register-service.ps1 build/publish/Windows/ ;; \
	esac; \
	cp LICENSE NOTICE README.md build/publish/; \
	cp deploy/Template.xlsx build/publish/; \
	cp -R docs licenses build/publish/
