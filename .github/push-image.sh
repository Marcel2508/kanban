#!/usr/bin/env bash
# Builds the Docker image for linux/amd64 + linux/arm64 and pushes it to ghcr.io/<owner>/<repo>:<tag>.
# Usage (in a GitHub Actions job with packages: write): .github/push-image.sh <tag>
# Optional env: VERSION (release tag, shown in the app), GITHUB_TOKEN (ghcr.io login).
set -euo pipefail

tag=${1:?usage: push-image.sh <tag>}
image="ghcr.io/${GITHUB_REPOSITORY,,}"
source_url="$GITHUB_SERVER_URL/$GITHUB_REPOSITORY"

docker run --privileged --rm tonistiigi/binfmt --install arm64 >/dev/null
docker buildx create --use --name multi >/dev/null
echo "$GITHUB_TOKEN" | docker login ghcr.io -u "$GITHUB_ACTOR" --password-stdin

docker buildx build --pull --push \
  --platform linux/amd64,linux/arm64 \
  --build-arg VERSION="${VERSION:-}" --build-arg SOURCE_URL="$source_url" \
  --label org.opencontainers.image.source="$source_url" \
  --label org.opencontainers.image.revision="$GITHUB_SHA" \
  --label org.opencontainers.image.licenses=AGPL-3.0-or-later \
  -t "$image:$tag" .
echo "pushed $image:$tag"
