FROM golang:1.27-alpine AS build
ENV GOPROXY=https://goproxy.cn,direct CGO_ENABLED=0
WORKDIR /src
COPY capabilities/voice capabilities/voice
WORKDIR /src/capabilities/voice
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    GOMAXPROCS=2 go build -trimpath -o /voice-gateway ./cmd/voice-gateway

FROM alpine:3.22
RUN apk add --no-cache tzdata ca-certificates wget
COPY --from=build /voice-gateway /usr/local/bin/voice-gateway
USER nobody
ENTRYPOINT ["voice-gateway"]
