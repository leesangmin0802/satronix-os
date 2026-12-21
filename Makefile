GO ?= go
NPM ?= npm

.PHONY: build test build-api build-web test-api test-web clean

build: build-api build-web

build-api:
	mkdir -p build
	$(GO) build -o build/moa-api ./cmd/api

build-web: web/node_modules/.package-lock.json
	$(NPM) --prefix web run build

test: test-api test-web

test-api:
	$(GO) test ./...

test-web: web/node_modules/.package-lock.json
	$(NPM) --prefix web test

web/node_modules/.package-lock.json: web/package.json web/package-lock.json
	$(NPM) --prefix web ci

clean:
	rm -rf build web/dist
