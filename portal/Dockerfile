# syntax=docker/dockerfile:1

# ==============================================================================
# Stage 1: Build static Astro + Starlight frontend
# ==============================================================================
FROM node:22-alpine AS ui-builder
WORKDIR /build

# Install dependencies first for Docker layer caching
COPY portal/ui/package.json portal/ui/package-lock.json ./portal/ui/
RUN npm --prefix portal/ui ci

# Copy root documentation (for Starlight) and Astro source
COPY docs ./docs
COPY portal/ui ./portal/ui

# Outputs static HTML/JS/CSS into /build/portal/ui/dist
RUN npm --prefix portal/ui run build


# ==============================================================================
# Stage 2: Compile static Go binary with embedded Astro assets
# ==============================================================================
FROM golang:1.25-alpine AS go-builder
WORKDIR /src

# Cache Go module downloads
COPY portal/go.mod portal/go.sum ./
RUN go mod download

# Copy Go backend source and inject compiled Astro assets into embed path
COPY portal/cmd ./cmd
COPY portal/internal ./internal
COPY --from=ui-builder /build/portal/ui/dist ./internal/ui/dist

# Build a statically linked, stripped Linux binary (zero C dependencies)
ARG TARGETOS=linux
ARG TARGETARCH=amd64
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/portal ./cmd/server


# ==============================================================================
# Stage 3: Minimal Kubernetes-native runtime (Distroless, non-root, ~25 MB)
# ==============================================================================
FROM gcr.io/distroless/static-debian12:nonroot

WORKDIR /
COPY --from=go-builder /out/portal /portal

# Non-privileged port for Kubernetes Restricted Pod Security Standards
EXPOSE 8080

# Runs as UID 65532 (nonroot) by default
USER nonroot:nonroot

ENTRYPOINT ["/portal"]