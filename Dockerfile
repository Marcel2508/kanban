# Optional build arguments:
#   VERSION     shown in the app and by `kanban version`: the release tag (v1.2.0) or `git describe` output
#               (v1.2.0-3-gabc1234); the build context has no .git, so CI passes it
#   SOURCE_URL  where this build's source code is published (AGPL §13 "Source code" link)

# ---- frontend ----
FROM node:24-alpine3.24 AS web
ARG VERSION=""
ARG SOURCE_URL=""
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN APP_VERSION="${VERSION#v}" VITE_SOURCE_URL="$SOURCE_URL" npm run build

# ---- backend (embeds the frontend build) ----
FROM golang:1.27-alpine3.24 AS build
ARG VERSION=""
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN rm -rf web/dist && mkdir -p web/dist
COPY --from=web /src/frontend/dist/ ./web/dist/
RUN CGO_ENABLED=0 go build -trimpath \
      -ldflags="-s -w -X kanban/internal/app.version=${VERSION:-dev}" -o /out/kanban ./cmd/kanban

# ---- runtime ----
FROM alpine:3.24
RUN apk add --no-cache ca-certificates tzdata \
 && adduser -D -H -u 1000 app \
 && mkdir -p /data && chown app:app /data
COPY --from=build /out/kanban /usr/local/bin/kanban
USER app
ENV DATA_DIR=/data PORT=8080
EXPOSE 8080
VOLUME /data
HEALTHCHECK --interval=30s --timeout=3s CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1
ENTRYPOINT ["/usr/local/bin/kanban"]
