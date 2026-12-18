.PHONY: all clean ui sql-lint md-lint lint test build build-windows
SQLFLUFF ?= sqlfluff
MDLINT ?= markdownlint-cli2

all: build

clean:
	rm -rf build
	find ui/dist -mindepth 1 ! -name .gitkeep -delete

ui:
	cd ui && { [ -d node_modules ] || npm ci; } && npm run build

sql-lint:
	$(SQLFLUFF) lint migrations deploy/Create.sql

md-lint:
	$(MDLINT) '**/*.md'

lint:
	cd ui && { [ -d node_modules ] || npm ci; } && npm run lint
	go vet ./...
	$(MAKE) sql-lint
	$(MAKE) md-lint

test:
	go test ./...

build: ui
	mkdir -p build
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o build/sim-register .

build-windows: ui
	mkdir -p build
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o build/SimRegister.exe .
