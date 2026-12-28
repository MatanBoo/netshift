VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w -X github.com/MatanBoo/netshift/internal/version.Version=$(VERSION) \
	-X github.com/MatanBoo/netshift/internal/version.Commit=$(COMMIT) \
	-X github.com/MatanBoo/netshift/internal/version.Date=$(DATE)

PREFIX ?= /usr/local
BINDIR ?= $(PREFIX)/bin
SYSCONFDIR ?= /etc/netshift
UNITDIR ?= /etc/systemd/system

.PHONY: all build test test-race test-e2e vet fmt clean install uninstall linux-amd64 linux-arm64 dist packages preview completions

all: build

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/netshift ./cmd/netshift

test:
	go test ./...

test-race:
	go test -race ./...

test-e2e: build
	sudo -E env PATH="$$PATH" NETSHIFT_BIN="$(CURDIR)/bin/netshift" go test -tags 'linux e2e_netns' -timeout 12m -count=1 ./internal/e2e/

vet:
	go vet ./...

fmt:
	gofmt -w $$(find . -name '*.go' -not -path './vendor/*')

preview:
	go run -tags preview ./internal/web/preview

clean:
	rm -rf bin dist

linux-amd64:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/netshift-linux-amd64 ./cmd/netshift

linux-arm64:
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/netshift-linux-arm64 ./cmd/netshift

dist: linux-amd64 linux-arm64

completions: build
	mkdir -p packaging/completions
	bin/netshift completion bash > packaging/completions/netshift
	bin/netshift completion zsh > packaging/completions/_netshift
	bin/netshift completion fish > packaging/completions/netshift.fish

# Requires nfpm on PATH. VERSION should be a semver without the leading v.
packages: dist completions
	cp dist/netshift-linux-amd64 dist/netshift
	GOARCH=amd64 VERSION=$(VERSION) nfpm package -f packaging/nfpm.yaml -p deb -t dist
	GOARCH=amd64 VERSION=$(VERSION) nfpm package -f packaging/nfpm.yaml -p rpm -t dist
	cp dist/netshift-linux-arm64 dist/netshift
	GOARCH=arm64 VERSION=$(VERSION) nfpm package -f packaging/nfpm.yaml -p deb -t dist
	GOARCH=arm64 VERSION=$(VERSION) nfpm package -f packaging/nfpm.yaml -p rpm -t dist

install: build
	install -d $(DESTDIR)$(BINDIR) $(DESTDIR)$(SYSCONFDIR) $(DESTDIR)$(UNITDIR)
	install -m 0755 bin/netshift $(DESTDIR)$(BINDIR)/netshift
	install -m 0644 packaging/netshift.service $(DESTDIR)$(UNITDIR)/netshift.service
	if [ ! -f $(DESTDIR)$(SYSCONFDIR)/config.yaml ]; then \
		install -m 0600 packaging/config.yaml $(DESTDIR)$(SYSCONFDIR)/config.yaml; \
	fi

uninstall:
	rm -f $(DESTDIR)$(BINDIR)/netshift $(DESTDIR)$(UNITDIR)/netshift.service
