# syntax=docker/dockerfile:1.6

FROM golang:1.25-alpine AS builder
WORKDIR /src
RUN apk add --no-cache git ca-certificates tzdata
ENV CGO_ENABLED=0
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags="-s -w -X github.com/gauravpatil97886/fluxprobe/cmd.Version=$(cat VERSION 2>/dev/null || echo docker)" \
    -o /out/fluxprobe ./

FROM alpine:3.19
RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -S flux && adduser -S flux -G flux
WORKDIR /home/flux
COPY --from=builder /out/fluxprobe /usr/local/bin/fluxprobe
USER flux
ENV FLUXPROBE_DB=/data/fluxprobe.db \
    FLUXPROBE_LOG=/data/fluxprobe.log
VOLUME ["/data"]
ENTRYPOINT ["fluxprobe"]
CMD ["run"]
