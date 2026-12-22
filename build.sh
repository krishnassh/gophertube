#!/bin/sh
set -e
LATEST_TAG=$(git describe --tags --abbrev=0 2>/dev/null || echo "dev")
VERSION=${LATEST_TAG#v}
echo "Building GopherTube with version: $VERSION"
go build -trimpath \
  -ldflags "-s -w -X github.com/krishnassh/gophertube/internal/cli.VERSION=$VERSION" \
  -o gophertube .
