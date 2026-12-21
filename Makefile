export GOWORK := off
export VERSION := $(or $(value VERSION),$(shell git describe --tags --exact-match HEAD 2>/dev/null),dev)
LDFLAGS := -s -w -X github.com/zmide/nsd-dns-panel/cli.Version=$${VERSION}
IMAGE ?= nsd-dns-panel:local
NSD_VERSION ?= 4.15.4
AIR_VERSION := v1.67.7
AIR := .tools/air-$(AIR_VERSION)/air

.PHONY: all generate generate-luxo check-generated install web-build build build-headless docker-build docker-up docker-down test test-core test-web lint dev dev-api dev-web

all: build

install:
	pnpm install
	go mod download

generate: generate-luxo

generate-luxo:
	LUXO_EVENT_BACKEND=memory go tool luxo gen
	rm -rf lucis
	pnpm luxo:gen

check-generated:
	@set -eu; dir=$$(mktemp -d); trap 'rm -rf "$$dir"' EXIT; \
	  cp -R service/dns/luxo "$$dir/go"; cp -R web/gen/luxo "$$dir/ts"; \
	  cp luxo.schema.json "$$dir/schema.json"; cp luxo.lock "$$dir/luxo.lock"; \
	  $(MAKE) generate-luxo; \
	  diff -ru "$$dir/go" service/dns/luxo; \
	  diff -ru "$$dir/ts" web/gen/luxo; \
	  diff -u "$$dir/schema.json" luxo.schema.json; \
	  diff -u "$$dir/luxo.lock" luxo.lock

web-build:
	pnpm build:web

build: web-build
	CGO_ENABLED=0 go build -trimpath -tags embedweb -ldflags="$(LDFLAGS)" -o dist/nsd-dns ./cmd/nsd-dns

build-headless:
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o dist/nsd-dns ./cmd/nsd-dns

docker-build:
	docker build --build-arg VERSION --build-arg NSD_VERSION="$(NSD_VERSION)" -t "$(IMAGE)" .

docker-up:
	docker compose up -d --build

docker-down:
	docker compose down

test:
	go test -race ./...

test-core:
	go test -race ./pkg/...

test-web:
	pnpm test:web

lint:
	go vet ./...
	pnpm type:check
	pnpm lint

$(AIR):
	GOBIN="$(CURDIR)/$(@D)" go install github.com/air-verse/air@$(AIR_VERSION)

dev: $(AIR)
	$(MAKE) -j2 dev-api dev-web

dev-api: $(AIR)
	$(AIR) -c .air.toml

dev-web:
	pnpm dev:web
