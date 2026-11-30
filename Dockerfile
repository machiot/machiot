# syntax=docker/dockerfile:1
# The machiotd image: dashboard and server in one static binary on distroless.
# Build: docker build --build-arg VERSION=1.2.3 -t machiotd:1.2.3 .

# Both build stages run on the build machine and cross-compile, so an
# arm64 image needs no QEMU.
FROM --platform=$BUILDPLATFORM node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
# The web build reads the board profiles from ../profiles.
COPY profiles/*.json /src/profiles/
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS server
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
      -ldflags "-s -w -X github.com/machiot/machiot/server/internal/cli.Version=$VERSION" \
      -o /out/machiotd ./server/cmd/machiotd \
 && mkdir -p /out/data/firmware

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=server /out/machiotd /usr/local/bin/machiotd
# A new named volume copies this directory's owner, so OTA uploads can write.
COPY --from=server --chown=65532:65532 /out/data /data
ENV MACHIOT_OTA_STORAGE_DIR=/data/firmware \
    MACHIOT_METRICS_ADDR=:9090
USER 65532:65532
WORKDIR /data
EXPOSE 8443 8883 9090
ENTRYPOINT ["/usr/local/bin/machiotd"]
CMD ["serve"]
