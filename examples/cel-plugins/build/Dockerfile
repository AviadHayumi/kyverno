# SPDX-License-Identifier: Apache-2.0
# The Bookworm indexes omit s390x. Match the builder and runtime on each platform.
FROM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS toolchain-amd64
FROM toolchain-amd64 AS toolchain-arm64
FROM golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS toolchain-s390x

FROM toolchain-${TARGETARCH} AS build
ENV CGO_ENABLED=1 GOTOOLCHAIN=local GOWORK=off \
    GOFLAGS="-mod=readonly -tags=celplugins -trimpath -buildvcs=false"
WORKDIR /kyverno
COPY go.mod go.sum ./

FROM build AS build-host
COPY api/ api/
COPY ext/ ext/
COPY cmd/ cmd/
COPY pkg/ pkg/
COPY examples/cel-plugins/smoke/ examples/cel-plugins/smoke/
ARG HOST_PACKAGE
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -o /out/ "./${HOST_PACKAGE}"

FROM build AS build-provider
COPY examples/cel-plugins/build/align.go ./
COPY --from=provider-src / /provider/
ARG PROVIDER_MODULE
ARG PROVIDER_PACKAGE=.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    set -eu; \
    if [ -z "$PROVIDER_MODULE" ]; then \
        cp -r /provider /kyverno/demo; \
        cd /kyverno/demo; \
    else \
        go run align.go "/provider/$PROVIDER_MODULE/go.mod" > /tmp/provider.mod; \
        cd "/provider/$PROVIDER_MODULE"; \
        cat go.sum /kyverno/go.sum > /tmp/provider.sum; \
        export GOFLAGS="$GOFLAGS -modfile=/tmp/provider.mod"; \
    fi; \
    go build -buildmode=plugin -o /out/library.so "./$PROVIDER_PACKAGE"; \
    cd /out; sha256sum library.so > library.sha256

FROM scratch AS host-files
COPY --from=build-host /out/ /

FROM scratch AS provider-files
COPY --from=build-provider /out/ /

FROM debian:bookworm-slim@sha256:8fc23199a66929a35c183c2592c022cd5a99f07fd512fc0e1b9cee4b7329fe2c AS base-amd64
FROM base-amd64 AS base-arm64
FROM debian:trixie-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979 AS base-s390x

FROM base-${TARGETARCH} AS runtime
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
USER 65534:65534

FROM runtime AS kyverno
COPY --from=build-host /out/kyverno /ko-app/kyverno
ENTRYPOINT ["/ko-app/kyverno"]

FROM runtime AS reports-controller
COPY --from=build-host /out/reports-controller /ko-app/reports-controller
ENTRYPOINT ["/ko-app/reports-controller"]

FROM runtime AS kubectl-kyverno
COPY --from=build-host /out/kubectl-kyverno /ko-app/kubectl-kyverno
ENTRYPOINT ["/ko-app/kubectl-kyverno"]

FROM runtime AS smoke
COPY --from=build-host /out/smoke /ko-app/smoke
ENTRYPOINT ["/ko-app/smoke"]

FROM runtime AS provider
COPY --from=build-provider /out/ /plugin/
ENTRYPOINT ["/usr/bin/install", "-m", "0644", "-T", "/plugin/library.so", "/out/library.so"]
