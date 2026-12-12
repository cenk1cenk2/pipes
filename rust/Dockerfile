# syntax=docker/dockerfile-upstream:master-labs
ARG RUST_VERSION

FROM docker.io/rust:${RUST_VERSION}

# renovate: datasource=crate depName=cargo-nextest
ARG NEXTEST_VERSION=0.9.152

ARG BUILDOS
ARG BUILDARCH

# protoc and the well-known types build the gRPC contracts of tonic and prost. OpenSSL is
# left to the glibc variant, whose base already carries its headers; the alpine variant
# serves the rustls projects.
RUN \
  if command -v apk > /dev/null 2>&1; then \
  apk add --no-cache --no-progress curl make pkgconf protobuf-dev; \
  else \
  apt-get update && \
  apt-get install -y --no-install-recommends protobuf-compiler libprotobuf-dev && \
  rm -rf /var/lib/apt/lists/*; \
  fi

# the official image installs the minimal profile, which ships neither of the linters.
RUN rustup component add clippy rustfmt

# the musl build of nextest is static, so the same binary serves both variants.
RUN curl -fsSL "https://get.nexte.st/${NEXTEST_VERSION}/linux-musl" | tar -xzf - -C "${CARGO_HOME}/bin"

COPY --chmod=777 ./dist/pipe-${BUILDOS}-${BUILDARCH} /usr/bin/pipe

RUN cargo clippy --version && cargo fmt --version && cargo nextest --version && protoc --version && pipe --help
