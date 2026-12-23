GO ?= go
NPM ?= npm
ARCH ?= $(shell $(GO) env GOARCH)
VERSION ?= 0.1.0-dev
LDFLAGS ?= -X github.com/leesangmin0802/satronix-os/internal/status.productVersion=$(VERSION)

.PHONY: build test build-api build-web test-api test-web package deb apt-repo iso clean

build: build-api build-web

build-api:
	mkdir -p build
	$(GO) build -ldflags "$(LDFLAGS)" -o build/satronix-api ./cmd/api
	$(GO) build -o build/satronix-agent ./cmd/agent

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
	rm -rf "build/satronix-test-$(ARCH)"
	mkdir -p "build/satronix-test-$(ARCH)/web"
	CGO_ENABLED=0 GOOS=linux GOARCH="$(ARCH)" $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o "build/satronix-test-$(ARCH)/satronix-api" ./cmd/api
	CGO_ENABLED=0 GOOS=linux GOARCH="$(ARCH)" $(GO) build -trimpath -o "build/satronix-test-$(ARCH)/satronix-agent" ./cmd/agent
	cp -R web/dist/. "build/satronix-test-$(ARCH)/web/"
	cp deploy/satronix-api.service deploy/satronix-agent.service deploy/satronix-smb.service deploy/satronix-firewall.service deploy/satronix-motd.sh deploy/satronix-boot-check.sh deploy/satronix-profile-boot-check.sh deploy/install-test-server.sh LICENSE "build/satronix-test-$(ARCH)/"
	cp -R deploy/licenses "build/satronix-test-$(ARCH)/"
	printf '%s\n' "$(ARCH)" > "build/satronix-test-$(ARCH)/architecture"
	COPYFILE_DISABLE=1 tar --no-xattrs --no-acls -czf "build/satronix-test-$(ARCH).tar.gz" -C build "satronix-test-$(ARCH)"

deb: package
	./deploy/deb/build-deb.sh "$(ARCH)" "$(VERSION)"

apt-repo: deb
	./deploy/apt/build-repo.sh build build/apt-repo

iso: apt-repo
	./deploy/iso/build-iso.sh "$(ARCH)" "$(VERSION)"

clean:
	rm -rf build web/dist
