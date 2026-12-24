FROM golang:1.24-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/fake-telegram .

FROM alpine:3.21
RUN adduser -D -u 10001 botear
USER botear
COPY --from=build /out/fake-telegram /usr/local/bin/fake-telegram
ENTRYPOINT ["/usr/local/bin/fake-telegram"]
