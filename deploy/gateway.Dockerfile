# Gateway con el frontend compilado. Se construye desde la raíz del repositorio:
#   docker build -f deploy/gateway.Dockerfile .
FROM node:22-alpine AS web
WORKDIR /web
COPY frontend/package.json frontend/package-lock.json ./
# Si ya hay un build en frontend/dist (builds sin red), se usa ese.
ARG WEB_PREBUILT=0
RUN if [ "$WEB_PREBUILT" != 1 ]; then npm ci --no-audit --no-fund; fi
COPY frontend ./
RUN if [ "$WEB_PREBUILT" != 1 ]; then VITE_API_MODE=real npm run build; fi && test -f dist/index.html

FROM golang:1.24-alpine AS build
WORKDIR /src
COPY pkg ./pkg
COPY services/gateway ./services/gateway
WORKDIR /src/services/gateway
RUN if [ ! -d vendor ]; then go mod download; fi && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/gateway ./cmd/gateway

FROM alpine:3.21
RUN adduser -D -u 10001 botear
COPY --from=web /web/dist /srv/web
COPY --from=build /out/gateway /usr/local/bin/gateway
USER botear
ENTRYPOINT ["/usr/local/bin/gateway"]
