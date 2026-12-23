FROM golang:1.26-alpine AS builder
WORKDIR /src

RUN apk add --no-cache ca-certificates tzdata

COPY backend/go.mod backend/go.sum ./backend/
WORKDIR /src/backend
RUN go mod download

COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/sdlc-server ./cmd/server

FROM alpine:3.21
RUN apk add --no-cache ca-certificates wget tzdata \
  && addgroup -S appgroup \
  && adduser -S -G appgroup appuser

WORKDIR /app
COPY --from=builder /out/sdlc-server /usr/local/bin/sdlc-server
COPY --chown=appuser:appgroup seed/mock_directory.yaml /app/seed/mock_directory.yaml
COPY --chown=appuser:appgroup policy/gate-signoff-matrix.yaml /app/policy/gate-signoff-matrix.yaml

USER appuser
EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/sdlc-server"]
