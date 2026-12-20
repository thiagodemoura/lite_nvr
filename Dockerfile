# 1) Frontend React -> web/dist
FROM node:24-alpine AS web
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

# 2) Binário Go com o frontend embutido e o SQLite estático (CGO + musl)
FROM golang:1.24-alpine AS build
RUN apk add --no-cache build-base
WORKDIR /src
COPY backend/go.mod backend/go.sum* ./
COPY backend/*.go backend/openapi.yaml ./
COPY backend/web/docs.html ./web/
COPY --from=web /src/backend/web/dist ./web/dist
RUN go mod tidy && go mod download
ARG COMMIT=""
RUN CGO_ENABLED=1 go build -trimpath -tags "sqlite_omit_load_extension osusergo netgo" \
      -ldflags="-s -w -extldflags '-static' -X main.commit=${COMMIT}" -o /litenvr .

# 3) Imagem final: Alpine + FFmpeg
FROM alpine:3.21
RUN apk add --no-cache ffmpeg tzdata ca-certificates \
 && adduser -D -u 1000 litenvr \
 && mkdir -p /data /recordings /config && chown litenvr /data /recordings
COPY --from=build /litenvr /usr/local/bin/litenvr
ENV TZ=America/Fortaleza LITENVR_CONFIG=/config/config.json
USER 1000
VOLUME ["/data", "/recordings"]
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["litenvr"]
