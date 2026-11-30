# fwbuild: builds firmware images for machiotd. Build from the repo root:
#   docker build -f fwbuild/Dockerfile --build-arg VERSION=1.2.0 -t fwbuild .
# VERSION must equal the machiotd version: machiotd refuses builds when GET /version differs.
FROM python:3.12-slim
ARG VERSION=dev
ENV PLATFORMIO_CORE_DIR=/opt/platformio PYTHONUNBUFFERED=1 FWBUILD_VERSION=$VERSION
RUN apt-get update && apt-get install -y --no-install-recommends openssl \
 && rm -rf /var/lib/apt/lists/* \
 && pip install --no-cache-dir platformio==6.1.19 \
 && useradd --system --uid 10001 --home-dir /app fwbuild
WORKDIR /app
# Platforms, toolchains and lib_deps first: this layer changes only with platformio.ini.
COPY firmware/platformio.ini firmware/platformio.ini
RUN pio pkg install -d firmware -e esp32-standard -e esp8266-standard
COPY firmware/ firmware/
COPY fwbuild/ fwbuild/
# One warm-up build per board fetches what PlatformIO loads lazily (SCons, esptool), so a
# deploy downloads nothing. The throwaway key only satisfies embed_ota_key.py.
RUN openssl ecparam -name prime256v1 -genkey -noout -out /tmp/k.pem \
 && openssl ec -in /tmp/k.pem -pubout -out /tmp/k.pub.pem \
 && IOT_OTA_PUBKEY=/tmp/k.pub.pem pio run -d firmware -e esp32-standard -e esp8266-standard \
 && rm -rf firmware/.pio /tmp/k.pem /tmp/k.pub.pem \
 && mkdir firmware/.pio \
 && chown -R fwbuild /opt/platformio /app/firmware
USER fwbuild
EXPOSE 8080
CMD ["python", "fwbuild/server.py"]
