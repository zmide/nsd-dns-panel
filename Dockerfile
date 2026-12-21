FROM node:24-alpine AS frontend
WORKDIR /src
COPY package.json pnpm-workspace.yaml pnpm-lock.yaml ./
COPY web/package.json ./web/
RUN corepack enable && pnpm install --frozen-lockfile
COPY luxo.schema.json ./
COPY web/ ./web/
RUN pnpm build:web

FROM golang:1.27 AS builder
ENV GOTOOLCHAIN=auto
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend /src/web/dist web/dist
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -tags embedweb \
    -ldflags="-s -w -X github.com/zmide/nsd-dns-panel/cli.Version=${VERSION}" \
    -o /out/nsd-dns ./cmd/nsd-dns

FROM alpine:3.21
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=builder /out/ /usr/local/bin/
ENV NSD_DNS_ADDR=0.0.0.0:8092 NSD_DNS_DATA_DIR=/data
EXPOSE 8092 5354/tcp 5354/udp
VOLUME ["/data"]
ENTRYPOINT ["nsd-dns"]
CMD ["serve"]
