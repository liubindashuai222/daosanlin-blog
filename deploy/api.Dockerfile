FROM golang:1.26-alpine AS build
WORKDIR /src

COPY backend/go.* ./
RUN go mod download

COPY backend/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

FROM alpine:3.23
RUN addgroup -S -g 10001 blog \
    && adduser -S -D -H -u 10001 -G blog blog \
    && mkdir -p /data/uploads \
    && chown blog:blog /data/uploads
COPY --from=build /out/server /usr/local/bin/blog-server
USER 10001:10001
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/blog-server"]
