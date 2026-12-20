# Build stage
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS builder
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=0.0.0-dev
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS="${TARGETOS:-$(go env GOOS)}" GOARCH="${TARGETARCH:-$(go env GOARCH)}" \
    go build -ldflags="-s -w -X github.com/LumabyteCo/aibutler/internal/cli.Version=${VERSION}" -o aibutler ./main.go

# Runtime stage
FROM alpine:3.25
RUN apk add --no-cache ca-certificates tzdata ffmpeg && \
    addgroup -S aibutler && adduser -S aibutler -G aibutler
WORKDIR /app
COPY --from=builder /app/aibutler /usr/local/bin/aibutler
RUN mkdir -p /data && chown aibutler:aibutler /data
ENV AIBUTLER_DATA=/data \
    AIBUTLER_WEB_BIND=0.0.0.0 \
    AIBUTLER_LOCAL_AUTH=1
USER aibutler
EXPOSE 3377 8081
HEALTHCHECK --interval=30s --timeout=5s --retries=3 CMD wget -q --spider http://localhost:3377/healthz || exit 1
ENTRYPOINT ["aibutler"]
CMD ["run"]
