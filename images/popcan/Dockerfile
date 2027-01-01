# syntax=docker/dockerfile:1
ARG BUN_IMAGE=docker.io/oven/bun:1.4.3-alpine@sha256:629e17411f1f129dbec3af78d5af9c9f2a937435c80349437206c6b0b7422373
ARG GO_IMAGE=docker.io/library/golang:1.27.5-bookworm@sha256:d4287285014a0f2664e06158c254c19ac707abbdc2120e66cf6a5b6b6d29ed8f
ARG ALPINE_IMAGE=docker.io/library/alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2
ARG RUNTIME_IMAGE=gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab

FROM --platform=$BUILDPLATFORM ${BUN_IMAGE} AS web
WORKDIR /src
COPY package.json bun.lock bunfig.toml tsconfig.base.json tsconfig.json ./
COPY web ./web
COPY scripts/tsconfig.json scripts/licences.ts scripts/web-licences.ts ./scripts/
RUN bun install --frozen-lockfile --ignore-scripts
COPY internal/webui/static ./internal/webui/static
COPY internal/cards/static ./internal/cards/static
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
 && cp "$pkg/LICENSE" "$pkg/NOTICE.txt" /out/licenses/ \
 && mkdir -p /out/types/node_modules/@types /out/types-licenses \
 && for name in @types/react @types/react-dom csstype; do \
      cp -R "node_modules/$name" "/out/types/node_modules/$name" \
      && install -D -m 0644 "node_modules/$name/LICENSE" "/out/types-licenses/$name/LICENSE" || exit 1; \
    done

FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS go
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd ./cmd
COPY internal ./internal
COPY web/parts.go web/THIRD-PARTY ./web/
COPY --from=web /src/internal/webui/static ./internal/webui/static
COPY --from=web /src/internal/cards/static ./internal/cards/static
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
ARG VOICE_IMAGE=
RUN printf '%s\n' "$VERSION" | grep -qxE '[A-Za-z0-9._+-]{1,64}' \
 && printf '%s\n' "$VOICE_IMAGE" | grep -qxE '(ghcr\.io/popcan-app/voice@sha256:[0-9a-f]{64}|localhost/[a-z0-9._/:-]{1,100})?' \
 && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
      -ldflags="-s -w -X github.com/popcan-app/popcan/internal/release.Version=$VERSION${VOICE_IMAGE:+ -X github.com/popcan-app/popcan/internal/speech/local.Image=$VOICE_IMAGE}" -o /out/popcan ./cmd/popcan \
 && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/popcan-pipe ./cmd/popcan-pipe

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

FROM ${ALPINE_IMAGE} AS rsync
ARG RSYNC_VERSION=3.5.2
ARG RSYNC_SHA256=a10d591825251e070f74c98df3daad195def4ed81b4a2de16169026aea33f6c8
ARG ACL_VERSION=2.4.0
ARG ACL_SHA256=73c853c3d44e1f693e5a96a986f1bd19d3d0dac2c7d453e796177774bc4e5f6a
ARG ATTR_VERSION=2.6.0
ARG ATTR_SHA256=d42fa374513180bb48cb11a46696f488240e5124ff1e6ad88b0abff706985612
WORKDIR /src
RUN apk add --no-cache build-base linux-headers gawk
COPY --from=openvpn /opt/deps/include/lz4*.h /opt/deps/include/
COPY --from=openvpn /opt/deps/lib/liblz4.a /opt/deps/lib/
RUN wget -q https://download.samba.org/pub/rsync/src/rsync-${RSYNC_VERSION}.tar.gz \
      https://download.savannah.nongnu.org/releases/acl/acl-${ACL_VERSION}.tar.gz \
      https://download.savannah.nongnu.org/releases/attr/attr-${ATTR_VERSION}.tar.gz \
 && printf '%s  %s\n' "${RSYNC_SHA256}" rsync-${RSYNC_VERSION}.tar.gz "${ACL_SHA256}" acl-${ACL_VERSION}.tar.gz \
      "${ATTR_SHA256}" attr-${ATTR_VERSION}.tar.gz | sha256sum -c \
 && for f in *.tar.gz; do tar xzf "$f"; done
RUN cd attr-${ATTR_VERSION} && ./configure --prefix=/opt/deps --enable-static --disable-shared --disable-nls && make -j"$(nproc)" && make install
RUN cd acl-${ACL_VERSION} && ./configure --prefix=/opt/deps --enable-static --disable-shared --disable-nls \
      CPPFLAGS=-I/opt/deps/include LDFLAGS=-L/opt/deps/lib && make -j"$(nproc)" && make install
RUN cd rsync-${RSYNC_VERSION} \
 && ./configure --enable-acl-support --enable-xattr-support --enable-lz4 --disable-zstd --disable-xxhash --disable-openssl --disable-md2man \
      --disable-locale --disable-iconv --disable-idn --with-included-popt --with-included-zlib \
      CPPFLAGS=-I/opt/deps/include LDFLAGS="-static -L/opt/deps/lib" \
 && make -j"$(nproc)" rsync && install -D -m 0755 rsync /out/rsync && strip /out/rsync \
 && /out/rsync --version | grep -q "^rsync  version ${RSYNC_VERSION} " \
 && ! readelf -l /out/rsync | grep -q INTERP
RUN install -D -m 0644 rsync-${RSYNC_VERSION}/COPYING /out/licenses/rsync/COPYING \
 && install -D -m 0644 rsync-${RSYNC_VERSION}/popt/COPYING /out/licenses/popt/COPYING \
 && install -D -m 0644 acl-${ACL_VERSION}/doc/COPYING.LGPL /out/licenses/acl/COPYING.LGPL \
 && install -D -m 0644 attr-${ATTR_VERSION}/doc/COPYING.LGPL /out/licenses/attr/COPYING.LGPL \
 && mkdir -p /out/sources && cp rsync-${RSYNC_VERSION}.tar.gz acl-${ACL_VERSION}.tar.gz attr-${ATTR_VERSION}.tar.gz /out/sources/

FROM --platform=$BUILDPLATFORM ${ALPINE_IMAGE} AS restic
ARG TARGETARCH
ARG RESTIC_VERSION=0.20.0
ARG RESTIC_SHA256_amd64=0ccd9fa7885074a24603b051e01bf9bd8b5e45d6a1791e9d9887e9e9372107f7
ARG RESTIC_SHA256_arm64=1188daded239bccb5952a01d2ad33e77a0d3dc34f9d9fc1e7fdda618d44938ef
ARG RESTIC_SOURCE_SHA256=7def5bbe05e62640f7b030b865b6f304701fd876f7836f5a6a603b56e1f4e30a
WORKDIR /src
RUN case "$TARGETARCH" in amd64) sum=$RESTIC_SHA256_amd64;; arm64) sum=$RESTIC_SHA256_arm64;; *) exit 1;; esac \
 && from=https://github.com/restic/restic/releases/download/v${RESTIC_VERSION} bin=restic_${RESTIC_VERSION}_linux_${TARGETARCH}.bz2 src=restic-${RESTIC_VERSION}.tar.gz \
 && wget -q "$from/$bin" "$from/$src" \
 && printf '%s  %s\n' "$sum" "$bin" "$RESTIC_SOURCE_SHA256" "$src" | sha256sum -c \
 && mkdir -p /out && bunzip2 -c "$bin" >/out/restic && chmod 0755 /out/restic \
 && tar xzf "$src" && mv "restic-${RESTIC_VERSION}" restic

FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS restic-licenses
ARG TARGETARCH
COPY --from=restic /src/restic /src
WORKDIR /src
RUN go mod download \
 && CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go list -deps -tags selfupdate,disable_grpc_modules \
      -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/restic | sort -u >/tmp/modules \
 && test -s /tmp/modules \
 && install -D -m 0644 LICENSE /out/LICENSE \
 && while read -r mod version dir; do \
      found=; \
      for f in "$dir"/*; do \
        case "$(basename "$f" | tr A-Z a-z)" in \
          licen[cs]e*|copying*|notice*|unlicense*|patents*) install -D -m 0644 "$f" "/out/$mod@$version/$(basename "$f")"; found=1;; \
        esac; \
      done; \
      test -n "$found" || { echo "no licence file: $mod $version" >&2; exit 1; }; \
    done </tmp/modules

FROM ${RUNTIME_IMAGE}
ARG REVISION=unknown
LABEL org.opencontainers.image.source=https://github.com/popcan-app/popcan \
      org.opencontainers.image.revision=$REVISION \
      org.opencontainers.image.licenses=LicenseRef-PolyForm-Shield-1.0.0 \
      org.opencontainers.image.title=Popcan \
      app.popcan.checks=1 \
      org.opencontainers.image.description="A virtual phone on your own server. Runs Android apps."
COPY --from=go /out/popcan /out/popcan-pipe /usr/local/bin/
COPY --from=typescript /out/typescript /usr/local/lib/popcan/typescript
COPY --from=typescript /out/licenses /usr/share/doc/popcan/licenses/typescript
COPY --from=typescript /out/types /usr/local/lib/popcan/types
COPY --from=typescript /out/types-licenses /usr/share/doc/popcan/licenses/types
COPY --from=go /out/licenses/go /usr/share/doc/popcan/licenses/go
COPY --from=openvpn /out/openvpn /usr/local/sbin/openvpn
COPY --from=openvpn /out/licenses /usr/share/doc/popcan/licenses/openvpn
COPY --from=openvpn /out/sources /usr/share/doc/popcan/sources
COPY --from=rsync /out/rsync /usr/local/bin/rsync
COPY --from=rsync /out/licenses /usr/share/doc/popcan/licenses/rsync
COPY --from=rsync /out/sources /usr/share/doc/popcan/sources
COPY --from=restic /out/restic /usr/local/bin/restic
COPY --from=restic-licenses /out /usr/share/doc/popcan/licenses/restic
COPY --from=web /src/internal/webui/static/.vite/licenses.md /usr/share/doc/popcan/licenses/web.md
COPY LICENSE NOTICE /usr/share/doc/popcan/
COPY cmd/popcan/THIRD-PARTY /usr/share/doc/popcan/THIRD-PARTY-go
COPY web/THIRD-PARTY /usr/share/doc/popcan/THIRD-PARTY-web
COPY LICENSES /usr/share/doc/popcan/LICENSES
COPY host/root /usr/local/share/popcan/host
COPY host/packages /usr/local/share/popcan/host/usr/local/lib/popcan/packages
COPY --from=go --chown=65532:65532 /out/data /data
ENV POPCAN_DATA=/data SQLITE_TMPDIR=/data
VOLUME /data
EXPOSE 8080 8081 20000/udp
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/popcan"]
CMD ["server"]
