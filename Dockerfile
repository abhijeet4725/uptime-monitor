# Stage 1: Build the Go binary
FROM golang:1.27-alpine AS builder

WORKDIR /src

# Download dependencies first so Docker caches this layer
COPY go.mod go.sum ./
RUN go mod download

# Copy the rest of the source code and build a static Linux binary
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/server ./cmd/server

# Stage 2: Minimal runtime image
FROM alpine:3

# Install root CA certificates so HTTPS monitor checks can verify TLS
RUN apk add --no-cache ca-certificates

# Create a non-root user and group
RUN addgroup -S app && adduser -S -G app app

# Keep working directory at / so relative "migrations" path resolves to /migrations
WORKDIR /

COPY --from=builder /out/server /server
COPY migrations /migrations
COPY web /web

USER app

EXPOSE 8080

CMD ["/server"]
