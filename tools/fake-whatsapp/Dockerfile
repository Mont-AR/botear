FROM golang:1.24-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/fake-whatsapp .

FROM alpine:3.21
RUN adduser -D -u 10001 botear
USER botear
COPY --from=build /out/fake-whatsapp /usr/local/bin/fake-whatsapp
ENTRYPOINT ["/usr/local/bin/fake-whatsapp"]
