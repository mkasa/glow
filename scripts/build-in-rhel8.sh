#!/bin/bash
# Build a Linux release binary of glow inside a RHEL 8 (UBI 8) container.
# Usage: scripts/build-in-rhel8.sh <version> <commit> <goarch> <output>
# Expects the repository to be the current directory.
set -euo pipefail

version="$1"
commit="$2"
goarch="$3"
output="$4"

dnf install -y --setopt=install_weak_deps=False tar gzip >/dev/null

# Use the Go version that go.mod asks for.
go_version="go$(awk '$1 == "go" { print $2; exit }' go.mod)"
curl -fsSL "https://go.dev/dl/${go_version}.linux-${goarch}.tar.gz" | tar -xz -C /usr/local
export PATH="/usr/local/go/bin:${PATH}"
export GOTOOLCHAIN=local GOFLAGS=-buildvcs=false
go version

CGO_ENABLED=0 GOOS=linux GOARCH="${goarch}" \
  go build -trimpath \
  -ldflags "-s -w -X main.Version=${version} -X main.CommitSHA=${commit}" \
  -o "${output}" .

cat /etc/redhat-release
"$(readlink -f "${output}")" --version
