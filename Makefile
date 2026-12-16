.PHONY: dev build test check web

web:
	cd web && npm run build

dev:
	cd web && npm run dev

build: web
	go build -o bin/openmailx ./cmd/openmailx

test:
	go test ./...
	cd web && npm run test

check:
	go vet ./...
	cd web && npm run check
