# ---- frontend ----
FROM node:24-alpine3.24 AS web
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

# ---- backend (embeds the frontend build) ----
FROM golang:1.27-alpine3.24 AS build
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN rm -rf web/dist && mkdir -p web/dist
COPY --from=web /src/frontend/dist/ ./web/dist/
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/kanban ./cmd/kanban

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
