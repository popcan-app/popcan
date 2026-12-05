# syntax=docker/dockerfile:1
ARG BUN_IMAGE=docker.io/oven/bun:1.4.3-alpine@sha256:629e17411f1f129dbec3af78d5af9c9f2a937435c80349437206c6b0b7422373
ARG GO_IMAGE=docker.io/library/golang:1.27.2-bookworm@sha256:5cf287a799e6b94384bad13d16b14904c531f51ba65792237e122ce42b392f61
ARG RUNTIME_IMAGE=gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab

FROM --platform=$BUILDPLATFORM ${BUN_IMAGE} AS web
WORKDIR /src
COPY package.json bun.lock bunfig.toml tsconfig.base.json tsconfig.json ./
COPY web ./web
COPY scripts/tsconfig.json ./scripts/tsconfig.json
RUN bun install --frozen-lockfile --ignore-scripts
COPY internal/webui/static ./internal/webui/static
RUN bun run --cwd web build

FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS go
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd ./cmd
COPY internal ./internal
COPY --from=web /src/internal/webui/static ./internal/webui/static
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/popcan ./cmd/popcan

FROM ${RUNTIME_IMAGE}
COPY --from=go /out/popcan /usr/local/bin/popcan
ENV POPCAN_DATA=/data
VOLUME /data
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/popcan"]
CMD ["server"]
