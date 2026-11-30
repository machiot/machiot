#!/usr/bin/env bash
# Smoke test for deploy/compose.yaml. Run it on Linux, WSL or Git Bash.
# Build the image first:  docker build -t machiotd:dev .
# Usage: deploy/smoke.sh [image] [version]     (defaults: machiotd dev)
set -euo pipefail
export MSYS_NO_PATHCONV=1

here=$(cd "$(dirname "$0")" && pwd)
image=${1:-machiotd}
version=${2:-dev}
project=machiotd-smoke
tmp=$(mktemp -d)

dc() {
  MACHIOT_IMAGE=$image MACHIOT_VERSION=$version FWBUILD_IMAGE=${FWBUILD_IMAGE:-fwbuild-unused} \
    docker compose -f "$here/compose.yaml" --project-directory "$tmp" -p "$project" "$@"
}
fail() { echo "FAIL: $*"; dc logs machiotd || true; exit 1; }
cleanup() { dc down -v >/dev/null 2>&1 || true; rm -rf "$tmp"; }
trap cleanup EXIT

# Throwaway TLS and database secrets, laid out as docs/server/deployment.md describes.
mkdir -p "$tmp/tls" "$tmp/secrets"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 \
  -subj /CN=localhost -keyout "$tmp/tls/privkey.pem" -out "$tmp/tls/fullchain.pem" 2>/dev/null
pw=$(openssl rand -hex 16)
printf '%s' "$pw" >"$tmp/secrets/db_password"
printf 'postgres://machiotd:%s@db:5432/machiotd' "$pw" >"$tmp/secrets/db_url"
# compose also mounts the fwbuild token and the OTA public key; fwbuild itself is not started here.
openssl rand -hex 32 >"$tmp/secrets/fwbuild_token"
openssl ecparam -name prime256v1 -genkey -noout | openssl ec -pubout -out "$tmp/secrets/ota.pub.pem" 2>/dev/null
sed 's#https://iot.example.com#https://localhost:8443#' "$here/machiot.example.yaml" >"$tmp/machiot.yaml"
# ponytail: world-readable throwaway files; production chowns them to 65532 instead.
chmod 0644 "$tmp"/tls/* "$tmp"/secrets/*

dc up -d db machiotd

for i in $(seq 1 60); do
  if curl -skf https://localhost:8443/healthz >/dev/null; then break; fi
  [ "$i" = 60 ] && fail "/healthz never answered 200"
  sleep 1
done

got=$(dc exec -T machiotd machiotd --version) || fail "machiotd --version"
[[ $got == *"machiotd version $version"* ]] || fail "machiotd --version printed: $got"
# Save to a file first: grep -q closing a pipe early would trip pipefail.
curl -sf http://127.0.0.1:9090/metrics -o "$tmp/metrics" || fail "metrics on 127.0.0.1:9090"
grep -q '^go_goroutines' "$tmp/metrics" || fail "no go_goroutines in /metrics"

owner=$(docker run --rm -v "${project}_firmware:/d" alpine stat -c %u:%g /d)
[ "$owner" = 65532:65532 ] || fail "firmware volume owned by $owner, want 65532:65532"

echo PASS
