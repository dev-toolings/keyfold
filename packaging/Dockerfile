FROM oven/bun:1.4.4 AS web
WORKDIR /src
COPY package.json bun.lock ./
COPY apps/site/package.json apps/site/
COPY apps/web/package.json apps/web/
COPY packages/vault-core/package.json packages/vault-core/
RUN bun install --frozen-lockfile
COPY apps/web/ apps/web/
COPY packages/vault-core/ packages/vault-core/
RUN cd apps/web && bun run build

FROM golang:1.27.5-alpine AS go-build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY apps/server/ apps/server/
COPY apps/cli/ apps/cli/
COPY internal/ internal/
ARG VERSION=dev
ARG COMMIT=
ENV CGO_ENABLED=0
RUN ldflags="-X keyfold/internal/version.Version=${VERSION} -X keyfold/internal/version.Commit=${COMMIT}"; \
    go build -trimpath -ldflags "$ldflags" -o /out/kf ./apps/cli && \
    go build -trimpath -ldflags "$ldflags" -o /out/keyfold-server ./apps/server

# The data directory and a temp directory for SQLite, made here because the
# final stage has no shell to create them.
RUN mkdir -p /rootfs/data /rootfs/tmp && chown 10001:10001 /rootfs/data && \
    chmod 0700 /rootfs/data && chmod 1777 /rootfs/tmp

# An empty base: the two binaries, the CA bundle and the web UI are the whole
# image. The health check is keyfold-server itself, so no shell or wget ships.
FROM scratch
COPY --from=go-build /rootfs/ /
COPY --from=go-build /out/keyfold-server /out/kf /usr/local/bin/
COPY --from=go-build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=web /src/apps/web/dist/ /web/
USER 10001:10001
VOLUME ["/data"]
EXPOSE 8717
STOPSIGNAL SIGTERM
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s \
    CMD ["/usr/local/bin/keyfold-server", "-probe"]
ENTRYPOINT ["/usr/local/bin/keyfold-server", "-data", "/data", "-web", "/web"]
CMD ["-listen", "127.0.0.1:8717"]
