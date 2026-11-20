FROM node:24-bookworm-slim@sha256:dc26ae92c9fb15cf6b1d63e20f0944b2efe0f115b20e00be48fb23fceb061c54 AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.26.11-bookworm@sha256:dc40a13b61304647ed7e5d581d246b86413dfc29d63c6d018310feb93cd98fc0 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/static ./web/static
RUN CGO_ENABLED=0 go build -trimpath -o /out/git-compose-server ./cmd/git-compose-server && \
    CGO_ENABLED=0 go build -trimpath -o /out/git-compose ./cmd/git-compose

FROM debian:bookworm-slim@sha256:734a72b3d6142a71993b4bc580ca01d8ca687f77a2c422d96a961d3376b179bc
RUN apt-get update && apt-get install -y --no-install-recommends git ca-certificates openssh-client && \
    rm -rf /var/lib/apt/lists/* && \
    useradd --uid 10001 --create-home --shell /usr/sbin/nologin gitcompose && \
    mkdir -p /var/lib/git-compose && chown gitcompose:gitcompose /var/lib/git-compose
COPY --from=build /out/ /usr/local/bin/
USER 10001:10001
WORKDIR /home/gitcompose
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=30s --retries=3 \
    CMD ["git-compose-server", "--healthcheck", "http://127.0.0.1:8080/readyz"]
ENTRYPOINT ["git-compose-server"]
CMD ["--config", "/etc/git-compose/server.yaml"]
