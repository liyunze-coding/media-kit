# ---- Frontend build ----
FROM node:24-alpine AS frontend
WORKDIR /app/frontend

COPY frontend/package.json frontend/bun.lock ./
RUN npm install

COPY frontend/ ./
RUN npm run build

# ---- Backend build ----
FROM golang:1.26-alpine AS backend
WORKDIR /app/backend

COPY backend/go.mod backend/go.sum ./
RUN go mod download

COPY backend/ ./
COPY backend/internal ./internal
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /app/media-kit .

# ---- Runtime ----
FROM alpine:3.21
RUN apk add --no-cache ca-certificates

WORKDIR /app
COPY --from=backend /app/media-kit ./media-kit
COPY --from=frontend /app/frontend/dist ./frontend/dist

ENV STATIC_DIR=/app/frontend/dist \
    DATABASE_PATH=/app/data/media_kit.db

RUN addgroup -S app \
    && adduser -S app -G app \
    && mkdir -p /app/data \
    && chown -R app:app /app

USER app
EXPOSE 3000

CMD ["/app/media-kit"]
