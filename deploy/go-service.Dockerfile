# Imagen de un servicio Go. Se construye desde la raíz del repositorio:
#   docker build -f deploy/go-service.Dockerfile --build-arg SERVICE=engine .
FROM golang:1.24-alpine AS build
ARG SERVICE
WORKDIR /src
COPY pkg ./pkg
COPY services/${SERVICE} ./services/${SERVICE}
WORKDIR /src/services/${SERVICE}
# Con una carpeta vendor (builds sin red), se usa esa; si no, se descargan los módulos.
RUN if [ ! -d vendor ]; then go mod download; fi && \
    CGO_ENABLED=0 go build -trimpath -tags timetzdata -ldflags="-s -w" -o /out/service ./cmd/${SERVICE}

FROM alpine:3.21
RUN adduser -D -u 10001 botear
USER botear
COPY --from=build /out/service /usr/local/bin/service
ENTRYPOINT ["/usr/local/bin/service"]
