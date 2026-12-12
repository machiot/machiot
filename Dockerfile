# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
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
COPY --from=server --chown=65532:65532 /out/data /data
ENV MACHIOT_OTA_STORAGE_DIR=/data/firmware \
    MACHIOT_METRICS_ADDR=:9090
USER 65532:65532
WORKDIR /data
EXPOSE 8443 8883 9090
ENTRYPOINT ["/usr/local/bin/machiotd"]
CMD ["serve"]
