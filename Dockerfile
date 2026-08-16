# syntax=docker/dockerfile:1

FROM golang:1.24-alpine AS build
WORKDIR /src

COPY go.mod ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/requanta ./cmd/requanta

FROM alpine:3.21
RUN addgroup -S requanta && adduser -S requanta -G requanta
WORKDIR /app
COPY --from=build /out/requanta /usr/local/bin/requanta
RUN mkdir -p /app/data && chown -R requanta:requanta /app/data

USER requanta
ENV REQUANTA_ADDR=:8080 \
    REQUANTA_DATA_FILE=/app/data/requanta.json
EXPOSE 8080
ENTRYPOINT ["requanta"]

