# syntax=docker/dockerfile:1.29.0@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183

FROM --platform=$BUILDPLATFORM node:24.24.0-bookworm@sha256:4263982f73a031278ff65ad6b3ddcc9d1c636d841d09cc827b291030995dec3b AS frontend

WORKDIR /src/web

COPY web/package.json web/package-lock.json ./
RUN --mount=type=secret,id=npmrc,target=/root/.npmrc,required=false \
    npm ci

COPY web/ ./
RUN npm run build

FROM golang:1.26.12-bookworm@sha256:894a46c48505f54cdf650e6dec666abde7098f90454bdeba9a7d2866d18f9870 AS build

ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
# Public Microsoft client registration embedded in official images so the
# browser app can sign in with an authorization code without extra setup.
ARG OPENMAILX_MICROSOFT_CLIENT_ID=""
ARG OPENMAILX_MICROSOFT_TENANT=""

WORKDIR /src

RUN apt-get update \
    && apt-get install --yes --no-install-recommends \
        build-essential \
        libgtk-3-dev \
        libwebkit2gtk-4.1-dev \
        pkg-config \
    && rm -rf /var/lib/apt/lists/*

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=frontend /src/web/dist ./web/dist

RUN CGO_ENABLED=1 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" \
    go build \
        -trimpath \
        -tags webkit2_41 \
        -ldflags="-s -w -X github.com/openmailx/openmailx/internal/buildinfo.Version=${VERSION} -X github.com/openmailx/openmailx/internal/mailoauth.bundledMicrosoftClientID=${OPENMAILX_MICROSOFT_CLIENT_ID} -X github.com/openmailx/openmailx/internal/mailoauth.bundledMicrosoftTenant=${OPENMAILX_MICROSOFT_TENANT}" \
        -o /out/openmailx .

FROM debian:12.12-slim@sha256:d5d3f9c23164ea16f31852f95bd5959aad1c5e854332fe00f7b3a20fcc9f635c AS production

ARG VERSION=dev

ENV OPENMAILX_DATA_DIR=/var/lib/openmailx

RUN apt-get update \
    && apt-get install --yes --no-install-recommends \
        ca-certificates \
        libgtk-3-0 \
        libwebkit2gtk-4.1-0 \
        socat \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 10001 openmailx \
    && useradd \
        --uid 10001 \
        --gid openmailx \
        --no-create-home \
        --home-dir /var/lib/openmailx \
        --shell /usr/sbin/nologin \
        openmailx \
    && install -d --owner openmailx --group openmailx --mode 0700 /var/lib/openmailx

COPY --from=build --chmod=0755 /out/openmailx /usr/local/bin/openmailx
COPY --chmod=0755 packaging/docker/entrypoint.sh /usr/local/bin/openmailx-entrypoint
COPY --chmod=0644 LICENSE /usr/share/licenses/openmailx/LICENSE

LABEL org.opencontainers.image.title="OpenMailX" \
      org.opencontainers.image.description="Local-first encrypted mail, calendar, contacts and tasks workspace" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.authors="XiGeMaX" \
      org.opencontainers.image.vendor="XiGeMaX" \
      org.opencontainers.image.url="https://github.com/XiGeMaX/OpenMailX" \
      org.opencontainers.image.source="https://github.com/XiGeMaX/OpenMailX"

USER openmailx

EXPOSE 8787
VOLUME ["/var/lib/openmailx"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 CMD printf 'GET /healthz HTTP/1.0\r\nHost: 127.0.0.1\r\n\r\n' | socat - TCP:127.0.0.1:8787 | grep -q '"status":"ok"'

STOPSIGNAL SIGTERM
ENTRYPOINT ["/usr/local/bin/openmailx-entrypoint"]
