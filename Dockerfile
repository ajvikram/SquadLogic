# SquadLogic — multi-stage build for server/CLI mode (headless, no Wails/WebKit).
# Usage:
#   docker build -t squadlogic .
#   docker run -p 9090:9090 squadlogic --server
#   docker run squadlogic --cli agents

# ---- Build stage ----
FROM golang:1.23-alpine AS builder

RUN apk add --no-cache git

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Build headless binary (no CGO — no Wails desktop / WebKit needed).
# The binary still embeds frontend/dist so the embed directive is satisfied,
# but the desktop window is never opened in --server / --cli mode.
RUN mkdir -p frontend/dist && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /squadlogic .

# ---- Runtime stage ----
FROM alpine:3.20

RUN apk add --no-cache ca-certificates git kubectl

COPY --from=builder /squadlogic /usr/local/bin/squadlogic

EXPOSE 9090

ENTRYPOINT ["squadlogic"]
CMD ["--server"]
