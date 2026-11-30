# ADR 0021: A separate build key for machiotd-built images

- **Status:** Accepted
- **Date:** 2026-11-29

## Context

Loops are compiled into the firmware, so every loop deploy is an OTA of an
image that machiotd builds on demand through fwbuild. Devices verify each OTA image against an embedded P-256
public key. Until now that key was the release key, which lives only in release CI. machiotd needs to sign
images itself, and copying the release key onto every machiotd host would put it where it is most exposed.

## Decision

- machiotd signs the images it builds with a **build key** (`ota.build_key_file`), separate from the release key.
- An image built with `accept_build_key: true` (the Firmware tab's default) embeds both public keys and accepts
  an update signed by either. With `false` it embeds only the release key.
- machiotd sends the build public key to fwbuild in each build request (`build_key`) rather than fwbuild
  mounting it. The key embedded is then always the key machiotd signs with. The image version hash covers the
  key, so a rotated key rebuilds instead of hitting a stale cache.
- A dev machiotd (a version that is not semver) refuses deploys with `409 dev_version`.

## Consequences

- Whoever holds machiotd's build key can flash every device whose image accepts it. The build key is as
  sensitive as machiotd's database, and is kept with it.
- `accept_build_key: false` locks a device to release-signed updates. Use it for devices that should
  never take an machiotd build. Undoing it needs a release-signed image that accepts the build key, or a USB flash.
- Release-CI images and images built before the build key embed only the release key. Such a device needs one USB
  flash of an image built with `firmware/certs/ota.build.pub.pem` present before its first deploy.
- Rotating the build key needs every accepting device to be redeployed while the old key is still loaded.

## Alternatives considered

- **Sign with the release key in machiotd:** a single key to manage, but a compromised machiotd host could then sign
  images for every device in the field, including ones never managed by that machiotd.
- **Per-device keys:** a narrower blast radius, but each device needs its own provisioning, and every rebuild
  needs a key lookup. Too much machinery for v1.
