#!/usr/bin/env bash
set -euo pipefail

pkgs=$(go list ./... | grep -Ev '/tests/integration(/|$)')
go test -race -shuffle=on -count=1 $pkgs
