#!/usr/bin/env bash
# Tests scripts/build-caddy.sh: usage errors, a real build whose binary is
# linux/amd64 and carries the versions its release tag names, a checksum file
# that verifies, refusal of a binary built from other code, a missing docker,
# a failed build reported with its log, and an arm64 build that only an
# arm64 check accepts. Needs Docker, Go (to read the
# binary's build info independently) and internet. From the repo root:
#
#   scripts/tests/test-build-caddy.sh
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
script="$here/../build-caddy.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
command -v go >/dev/null || { echo "error: go is not installed" >&2; exit 2; }
failed=0

check() {
  local name="$1"; shift
  if "$@"; then echo "ok    $name"; else echo "FAIL  $name"; failed=1; fi
}

# Runs the script, keeping its exit code, stdout and stderr.
run() {
  set +e
  "$@" >"$work/out" 2>"$work/err"
  rc=$?
  set -e
}

# shellcheck disable=SC2329 # called through check
says() { grep -qF -- "$2" "$work/$1"; }

run bash "$script" --help
check "help exits 0" test "$rc" -eq 0
check "help shows usage" says out "Usage:"

run bash "$script"
check "no mode is a usage error" test "$rc" -eq 2
check "no mode names the modes" says err "give --out, --verify or --release-tag"

run bash "$script" --bogus
check "unknown option is a usage error" test "$rc" -eq 2
check "unknown option is named" says err "unknown option: --bogus"

mkdir "$work/full" && touch "$work/full/keep"
run bash "$script" --out "$work/full"
check "non-empty output dir is a usage error" test "$rc" -eq 2
check "non-empty output dir is named" says err "$work/full is not empty"
check "non-empty output dir is left alone" test ! -e "$work/full/caddy"

mkdir "$work/empty-path"
run env PATH="$work/empty-path" /bin/bash "$script" --out "$work/no-docker"
check "missing docker is a usage error" test "$rc" -eq 2
check "missing docker is named" says err "docker is not installed"

# A docker that fails the way a broken build does.
mkdir "$work/failing-docker"
printf '#!/bin/sh\necho "go: module not found" >&2\nexit 1\n' \
  >"$work/failing-docker/docker"
chmod +x "$work/failing-docker/docker"
run env PATH="$work/failing-docker:$PATH" bash "$script" --out "$work/failed"
check "failed build exits 1" test "$rc" -eq 1
check "failed build says so" says err "build failed"
check "failed build shows the build output" says err "go: module not found"
check "failed build leaves no binary" test ! -e "$work/failed/caddy"

run bash "$script" --release-tag
check "release tag exits 0" test "$rc" -eq 0
tag="$(cat "$work/out")"
re='^caddy-(v[0-9.]+)-route53-(v[0-9.]+)-l4-(v[0-9.]+)$'
[[ "$tag" =~ $re ]] || true
check "release tag names all three versions" test "${#BASH_REMATCH[@]}" -eq 4
caddy_v="${BASH_REMATCH[1]:-}" route53_v="${BASH_REMATCH[2]:-}"
l4_v="${BASH_REMATCH[3]:-}"

run bash "$script" --out "$work/build"
check "build exits 0" test "$rc" -eq 0
bin="$work/build/caddy"
check "build writes the binary" test -x "$bin"
check "binary is linux amd64" grep -q 'ELF 64-bit.*x86-64' <(file "$bin")
info="$(go version -m "$bin" 2>&1 | awk '{print $1, $2, $3}' || true)"
for dep in "github.com/caddyserver/caddy/v2 $caddy_v" \
           "github.com/caddy-dns/route53 $route53_v" \
           "github.com/mholt/caddy-l4 $l4_v"; do
  check "binary has $dep" grep -qxF "dep $dep" <<<"$info"
done
check "checksum file verifies" \
  bash -c "cd '$work/build' && { sha256sum -c caddy.sha256 ||
    shasum -a 256 -c caddy.sha256; } >/dev/null"

run bash "$script" --verify "$bin"
check "verify accepts the built binary" test "$rc" -eq 0

cp "$(go env GOROOT)/bin/gofmt" "$work/gofmt"
run bash "$script" --verify "$work/gofmt"
check "verify refuses another Go binary" test "$rc" -eq 1
check "verify names a missing pin" says err "github.com/mholt/caddy-l4 $l4_v"

run bash "$script" --arch riscv64 --out "$work/riscv"
check "unsupported arch is a usage error" test "$rc" -eq 2
check "unsupported arch is named" says err "unsupported --arch: riscv64"
check "unsupported arch builds nothing" test ! -e "$work/riscv"

run bash "$script" --arch arm64 --out "$work/arm64"
check "arm64 build exits 0" test "$rc" -eq 0
check "arm64 binary is linux arm64" \
  grep -q 'ELF 64-bit.*aarch64' <(file "$work/arm64/caddy")
check "arm64 binary has caddy-l4 $l4_v" grep -qxF "dep github.com/mholt/caddy-l4 $l4_v" \
  <(go version -m "$work/arm64/caddy" 2>&1 | awk '{print $1, $2, $3}')

run bash "$script" --arch arm64 --verify "$work/arm64/caddy"
check "verify with the same arch accepts it" test "$rc" -eq 0

run bash "$script" --verify "$work/arm64/caddy"
check "verify for amd64 refuses an arm64 binary" test "$rc" -eq 1
check "verify names the wrong arch" says err "build GOARCH=amd64"

exit "$failed"
