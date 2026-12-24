FROM golang:1.24-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/e2e .

FROM alpine:3.21
RUN adduser -D -u 10001 botear
USER botear
COPY --from=build /out/e2e /usr/local/bin/e2e
ENTRYPOINT ["/usr/local/bin/e2e"]
