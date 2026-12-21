GO ?= go
NPM ?= npm
ARCH ?= $(shell $(GO) env GOARCH)

.PHONY: build test build-api build-web test-api test-web package clean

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

package: build-web
	@case "$(ARCH)" in amd64|arm64) ;; *) echo "Unsupported ARCH: $(ARCH)" >&2; exit 1 ;; esac
	rm -rf "build/moa-test-$(ARCH)"
	mkdir -p "build/moa-test-$(ARCH)/web"
	CGO_ENABLED=0 GOOS=linux GOARCH="$(ARCH)" $(GO) build -trimpath -o "build/moa-test-$(ARCH)/moa-api" ./cmd/api
	cp -R web/dist/. "build/moa-test-$(ARCH)/web/"
	cp deploy/moa-api.service deploy/install-test-server.sh "build/moa-test-$(ARCH)/"
	printf '%s\n' "$(ARCH)" > "build/moa-test-$(ARCH)/architecture"
	COPYFILE_DISABLE=1 tar --no-xattrs --no-acls -czf "build/moa-test-$(ARCH).tar.gz" -C build "moa-test-$(ARCH)"

clean:
	rm -rf build web/dist
