FROM node:24-alpine AS frontend
WORKDIR /src
COPY package.json pnpm-workspace.yaml pnpm-lock.yaml ./
COPY web/package.json ./web/
RUN corepack enable && pnpm install --frozen-lockfile
COPY luxo.schema.json ./
COPY web/ ./web/
RUN pnpm build:web

FROM alpine:3.21 AS nsd-builder
ARG NSD_VERSION=4.15.4
ARG NSD_SHA256=74a095fdb774a157c8aec9009e440fc3d2ba94c4372ae9ed86588c1719d1df2f
RUN apk add --no-cache \
    curl tar make gcc musl-dev linux-headers pkgconfig \
    openssl-dev libevent-dev fstrm-dev protobuf-c-dev protobuf-c-compiler
WORKDIR /src
RUN curl -fsSL "https://nlnetlabs.nl/downloads/nsd/nsd-${NSD_VERSION}.tar.gz" -o nsd.tar.gz && \
    echo "${NSD_SHA256}  nsd.tar.gz" | sha256sum -c - && \
    tar -xzf nsd.tar.gz && \
    cd "nsd-${NSD_VERSION}" && \
    ./configure \
      --prefix=/usr \
      --sbindir=/usr/sbin \
      --sysconfdir=/etc \
      --localstatedir=/var \
      --with-configdir=/etc/nsd \
      --with-nsd_conf_file=/data/nsd/nsd.conf \
      --with-zonesdir=/data/nsd/zones \
      --with-zonelistfile=/data/nsd/zone.list \
      --with-xfrdfile=/data/nsd/xfrd.state \
      --with-xfrdir=/data/nsd/xfr \
      --with-cookiesecretsfile=/data/nsd/cookiesecrets.txt \
      --with-pidfile=/run/nsd/nsd.pid \
      --with-dnstap-socket-path=/run/nsd/dnstap.sock \
      --with-user=nsd \
      --with-ssl=yes \
      --with-libevent=yes \
      --enable-dnstap \
      --enable-ratelimit \
      --enable-zone-stats \
      --enable-bind8-stats \
      --enable-nsec3 \
      --enable-recvmmsg \
      --enable-tcp-fastopen \
      --disable-flto && \
    make -j"$(nproc)" && \
    make DESTDIR=/out install

FROM golang:1.27 AS builder
ENV GOTOOLCHAIN=auto
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY cli/ ./cli/
COPY internal/ ./internal/
COPY modules/ ./modules/
COPY pkg/ ./pkg/
COPY service/ ./service/
COPY web/embed.go web/dev.go ./web/
COPY --from=frontend /src/web/dist web/dist
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -tags embedweb \
    -ldflags="-s -w -X github.com/zmide/nsd-dns-panel/cli.Version=${VERSION}" \
    -o /out/nsd-dns ./cmd/nsd-dns

FROM alpine:3.21
RUN apk add --no-cache \
      ca-certificates tini openssl libevent libssl3 libcrypto3 fstrm protobuf-c && \
    addgroup -S nsd && adduser -S -D -H -G nsd nsd && \
    mkdir -p /data/nsd/zones /data/nsd/xfr /data/nsd/certs /data/nsd/conf.d /run/nsd && \
    chown -R nsd:nsd /data/nsd /run/nsd
COPY --from=nsd-builder /out/usr/sbin/ /usr/sbin/
COPY --from=builder /out/nsd-dns /usr/local/bin/nsd-dns
COPY docker/entrypoint.sh /usr/local/bin/entrypoint.sh
COPY docker/healthcheck.sh /usr/local/bin/healthcheck.sh
RUN chmod +x /usr/local/bin/entrypoint.sh /usr/local/bin/healthcheck.sh

ENV NSD_EMBEDDED_ENABLED=true \
    NSD_PORT=53 \
    NSD_CONTROL_PORT=8952 \
    NSD_METRICS_PORT=9100 \
    NSD_DNS_ADDR=0.0.0.0:8092 \
    NSD_DNS_DATA_DIR=/data \
    NSD_DNS_PRIMARY_LISTEN=0.0.0.0:5354 \
    NSD_DNS_DNSTAP_LISTEN=127.0.0.1:6000 \
    NSD_DNS_AUTH_DRIVER=basic \
    NSD_DNS_AUTH_USERNAME=admin \
    NSD_DNS_AUTH_PASSWORD=changeme

EXPOSE 8092/tcp 53/udp 53/tcp 5354/tcp 5354/udp
VOLUME ["/data"]
HEALTHCHECK --interval=15s --timeout=5s --start-period=15s --retries=3 CMD ["/usr/local/bin/healthcheck.sh"]
ENTRYPOINT ["/sbin/tini", "--", "/usr/local/bin/entrypoint.sh"]
CMD ["serve"]
