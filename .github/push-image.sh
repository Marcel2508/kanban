#!/usr/bin/env bash
# Builds the Docker image for linux/amd64 + linux/arm64 and pushes it to ghcr.io/<owner>/<repo>:<tag>.
# Usage (in a GitHub Actions job with packages: write): .github/push-image.sh <tag>
# Env: GITHUB_TOKEN (ghcr.io login); VERSION (shown in the app; default: git describe, e.g. v1.2.0-3-gabc1234,
# which needs the tags in the checkout: fetch-depth 0).
#
# Also fit for a persistent self-hosted runner: the buildx builder is reused, QEMU is only installed when the
# builder lacks arm64, and the registry login is removed again (the job token also expires with the job).
# A runner that reaches Docker through DOCKER_HOST with TLS (docker:dind) gets a Docker context for it: buildx
# refuses to create a builder from TLS settings in the environment.
set -euo pipefail

tag=${1:?usage: push-image.sh <tag>}
image="ghcr.io/$(tr '[:upper:]' '[:lower:]' <<<"$GITHUB_REPOSITORY")"   # registry names are lower case
source_url="$GITHUB_SERVER_URL/$GITHUB_REPOSITORY"
builder=kanban-multi
version=${VERSION:-$(git describe --tags --match 'v[0-9]*' --always 2>/dev/null || true)}

endpoint=()
if [ -n "${DOCKER_HOST:-}" ]; then
  spec="host=$DOCKER_HOST"
  if [ -n "${DOCKER_TLS_VERIFY:-}" ] || [ -n "${DOCKER_CERT_PATH:-}" ]; then
    certs=${DOCKER_CERT_PATH:-$HOME/.docker}
    spec="$spec,ca=$certs/ca.pem,cert=$certs/cert.pem,key=$certs/key.pem"
  fi
  # Created or refreshed on every run: a context keeps a copy of the certificates, which dind renews.
  if docker context inspect kanban-ci >/dev/null 2>&1; then
    docker context update kanban-ci --docker "$spec" >/dev/null
  else
    docker context create kanban-ci --docker "$spec" >/dev/null
  fi
  endpoint=(kanban-ci)
fi

docker buildx inspect "$builder" >/dev/null 2>&1 || docker buildx create --name "$builder" ${endpoint[@]+"${endpoint[@]}"} >/dev/null
platforms=$(docker buildx inspect "$builder" --bootstrap)
if ! grep -q 'linux/arm64' <<<"$platforms"; then
  docker run --privileged --rm tonistiigi/binfmt --install arm64 >/dev/null
fi

trap 'docker logout ghcr.io >/dev/null 2>&1 || true' EXIT
echo "$GITHUB_TOKEN" | docker login ghcr.io -u "$GITHUB_ACTOR" --password-stdin
docker buildx build --builder "$builder" --pull --push \
  --platform linux/amd64,linux/arm64 \
  --build-arg VERSION="$version" --build-arg SOURCE_URL="$source_url" \
  --label org.opencontainers.image.source="$source_url" \
  --label org.opencontainers.image.revision="$GITHUB_SHA" \
  --label org.opencontainers.image.licenses=AGPL-3.0-or-later \
  -t "$image:$tag" .
echo "pushed $image:$tag"
