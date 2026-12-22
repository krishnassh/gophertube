# Builds the way build.sh does: stripped, with the latest tag as the version.
VERSION ?= $(shell git describe --tags --abbrev=0 2>/dev/null | sed 's/^v//')
ifeq ($(VERSION),)
VERSION := dev
endif

PREFIX ?= /usr/local
DESTDIR ?=
LDFLAGS := -s -w -X github.com/krishnassh/gophertube/internal/cli.VERSION=$(VERSION)

.PHONY: all build test vet fmt check install uninstall clean

all: build

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o gophertube .

test:
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

# What CI runs: formatting, vet and the tests.
check: vet test
	@test -z "$$(gofmt -l .)" || { echo "gofmt needs to run on:"; gofmt -l .; exit 1; }

install: build
	install -Dm755 gophertube $(DESTDIR)$(PREFIX)/bin/gophertube
	install -Dm644 man/gophertube.1 $(DESTDIR)$(PREFIX)/share/man/man1/gophertube.1

uninstall:
	rm -f $(DESTDIR)$(PREFIX)/bin/gophertube $(DESTDIR)$(PREFIX)/share/man/man1/gophertube.1

clean:
	rm -f gophertube
