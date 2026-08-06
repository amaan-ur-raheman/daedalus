# Build stage
FROM golang:1.24-alpine AS builder

RUN apk add --no-cache git

WORKDIR /app

# Copy go mod files
COPY services/daedalus/go.mod services/daedalus/go.sum ./
RUN go mod download

# Copy source
COPY services/daedalus/ ./

# Build
RUN CGO_ENABLED=1 GOOS=linux go build -o /daedalus ./cmd/daedalus/

# Runtime stage
FROM alpine:3.19

RUN apk add --no-cache ca-certificates sqlite

WORKDIR /app

# Copy binary
COPY --from=builder /daedalus /usr/local/bin/daedalus

# Create data directory
RUN mkdir -p /data

# Expose ports
EXPOSE 8377

# Default config
ENV DAEDALUS_DB_PATH=/data/daedalus.db
ENV DAEDALUS_HOST=0.0.0.0
ENV DAEDALUS_PORT=8377

ENTRYPOINT ["daedalus"]
CMD ["serve"]
