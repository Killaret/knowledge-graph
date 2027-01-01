# Docker Deployment Guide

## Overview

Knowledge Graph uses Docker Compose for containerization with microservices architecture.

## Services

### Core Services

| Service | Container | Port | Description |
|---------|-----------|------|-------------|
| Frontend | kg-frontend | — (via nginx :18081) | SvelteKit production build (adapter-node); 5173 is the `npm run dev` Vite port, not this container |
| Backend | kg-backend | 9000 (127.0.0.1) | Go API server (Gin + GORM) |
| Graph Service | kg-graph-service | 9091 (HTTP), 9090 (gRPC) | Graph layout/delta service (Go); gRPC listener has no in-repo clients yet |
| Nginx | kg-nginx | 18080, 18081 | API gateway & reverse proxy |
| Worker | kg-worker | - | Background worker for async tasks |

### Data Services

| Service | Container | Port | Description |
|---------|-----------|------|-------------|
| PostgreSQL | kg-postgres | 127.0.0.1:15432 | pgvector for semantic search |
| Redis | kg-redis | 16379 (127.0.0.1) | Cache & job queue |
| MongoDB | kg-mongo | 127.0.0.1:27017 | Drafts storage |
| NLP | kg-nlp | 127.0.0.1:5000 | Embeddings service (Python/FastAPI) |

## Quick Start

### Dev Stack

```bash
# Start all services
docker-compose up -d postgres redis backend graph-service frontend nginx worker nlp

# Start essential services only
docker-compose up -d postgres redis backend graph-service frontend nginx

# Check service health
docker-compose ps
docker logs kg-backend
docker logs kg-nginx
```

### Personal Stack

```bash
# Start personal instance (different ports)
docker-compose -f docker-compose.personal.yml up -d

# Personal ports:
# Backend direct: 18085
# API Gateway: 18082
# Frontend Gateway: 18084
# Graph Service: 9092
```

## Architecture

### Proxy Configuration

**Nginx API Gateway (port 18080):**

```
Frontend (5173) → Nginx (18080) → Backend (8080)
                          → Graph Service (9091)
```

**Nginx Configuration:**

```nginx
location /api/ {
    proxy_pass http://backend:8080;
}

location /graph-service/ {
    rewrite ^/graph-service(/.*)$ $1 break;
    proxy_pass http://graph-service:9091;
}
```

**Frontend Configuration:**

- Dev mode: Vite proxy in `vite.config.ts`
- Production: Nginx proxy (adapter-node + hooks.server.ts)

### Service Dependencies

```
postgres, redis (healthy) ──► backend (healthy)
postgres, redis (healthy) ──► graph-service (healthy)
backend (healthy) ──► nginx (healthy)
graph-service (healthy) ──► nginx (healthy)
backend, graph-service (healthy) ──► frontend (healthy)
```

## Environment Variables

### Backend (.env)

```bash
JWT_SECRET=your-dev-jwt-secret
DATABASE_URL=postgresql://kb_user:kb_password@postgres:5432/knowledge_base?sslmode=disable
REDIS_URL=redis:6379
NLP_SERVICE_URL=http://nlp:5000
NLP_INTERNAL_TOKEN=<random shared secret>
GRAPH_SERVICE_URL=http://graph-service:9091
SKIP_AUTH=false
```

`NLP_INTERNAL_TOKEN` is required whenever the NLP service is used. Backend, worker, CLI commands, and the NLP container must receive the same value; dev and production have no committed default. Data-service ports in dev/personal are loopback-only so host tools (`psql`, `mongosh`, `curl`) still work without listening on LAN interfaces. In `docker-compose.deploy.yml` PostgreSQL, MongoDB, and NLP are not published on the host at all.

### Graph Service (.env)

```bash
POSTGRES_URL=postgresql://kb_user:kb_password@postgres:5432/knowledge_base?sslmode=disable
REDIS_URL=redis:6379
EVENT_CHANNEL=graph:events
GRAPH_FULL_LIMIT=500
```

### Frontend (.env)

```bash
VITE_API_URL=http://localhost:18080
VITE_GRAPH_SERVICE_URL=http://localhost:18080/graph-service
ARGOS_TOKEN=<your-argos-token>  # set via env / GitHub secret
```

### PostgreSQL passwords

Dev/personal `postgres` services load `env_file: .env`. The passwords in `.env` must match the passwords used when the volumes were initialized:

```env
POSTGRES_PASSWORD=<password for postgres_data volume>
PERSONAL_POSTGRES_PASSWORD=<password for pgdata_personal volume>
```

If the volume was initialized with the example values, use `change_me_in_production` and `change_me_personal` respectively. Mismatched passwords cause `password authentication failed` in backend logs.

## Health Checks

### Individual Services

```bash
# Backend
curl http://localhost:9000/health
# Backend /health checks Postgres, Redis, and NLP concurrently with a shared
# 2-second budget. NLP is optional: a hanging NLP is reported unhealthy without
# consuming the 5-second Docker healthcheck timeout.

# Graph Service
curl http://localhost:9091/health

# Nginx Gateway
curl http://localhost:18080/health
```

### Through Nginx Proxy

```bash
# Backend API
curl http://localhost:18080/api/v1/notes

# Graph Service API
curl http://localhost:18080/graph-service/api/v1/graph/full

# Full graph data
curl http://localhost:18080/api/v1/graph/public
```

## Troubleshooting

### Container Won't Start

```bash
# Check container logs
docker logs kg-backend
docker logs kg-graph-service
docker logs kg-nginx

# Restart specific service
docker-compose restart backend
docker-compose restart graph-service
```

### Port Conflicts

```bash
# Check what's using the port
netstat -ano | findstr :18080
netstat -ano | findstr :5173

# Kill process on port (Windows)
taskkill /PID <pid> /F
```

### Nginx Proxy Issues

```bash
# Check nginx logs
docker logs kg-nginx --tail 50

# Test nginx config
docker exec kg-nginx nginx -t

# Reload nginx
docker-compose restart nginx
```

### Database Connection Issues

```bash
# Check postgres health
docker exec kg-postgres pg_isready -U kb_user

# Connect to postgres
docker exec -it kg-postgres psql -U kb_user -d knowledge_base

# Check redis health
docker exec kg-redis redis-cli ping
```

### NLP compute endpoint returns 401

Since SEC-ACCESS-1 the compute endpoints `/extract_keywords`, `/embed`, `/normalize`, and `/similarity` require `X-Internal-Auth`. `/health` remains open for health checks. If direct diagnostics are needed on the test stack, use the non-secret test value:

```bash
curl -s -o /dev/null -w '%{http_code}\n' \
  -H 'Content-Type: application/json' \
  -H 'X-Internal-Auth: test-nlp-internal-token' \
  -d '{"text":"diagnostic text"}' \
  http://127.0.0.1:15002/embed
```

A missing or blank `NLP_INTERNAL_TOKEN` is not repaired by restarting alone: the NLP service intentionally refuses startup. Set the same random value for NLP, backend, worker, and CLI in `.env`.

### Multiple Stacks Running Simultaneously

Running dev, personal, and test stacks at the same time causes Docker instability, port/resource conflicts, and flaky health checks. During E2E/BDD/regression, stop dev and personal stacks:

```bash
docker compose down
docker compose -f docker-compose.personal.yml down
docker compose -f docker-compose.test.yml up -d
```

### PostgreSQL Password Mismatch

If backend logs show `password authentication failed for user "kb_user"` or `"personal"`, the `.env` `POSTGRES_PASSWORD` / `PERSONAL_POSTGRES_PASSWORD` does not match the password stored in the existing `postgres_data` / `pgdata_personal` volume. Align `.env` with the volume's original password (or reset the volume with `docker compose down -v`, which deletes data).

### Windows `localhost` Resolves to `::1`

On Windows, Docker Desktop binds published ports to `127.0.0.1`, but Node/Playwright resolves `localhost` to `::1` first. This causes `ECONNREFUSED ::1:18083` in tests. Use `http://127.0.0.1:3002` / `http://127.0.0.1:18083` or rebuild the test frontend with `VITE_API_URL=http://127.0.0.1:18083`.

## Stopping Services

```bash
# Stop all services
docker-compose down

# Stop specific service
docker-compose stop backend
docker-compose stop frontend

# Remove volumes (⚠️ deletes data)
docker-compose down -v
```

## Personal Stack

The personal stack uses different ports to avoid conflicts:

| Service | Dev Stack | Personal Stack |
|---------|-----------|---------------|
| Backend direct | 9000 | 18085 |
| Nginx API | 18080 | 18082 |
| Nginx frontend | 18081 | 18084 |
| Graph Service | 9091 | 9092 |
| Frontend | — (nginx 18081; `npm run dev` uses 5173) | 3001 |
| PostgreSQL | 127.0.0.1:15432 | 127.0.0.1:5433 |
| Redis | 127.0.0.1:16379 | 127.0.0.1:16380 |
| MongoDB | 127.0.0.1:27017 | 127.0.0.1:27018 |

## Monitoring

### Container Resource Usage

```bash
# Check resource usage
docker stats

# Check specific container
docker stats kg-backend
docker stats kg-graph-service
```

### Logs

```bash
# Follow logs
docker-compose logs -f backend
docker-compose logs -f graph-service

# Get last 100 lines
docker-compose logs --tail=100 backend
```

## Building Images

```bash
# Build all images
docker-compose build

# Build specific service
docker-compose build backend
docker-compose build frontend
docker-compose build graph-service

# Build without cache
docker-compose build --no-cache
```

## Production Deployment

### Security Considerations

- Use strong passwords in production
- Change default ports in production
- Use HTTPS/TLS in production
- Configure proper CORS origins via environment variables
- Enable rate limiting in production

### CORS Configuration

**Environment Variables:**
- `CORS_ALLOWED_ORIGINS` - Comma-separated list of allowed origins (e.g., `https://example.com,https://app.example.com`)
- `CORS_ALLOWED_METHODS` - Allowed HTTP methods (default: `GET,POST,PUT,DELETE,OPTIONS`)
- `CORS_ALLOWED_HEADERS` - Allowed headers (default: `Content-Type,Authorization`)
- `CORS_MAX_AGE` - Preflight cache duration in seconds (default: `86400`)

**Example docker-compose.yml:**
```yaml
backend:
  environment:
    - CORS_ALLOWED_ORIGINS=https://example.com,https://app.example.com
    - CORS_ALLOWED_METHODS=GET,POST,PUT,DELETE,OPTIONS
    - CORS_ALLOWED_HEADERS=Content-Type,Authorization
    - CORS_MAX_AGE=86400
```

**Important:** Never use `*` as CORS origin in production. Always specify exact origins.

### Scaling

```bash
# Scale backend (workers)
docker-compose up -d --scale backend=3

# Scale graph service
docker-compose up -d --scale graph-service=2
```