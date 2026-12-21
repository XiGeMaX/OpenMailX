.PHONY: dev web build desktop headless test check vuln verify

WAILS ?= go run github.com/wailsapp/wails/v2/cmd/wails@v2.17.3
GO_TAGS ?= $(shell if [ "$$(go env GOOS)" = "linux" ]; then printf '%s' '-tags webkit2_41'; fi)
WAILS_TAGS ?= webkit2_41
APP_VERSION ?= $(shell node -p "require('./web/package.json').version")
OAUTH_LDFLAGS :=
ifneq ($(strip $(OPENMAILX_GMAIL_CLIENT_ID)),)
OAUTH_LDFLAGS += -X github.com/openmailx/openmailx/internal/mailoauth.bundledGmailClientID=$(OPENMAILX_GMAIL_CLIENT_ID)
endif
ifneq ($(strip $(OPENMAILX_MICROSOFT_CLIENT_ID)),)
OAUTH_LDFLAGS += -X github.com/openmailx/openmailx/internal/mailoauth.bundledMicrosoftClientID=$(OPENMAILX_MICROSOFT_CLIENT_ID)
endif
ifneq ($(strip $(OPENMAILX_MICROSOFT_TENANT)),)
OAUTH_LDFLAGS += -X github.com/openmailx/openmailx/internal/mailoauth.bundledMicrosoftTenant=$(OPENMAILX_MICROSOFT_TENANT)
endif
DESKTOP_LDFLAGS := -X github.com/openmailx/openmailx/internal/buildinfo.Version=$(APP_VERSION) $(OAUTH_LDFLAGS)
HEADLESS_BUILD_FLAGS := $(GO_TAGS) $(if $(strip $(OAUTH_LDFLAGS)),-ldflags "$(strip $(OAUTH_LDFLAGS))")

web:
	npm --prefix web run build

dev:
	npm --prefix web run dev

build desktop: web
	$(WAILS) build -clean -m -nosyncgomod -skipbindings -skipembedcreate -s -trimpath -tags $(WAILS_TAGS) -ldflags "$(DESKTOP_LDFLAGS)"

headless: web
	go build $(HEADLESS_BUILD_FLAGS) -o bin/openmailx .

test:
	go test $(GO_TAGS) ./...
	npm --prefix web run test

check:
	go vet $(GO_TAGS) ./...
	npm --prefix web run check

vuln:
	go run $(GO_TAGS) golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...

verify: test check vuln
	go test $(GO_TAGS) -race ./...
	npm --prefix web run build
