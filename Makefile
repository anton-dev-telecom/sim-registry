.PHONY: ui lint test build build-windows

ui:
	cd ui && { [ -d node_modules ] || npm ci; } && npm run build

lint:
	cd ui && { [ -d node_modules ] || npm ci; } && npm run lint
	go vet ./...

test:
	go test ./...

build: ui
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o sim-register .

build-windows: ui
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o SimRegister.exe .
