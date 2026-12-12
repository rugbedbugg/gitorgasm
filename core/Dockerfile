# syntax=docker/dockerfile:1
FROM golang:1.27.5-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS build-go
WORKDIR /src
COPY core/go.mod core/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY core/ .
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/gitorgasm ./cmd/gitorgasm

FROM rust:1.99-bookworm@sha256:e6f2cff35d0f309acf8433b4f05878ed77092602c5065cc81801177da0bb3a9c AS build-score
WORKDIR /src
COPY scoring/Cargo.toml scoring/Cargo.lock ./
COPY scoring/rust-toolchain.toml ./
COPY scoring/src ./src
RUN --mount=type=cache,target=/usr/local/cargo/registry \
    cargo build --release --locked --bin score && cp target/release/score /out-score

FROM gcr.io/distroless/cc-debian12:nonroot@sha256:9dac0a79194e45a7da0158a9c6da57b217585af0786db3845d1f0ec1a0dd182f
COPY --from=build-go /out/gitorgasm /gitorgasm
COPY --from=build-score /out-score /gitorgasm-score
USER 65532:65532
EXPOSE 8080 9090
ENTRYPOINT ["/gitorgasm"]
CMD ["api"]
