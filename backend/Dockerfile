FROM golang:1.26-alpine AS builder
# Copy entire project (includes knowledge-graph.config.json at root)
COPY . /app
WORKDIR /app/backend
RUN go mod download
RUN go build -ldflags="-s -w" -o /app/server ./cmd/server
RUN go build -ldflags="-s -w" -o /app/worker ./cmd/worker
RUN go build -ldflags="-s -w" -o /app/seed ./scripts/seed.go
RUN go build -ldflags="-s -w" -o /app/test-seed ./cmd/seed
RUN go build -ldflags="-s -w" -o /app/cli ./cmd/cli
RUN go build -ldflags="-s -w" -o /app/embed-recompute ./cmd/embed-recompute
RUN go build -ldflags="-s -w" -o /app/keyword-recompute ./cmd/keyword-recompute
RUN go build -ldflags="-s -w" -o /app/gamma-links-regenerate ./cmd/gamma-links-regenerate
RUN go build -ldflags="-s -w" -o /app/nlp-artifacts-recompute ./cmd/nlp-artifacts-recompute

FROM alpine:3.19 AS base
RUN apk --no-cache add ca-certificates curl wget postgresql16-client gzip
WORKDIR /root/

FROM base AS server
COPY --from=builder /app/server .
COPY --from=builder /app/test-seed .
COPY --from=builder /app/backend/migrations ./migrations
COPY --from=builder /app/backend/openAPI.yaml ./openAPI.yaml
COPY --from=builder /app/knowledge-graph.config.json ./knowledge-graph.config.json
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --retries=5 --start-period=10s \
  CMD wget -q -O- http://localhost:8080/health || exit 1
CMD ["./server"]

FROM base AS worker
# mongodb-tools: the event-driven backup also archives MongoDB (BACKUP-4).
RUN apk --no-cache add mongodb-tools
COPY --from=builder /app/worker .
COPY --from=builder /app/knowledge-graph.config.json ./knowledge-graph.config.json
CMD ["./worker"]

FROM base AS seed
COPY --from=builder /app/seed .
COPY --from=builder /app/knowledge-graph.config.json ./knowledge-graph.config.json
CMD ["./seed"]

FROM base AS cli
COPY --from=builder /app/cli .
COPY --from=builder /app/embed-recompute .
COPY --from=builder /app/keyword-recompute .
COPY --from=builder /app/gamma-links-regenerate .
COPY --from=builder /app/nlp-artifacts-recompute .
COPY --from=builder /app/knowledge-graph.config.json ./knowledge-graph.config.json
CMD ["./cli"]