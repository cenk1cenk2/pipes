# syntax=docker/dockerfile-upstream:master-labs
ARG RUST_VERSION

FROM docker.io/alpine:3 AS nextest

# renovate: datasource=crate depName=cargo-nextest
ARG NEXTEST_VERSION=0.9.152

# the musl build of nextest is static, so the same binary serves both variants.
RUN wget -qO- "https://get.nexte.st/${NEXTEST_VERSION}/linux-musl" | tar -xzf - -C /usr/local/bin

FROM docker.io/rust:${RUST_VERSION}

ARG BUILDOS
ARG BUILDARCH

# the official image installs the minimal profile, which ships neither of the linters.
RUN rustup component add clippy rustfmt

COPY --from=nextest /usr/local/bin/cargo-nextest /usr/local/cargo/bin/cargo-nextest

COPY --chmod=777 ./dist/pipe-${BUILDOS}-${BUILDARCH} /usr/bin/pipe

RUN pipe --help
