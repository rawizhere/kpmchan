# syntax=docker/dockerfile:1

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go tool templ generate && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /chan ./cmd/chan

FROM alpine:3.24
RUN apk upgrade --no-cache && apk add --no-cache ca-certificates ffmpeg lottieconverter \
    && adduser -D -H -u 10001 chan && install -d -o chan -g chan /data
COPY --from=build /chan /usr/local/bin/chan
USER chan
ENV DATA_DIR=/data
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s CMD wget -qO /dev/null http://127.0.0.1:8080/healthz
ENTRYPOINT ["chan"]
