# syntax=docker/dockerfile:1

FROM golang:1.24-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
ARG COMMIT=unknown
ARG DATE=unknown
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
	-ldflags="-s -w -X github.com/MatanBoo/netshift/internal/version.Version=${VERSION} -X github.com/MatanBoo/netshift/internal/version.Commit=${COMMIT} -X github.com/MatanBoo/netshift/internal/version.Date=${DATE}" \
	-o /out/netshift ./cmd/netshift

# Alpine keeps a tiny image while providing ca-certificates for HTTPS
# notifications/speedtest and /bin/sh for optional failover hooks.
# Routing and probes use netlink and raw sockets; iproute2 is not required.
FROM alpine:3.21
RUN apk add --no-cache ca-certificates \
	&& mkdir -p /etc/netshift /var/lib/netshift /run/netshift

COPY --from=build /out/netshift /usr/local/bin/netshift
COPY packaging/config.yaml /etc/netshift/config.yaml
RUN chmod 0600 /etc/netshift/config.yaml

EXPOSE 8085
VOLUME ["/etc/netshift", "/var/lib/netshift"]

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
	CMD wget -qO- http://127.0.0.1:8085/ >/dev/null || exit 1

ENTRYPOINT ["/usr/local/bin/netshift"]
CMD ["daemon", "--config", "/etc/netshift/config.yaml"]
