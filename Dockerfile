ARG NODE_IMAGE=node:24-trixie-slim
ARG GO_IMAGE=golang:1.27.5-alpine
ARG POSTGRES_IMAGE=postgres:17-alpine

FROM --platform=$BUILDPLATFORM ${NODE_IMAGE} AS web-build
ARG NPM_REGISTRY=https://registry.npmjs.org
WORKDIR /src/web
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN corepack enable && \
    COREPACK_NPM_REGISTRY="$NPM_REGISTRY" corepack prepare pnpm@12.29.0 --activate && \
    PNPM_CONFIG_REGISTRY="$NPM_REGISTRY" pnpm install --frozen-lockfile --ignore-scripts
COPY web/ ./
RUN pnpm run build

FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS go-build
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY web/assets.go ./web/assets.go
COPY scripts/export-linux-go-licenses.sh /tmp/export-linux-go-licenses.sh
COPY --from=web-build /src/web/dist ./web/dist
ARG TARGETOS
ARG TARGETARCH
ARG TALON_VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    case "$TALON_VERSION" in ''|*[!a-zA-Z0-9._-]*) exit 1;; esac && \
    CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" go build -trimpath -buildvcs=false \
    -ldflags="-s -w -X talon/internal/app.version=$TALON_VERSION" -o /out/talon ./cmd/talon && \
    sh /tmp/export-linux-go-licenses.sh /out/talon /out/licenses
RUN test -s /etc/ssl/certs/ca-certificates.crt && mkdir -p /out/volume && touch /out/volume/.talon-volume

FROM ${POSTGRES_IMAGE}
COPY --from=go-build /out/talon /usr/local/bin/talon
COPY --from=go-build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=go-build --chown=10001:10001 /out/volume/ /data/
COPY --from=go-build /out/licenses/ /usr/share/doc/talon/
COPY --from=web-build /src/web/dist/third-party-web.md /usr/share/doc/talon/third-party-web.md
COPY docs/10_部署与运维/03_前端第三方补充许可.md /usr/share/doc/talon/third-party-web-addenda.md
USER 10001:10001
WORKDIR /data
EXPOSE 18760
ENTRYPOINT ["/usr/local/bin/talon"]
CMD []
STOPSIGNAL SIGTERM
