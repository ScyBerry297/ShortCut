# syntax=docker/dockerfile:1

# ---- 1. Frontend ----
FROM node:22-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

# ---- 2. Go binaries (static, no cgo) ----
FROM golang:1.24-alpine AS gobuild
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/preprocess ./cmd/preprocess

# ---- 3. Minimal runtime image ----
# distroless/static has no shell or package manager; :nonroot runs as UID 65532.
FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=gobuild /out/server /out/preprocess /app/
COPY --from=web /web/dist /app/web
# Graph and CH files are not baked in: mount a directory at /data that holds
# region.graph and region.ch (see README), or override the flags below.
VOLUME ["/data"]
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/app/server"]
CMD ["-graph", "/data/region.graph", "-ch", "/data/region.ch", "-static", "/app/web", "-addr", ":8080"]
