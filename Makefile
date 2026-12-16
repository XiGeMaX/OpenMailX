.PHONY: dev web build desktop headless test check verify

WAILS ?= go run github.com/wailsapp/wails/v2/cmd/wails@v2.17.3

web:
	npm --prefix web run build

dev:
	npm --prefix web run dev

build desktop: web
	$(WAILS) build -clean -m -nosyncgomod -skipbindings -skipembedcreate -s -trimpath -tags webkit2_41

headless: web
	go build -o bin/openmailx .

test:
	go test ./...
	npm --prefix web run test

check:
	go vet ./...
	npm --prefix web run check

verify: test check
	go test -race ./...
	npm --prefix web run build
