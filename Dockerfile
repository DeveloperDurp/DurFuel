# syntax=docker/dockerfile:1.29
FROM oven/bun:1.5.0 AS assets
WORKDIR /src
COPY package.json bun.lock ./
RUN bun install --frozen-lockfile
COPY tsconfig.json ./
COPY web ./web
RUN bun run assets

FROM golang:1.27.5-alpine AS build
WORKDIR /src
RUN apk add --no-cache ca-certificates git
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=assets /src/internal/webassets/dist ./internal/webassets/dist
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_DATE=unknown
RUN CGO_ENABLED=0 go build -buildvcs=false -trimpath -ldflags "-s -w -X gitlab.com/fueltracker/fueltracker/internal/buildinfo.Version=${VERSION} -X gitlab.com/fueltracker/fueltracker/internal/buildinfo.Commit=${COMMIT} -X gitlab.com/fueltracker/fueltracker/internal/buildinfo.Date=${BUILD_DATE}" -o /out/fueltracker ./cmd/fueltracker

FROM alpine:3.25.1
RUN apk add --no-cache ca-certificates wget && addgroup -S -g 65532 app && adduser -S -D -H -u 65532 -G app app
COPY --from=build /out/fueltracker /usr/local/bin/fueltracker
COPY scripts/healthcheck.sh /usr/local/bin/healthcheck
USER 65532:65532
WORKDIR /tmp
ENV HOME=/tmp TMPDIR=/tmp
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=6 CMD ["/usr/local/bin/healthcheck", "live"]
ENTRYPOINT ["/usr/local/bin/fueltracker"]
CMD ["serve"]
