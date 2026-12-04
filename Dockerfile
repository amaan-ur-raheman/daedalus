# Build stage
FROM golang:1.26-alpine AS builder

# mattn/go-sqlite3 needs CGO
RUN apk add --no-cache gcc musl-dev

# Keep the repo layout: services/daedalus/go.mod replaces anvil with ../../anvil
WORKDIR /src
COPY anvil ./anvil
COPY services/daedalus/go.mod services/daedalus/go.sum ./services/daedalus/
WORKDIR /src/services/daedalus
RUN go mod download

COPY services/daedalus ./
RUN CGO_ENABLED=1 GOOS=linux go build -o /daedalus ./cmd/daedalus/

# Runtime stage
FROM alpine:3.19

RUN apk add --no-cache ca-certificates sqlite

COPY --from=builder /daedalus /usr/local/bin/daedalus
RUN mkdir -p /data

EXPOSE 8377

# Read by config.applyEnv
ENV DAEDALUS_DB_PATH=/data/daedalus.db
ENV DAEDALUS_HOST=0.0.0.0
ENV DAEDALUS_PORT=8377

ENTRYPOINT ["daedalus"]
CMD ["serve"]
