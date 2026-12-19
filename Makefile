.PHONY: dev web build desktop headless test check vuln verify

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

vuln:
	go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...

verify: test check vuln
	go test -race ./...
	npm --prefix web run build
