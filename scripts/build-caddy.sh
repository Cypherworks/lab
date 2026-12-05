#!/usr/bin/env bash
# Build Caddy with the Route53 DNS module and caddy-l4 at pinned versions, in
# a digest-pinned builder image, for linux. The caddy-release workflow runs
# it on a caddy-v* tag; run it locally to reproduce or check a release.
# It replaces caddyserver.com's download API, which builds whatever the
# plugins' code is that day and can refuse a build outright.
#
# Usage:
#   ./build-caddy.sh --out <dir>         build <dir>/caddy and caddy.sha256
#   ./build-caddy.sh --verify <binary>   check a binary carries the pins
#   ./build-caddy.sh --release-tag       print the release tag for the pins
#
#   --out   created if missing; must be empty. The build checks its own
#           binary as --verify does before writing the checksum.
#   --arch  amd64 (the default, which releases carry) or arm64, for --out
#           and --verify, so an arm64 Docker host can run what it built.
#
# To bump a version, edit the pins below, run this, then tag the commit with
# the new --release-tag. Exit 1 if the build or the check fails, 2 on usage
# errors. Full build output goes to a temp file named on failure.
# Needs: docker.
set -euo pipefail

caddy_version=v2.11.9
route53_version=v1.6.3
l4_version=v0.1.3
# caddy:2.11.9-builder, the multi-arch index, so it runs natively anywhere.
builder_image=caddy@sha256:cda07fe9d82728c7ac44d844306d435e98131423dc7b114f05a8a8ecfff94707

die() { echo "error: $*" >&2; exit 2; }

mode="" target="" arch=amd64
while [ $# -gt 0 ]; do
  case "$1" in
    --out)         mode=out; target="${2:-}"; shift 2 ;;
    --verify)      mode=verify; target="${2:-}"; shift 2 ;;
    --arch)        arch="${2:-}"; shift 2 ;;
    --release-tag) mode=tag; shift ;;
    -h|--help) sed -n '2,21p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) die "unknown option: $1" ;;
  esac
done
[ -n "$mode" ] || die "give --out, --verify or --release-tag"
case "$arch" in amd64|arm64) ;; *) die "unsupported --arch: $arch" ;; esac

if [ "$mode" = tag ]; then
  echo "caddy-${caddy_version}-route53-${route53_version}-l4-${l4_version}"
  exit 0
fi
[ -n "$target" ] || die "--$mode needs a path"
command -v docker >/dev/null || die "docker is not installed"

# Fail unless the binary's embedded build info shows every pin.
verify() {
  local dir name info want missing=0
  dir="$(cd "$(dirname "$1")" && pwd)" name="$(basename "$1")"
  if ! info="$(docker run --rm -v "$dir:/b:ro" "$builder_image" \
      go version -m "/b/$name" 2>&1)"; then
    echo "error: can't read build info from $1: $info" >&2
    return 1
  fi
  info="$(awk '{print $1, $2, $3}' <<<"$info" | sed 's/ *$//')"
  for want in "dep github.com/caddyserver/caddy/v2 $caddy_version" \
              "dep github.com/caddy-dns/route53 $route53_version" \
              "dep github.com/mholt/caddy-l4 $l4_version" \
              "build GOOS=linux" "build GOARCH=$arch"; do
    if ! grep -qxF "$want" <<<"$info"; then
      echo "error: $1 lacks: $want" >&2
      missing=1
    fi
  done
  return "$missing"
}

if [ "$mode" = verify ]; then
  [ -f "$target" ] || die "$target is not a file"
  verify "$target" || exit 1
  echo "ok    $target carries the pins"
  exit 0
fi

mkdir -p "$target"
[ -z "$(ls -A "$target")" ] || die "$target is not empty"
out="$(cd "$target" && pwd)"
log="$(mktemp "${TMPDIR:-/tmp}/build-caddy.XXXXXX")"

echo "building caddy $caddy_version for $arch" \
  "(route53 $route53_version, l4 $l4_version)"
# No setcap: a mounted dir can't hold it, and systemd grants the capability.
if ! docker run --rm -e GOOS=linux -e GOARCH="$arch" -e XCADDY_SETCAP=0 \
    -v "$out:/out" \
    "$builder_image" xcaddy build "$caddy_version" \
    --with "github.com/caddy-dns/route53@$route53_version" \
    --with "github.com/mholt/caddy-l4@$l4_version" \
    --output /out/caddy >"$log" 2>&1; then
  echo "error: build failed; last lines of $log:" >&2
  tail -n 20 "$log" >&2
  rm -f "$out/caddy"
  exit 1
fi
verify "$out/caddy" || exit 1
docker run --rm -v "$out:/out" -w /out "$builder_image" sha256sum caddy \
  >"$out/caddy.sha256"
rm -f "$log"
cat "$out/caddy.sha256"
