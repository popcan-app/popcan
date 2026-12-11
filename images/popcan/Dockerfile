# syntax=docker/dockerfile:1
ARG BUN_IMAGE=docker.io/oven/bun:1.4.3-alpine@sha256:629e17411f1f129dbec3af78d5af9c9f2a937435c80349437206c6b0b7422373
ARG GO_IMAGE=docker.io/library/golang:1.27.5-bookworm@sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f
ARG RUST_IMAGE=docker.io/library/rust:1.100.1-alpine@sha256:18f976945a72e7862f00f6aa3b3c96e4abb0db4316dbb098498b0eb1b936c915
ARG ALPINE_IMAGE=docker.io/library/alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2
ARG RUNTIME_IMAGE=gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab

FROM --platform=$BUILDPLATFORM ${BUN_IMAGE} AS web
WORKDIR /src
COPY package.json bun.lock bunfig.toml tsconfig.base.json tsconfig.json ./
COPY web ./web
COPY scripts/tsconfig.json scripts/licences.ts scripts/web-licences.ts ./scripts/
RUN bun install --frozen-lockfile --ignore-scripts
COPY internal/webui/static ./internal/webui/static
RUN bun run --cwd web build \
 && bun scripts/web-licences.ts check \
 && bun scripts/web-licences.ts bundle

FROM web AS typescript
ARG TARGETARCH
RUN cpu=$(if [ "$TARGETARCH" = amd64 ]; then echo x64; else echo "$TARGETARCH"; fi) \
 && bun install --frozen-lockfile --ignore-scripts --os=linux --cpu="$cpu" \
 && pkg="node_modules/@typescript/typescript-linux-$cpu" \
 && test -x "$pkg/lib/tsc" \
 && mkdir -p /out/typescript /out/licenses \
 && cp -R "$pkg/lib/." /out/typescript/ \
 && cp "$pkg/LICENSE" "$pkg/NOTICE.txt" /out/licenses/

FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS go
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd ./cmd
COPY internal ./internal
COPY --from=web /src/internal/webui/static ./internal/webui/static
RUN install -D -m 0644 "$(go env GOROOT)/LICENSE" /out/licenses/go/LICENSE \
 && mkdir -p /out/data \
 && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go list -deps \
      -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/popcan | sort -u > /tmp/modules \
 && test -s /tmp/modules \
 && while read -r mod version dir; do \
      grep -q "^$mod $version " cmd/popcan/THIRD-PARTY || { echo "not in cmd/popcan/THIRD-PARTY: $mod $version" >&2; exit 1; }; \
      found=; \
      for f in "$dir"/*; do \
        case "$(basename "$f" | tr A-Z a-z)" in \
          licen[cs]e*|copying*|notice*|unlicense*|patents*) install -D -m 0644 "$f" "/out/licenses/go/$mod@$version/$(basename "$f")"; found=1;; \
        esac; \
      done; \
      test -n "$found" || { echo "no licence file: $mod $version" >&2; exit 1; }; \
    done < /tmp/modules
ARG VERSION=dev
RUN printf '%s\n' "$VERSION" | grep -qxE '[A-Za-z0-9._+-]{1,64}' \
 && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
      -ldflags="-s -w -X github.com/popcan-app/popcan/internal/app.Version=$VERSION" -o /out/popcan ./cmd/popcan

FROM ${RUST_IMAGE} AS link
WORKDIR /src
COPY crates/popcan-link ./
RUN cargo fetch --locked && cargo build --release --locked \
 && install -D -m 0755 target/release/popcan-link /out/popcan-link \
 && /out/popcan-link --help | grep -q -- --relay-token
COPY LICENSES/Apache-2.0.txt /licences/Apache-2.0.txt
RUN while read -r name version licence; do \
      d=$(echo "${CARGO_HOME}"/registry/src/*/"${name}-${version#v}"); \
      test -d "$d" || exit 1; \
      out="/out/licenses/${name}-${version#v}"; \
      for f in "$d"/LICENSE* "$d"/LICENCE* "$d"/COPYING* "$d"/NOTICE* "$d"/COPYRIGHT*; do \
        if [ -f "$f" ]; then install -D -m 0644 "$f" "$out/$(basename "$f")"; fi; \
      done; \
      if [ ! -d "$out" ]; then \
        case " $licence " in \
          *" Apache-2.0 "*) install -D -m 0644 /licences/Apache-2.0.txt "$out/LICENSE-Apache-2.0" \
            && printf '%s %s ships no licence file; used under Apache-2.0 from "%s".\n' "$name" "$version" "$licence" > "$out/README";; \
          *) echo "no licence file: $name $version ($licence)" >&2; exit 1;; \
        esac; \
      fi; \
    done < THIRD-PARTY

FROM ${ALPINE_IMAGE} AS openvpn
ARG OPENVPN_VERSION=2.7.10
ARG OPENVPN_SHA256=0584613ade97a5ab67bf3e7b99feaaf6a70d50f8a2600a66cc32ed2458d64d63
ARG LZO_VERSION=2.10
ARG LZO_SHA256=c0f892943208266f9b6543b3ae308fab6284c5c90e627931446fb49b4221a072
ARG LZ4_VERSION=1.10.0
ARG LZ4_SHA256=537512904744b35e232912055ccf8ec66d768639ff3abe5788d90d792ec5f48b
ARG CAPNG_VERSION=0.8.5
ARG CAPNG_SHA256=3ba5294d1cbdfa98afaacfbc00b6af9ed2b83e8a21817185dfd844cc8c7ac6ff
WORKDIR /src
RUN apk add --no-cache build-base linux-headers pkgconf openssl-dev openssl-libs-static
RUN wget -q https://github.com/OpenVPN/openvpn/releases/download/v${OPENVPN_VERSION}/openvpn-${OPENVPN_VERSION}.tar.gz \
      https://www.oberhumer.com/opensource/lzo/download/lzo-${LZO_VERSION}.tar.gz \
      https://github.com/lz4/lz4/releases/download/v${LZ4_VERSION}/lz4-${LZ4_VERSION}.tar.gz \
      https://people.redhat.com/sgrubb/libcap-ng/libcap-ng-${CAPNG_VERSION}.tar.gz \
 && printf '%s  %s\n' "${OPENVPN_SHA256}" openvpn-${OPENVPN_VERSION}.tar.gz "${LZO_SHA256}" lzo-${LZO_VERSION}.tar.gz \
      "${LZ4_SHA256}" lz4-${LZ4_VERSION}.tar.gz "${CAPNG_SHA256}" libcap-ng-${CAPNG_VERSION}.tar.gz | sha256sum -c \
 && for f in *.tar.gz; do tar xzf "$f"; done
RUN cd lzo-${LZO_VERSION} && ./configure --prefix=/opt/deps --enable-static --disable-shared && make -j"$(nproc)" && make install
RUN cd lz4-${LZ4_VERSION} && make -C lib -j"$(nproc)" liblz4.a && make -C lib install PREFIX=/opt/deps BUILD_SHARED=no
RUN cd libcap-ng-${CAPNG_VERSION} && ./configure --prefix=/opt/deps --enable-static --disable-shared --without-python3 \
 && make -j"$(nproc)" && make install
RUN cd openvpn-${OPENVPN_VERSION} \
 && PKG_CONFIG="pkgconf --static" PKG_CONFIG_PATH=/opt/deps/lib/pkgconfig ./configure --disable-dco --disable-plugins --disable-unit-tests \
      LZO_CFLAGS=-I/opt/deps/include LZO_LIBS="-L/opt/deps/lib -llzo2" LZ4_CFLAGS=-I/opt/deps/include LZ4_LIBS="-L/opt/deps/lib -llz4" \
 && make -j"$(nproc)" LDFLAGS=-all-static && install -D -m 0755 src/openvpn/openvpn /out/openvpn && strip /out/openvpn \
 && { /out/openvpn --version 2>&1 || true; } | grep -q "^OpenVPN ${OPENVPN_VERSION} " \
 && ! readelf -l /out/openvpn | grep -q INTERP
RUN install -D -m 0644 openvpn-${OPENVPN_VERSION}/COPYING /out/licenses/openvpn/COPYING \
 && install -D -m 0644 openvpn-${OPENVPN_VERSION}/COPYRIGHT.GPL /out/licenses/openvpn/COPYRIGHT.GPL \
 && install -D -m 0644 lzo-${LZO_VERSION}/COPYING /out/licenses/lzo/COPYING \
 && install -D -m 0644 lz4-${LZ4_VERSION}/lib/LICENSE /out/licenses/lz4/LICENSE \
 && install -D -m 0644 libcap-ng-${CAPNG_VERSION}/COPYING.LIB /out/licenses/libcap-ng/COPYING.LIB \
 && mkdir -p /out/sources && cp openvpn-${OPENVPN_VERSION}.tar.gz lzo-${LZO_VERSION}.tar.gz lz4-${LZ4_VERSION}.tar.gz libcap-ng-${CAPNG_VERSION}.tar.gz /out/sources/

FROM ${RUNTIME_IMAGE}
LABEL org.opencontainers.image.source=https://github.com/popcan-app/popcan \
      org.opencontainers.image.licenses=LicenseRef-PolyForm-Shield-1.0.0 \
      org.opencontainers.image.title=Popcan
COPY --from=go /out/popcan /usr/local/bin/popcan
COPY --from=link /out/popcan-link /usr/local/bin/popcan-link
COPY --from=typescript /out/typescript /usr/local/lib/popcan/typescript
COPY --from=typescript /out/licenses /usr/share/doc/popcan/licenses/typescript
COPY --from=go /out/licenses/go /usr/share/doc/popcan/licenses/go
COPY --from=link /out/licenses /usr/share/doc/popcan/licenses/popcan-link
COPY --from=openvpn /out/openvpn /usr/local/sbin/openvpn
COPY --from=openvpn /out/licenses /usr/share/doc/popcan/licenses/openvpn
COPY --from=openvpn /out/sources /usr/share/doc/popcan/sources
COPY --from=web /src/internal/webui/static/.vite/licenses.md /usr/share/doc/popcan/licenses/web.md
COPY LICENSE NOTICE /usr/share/doc/popcan/
COPY crates/popcan-link/THIRD-PARTY /usr/share/doc/popcan/THIRD-PARTY-popcan-link
COPY cmd/popcan/THIRD-PARTY /usr/share/doc/popcan/THIRD-PARTY-go
COPY web/THIRD-PARTY /usr/share/doc/popcan/THIRD-PARTY-web
COPY LICENSES /usr/share/doc/popcan/LICENSES
COPY --from=go --chown=65532:65532 /out/data /data
ENV POPCAN_DATA=/data
VOLUME /data
EXPOSE 8080 5060/udp 5060/tcp 40000-40199/udp
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/popcan"]
CMD ["server"]
