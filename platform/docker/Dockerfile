# Images for system 01. Build context: repo root.
# build: compiles and runs the tests · app: every Go service · gateway: Traefik · web: static files
ARG SYSTEM=01-url-shortener

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY platform ./platform
COPY systems ./systems
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ \
    ./platform/cli ./platform/control \
    ./systems/01-url-shortener/services/api ./systems/01-url-shortener/services/worker

FROM alpine:3 AS app
WORKDIR /app
COPY --from=build /out/ /app/
COPY systems/catalog.json /app/systems/catalog.json
USER nobody

FROM traefik:v3.8 AS gateway
ARG SYSTEM
COPY systems/${SYSTEM}/gateway/traefik.yml systems/${SYSTEM}/gateway/dynamic.yml /etc/traefik/

FROM nginx:stable-alpine AS web
ARG SYSTEM
COPY systems/${SYSTEM}/gateway/nginx.conf /etc/nginx/conf.d/default.conf
COPY systems/${SYSTEM}/web /usr/share/nginx/html
