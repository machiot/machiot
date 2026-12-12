# Contributing

Thanks for helping. Here is how to propose a change and get it merged.

## Before you start

- Read [architecture](docs/architecture.md). For firmware, also read the [coding standard](docs/firmware/coding-standard.md).
- For anything larger than a bug fix, open an issue first to agree on the approach.
- Protocol changes need a proposal issue and an update to [protocol.md](docs/protocol.md) and the conformance vectors.

## Repository

```
server/      Go server        → go test ./...
web/         React dashboard  → npm test
firmware/    PlatformIO       → pio test -e native && pio run -e esp32-standard
profiles/    Board profiles
spec/        Conformance vectors
docs/        Documentation and ADRs
```

## Pull requests

- One logical change per PR.
- Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/): `feat(firmware): add pwm frequency limits`, `fix(server): dedupe acks`. The changelog is generated from them.
- Every change that affects behaviour includes tests.
- CI must pass, including:
  - the tenant isolation suite (server),
  - static analysis with zero findings (firmware),
  - the size gate: flash or RAM growth over 2% needs the `size-increase-approved` label and an explanation (firmware),
  - conformance vectors on both sides (protocol).
- Update the docs in the same PR when behaviour, configuration or the protocol changes.

## Releasing

Server and dashboard share one SemVer. A release is a tag on `main`:

```sh
git tag -a v1.2.3 -m "v1.2.3"
git push origin v1.2.3
```

- The `release` workflow builds the binaries with GoReleaser (`.goreleaser.yaml`), publishes the GitHub release with the changelog generated from Conventional Commits, and pushes `ghcr.io/<owner>/machiotd:1.2.3` for amd64 and arm64, and `ghcr.io/<owner>/fwbuild` (amd64 only).
- A suffix such as `v1.2.3-rc.1` makes a pre-release and does not move `latest`.
- Firmware releases use their own tags, `firmware/vX.Y.Z`, and do not trigger the server jobs.
- GoReleaser takes the GitHub repository from the git remote `origin`. Before the first tag, check that `origin` points at the real repository.
- To try a release locally: `go run github.com/goreleaser/goreleaser/v2@v2.12.7 release --snapshot --clean`, `docker build -t machiotd:dev .` and `deploy/smoke.sh` (Linux, WSL or Git Bash).

### Firmware releases

Firmware has its own SemVer and its own tags, `firmware/vX.Y.Z`. The same `release` workflow handles them.

One-time setup, by a repository admin:

1. Create the environment `firmware-release` (Settings → Environments). Add required reviewers, and allow only `firmware/v*` tags to deploy.
2. Make the production OTA key pair offline, on a trusted machine: `go run ./server/cmd/machiotsign keygen -out ota-signing`. Keep `ota-signing.pem` in your password manager or HSM backup, never in git.
3. Add environment secrets to `firmware-release`:
   - `OTA_SIGNING_KEY`: the contents of `ota-signing.pem`;
   - `PLATFORMIO_AUTH_TOKEN`: from `pio account token`, for the account that owns the package;
   - `ARDUINO_MIRROR_TOKEN`: a fine-grained token with `contents: write` on the mirror repository only.
4. Add repository variables:
   - `OTA_PUBLIC_KEY`: the contents of `ota-signing.pub.pem`. It is public. The same file is the server's `ota.public_key_file`;
   - `PIO_OWNER`: the PlatformIO account or organization;
   - `ARDUINO_MIRROR`: `<owner>/<mirror-repo>`, an empty public repository with only a `README.md` that points back here.
5. After the first full release, open one PR to `arduino/library-registry` that adds `https://github.com/<owner>/<mirror-repo>.git` to `repositories.txt`. Then change `library-manager: submit` to `update` in `.github/workflows/firmware.yml`.

To release:

1. On `main`, check that the `firmware` workflow is green and `python firmware/scripts/release.py check` prints `ok`.
2. Tag a release candidate and push it:
   ```sh
   git tag -a firmware/v1.2.3-rc.1 -m "firmware/v1.2.3-rc.1"
   git push origin firmware/v1.2.3-rc.1
   ```
3. Approve the `firmware-release` deployment. The GitHub pre-release gets the images, their `.sig` files and `checksums.txt`. Nothing is published to a registry.
4. Upload one signed image to a staging server under its exact version, run an OTA job, and check that the device reports the version in hello `fw` (docs/firmware/ota.md).
5. Tag `firmware/v1.2.3` on the same commit and approve again. This also publishes `IotCore` to the PlatformIO Registry and tags the Arduino mirror `1.2.3`. The Library Manager picks the tag up within a day.

- Firmware releases never become the repository's "Latest" release; server releases keep it.
- If the private key leaks, make a new pair, update `OTA_SIGNING_KEY`, `OTA_PUBLIC_KEY` and the server's `ota.public_key_file`, and release again. Devices with the old key need a USB flash (docs/firmware/ota.md).

### v1.0 and later combined releases

When the server and the firmware ship together, both tags go on the same commit, and the hardware checks sit between the candidate and the release:

1. On `main`: the `go` (including its `web` job) and `firmware` workflows are green, and `python firmware/scripts/release.py check` prints `ok`. The one-time setup in [Firmware releases](#firmware-releases) is done, including the registry PR and `library-manager: update`.
2. Tag both candidates on the same commit, server first:
   ```sh
   git tag -a v1.0.0-rc.1 -m "v1.0.0-rc.1" && git push origin v1.0.0-rc.1
   git tag -a firmware/v1.0.0-rc.1 -m "firmware/v1.0.0-rc.1" && git push origin firmware/v1.0.0-rc.1
   ```
   Approve the `firmware-release` deployment.
3. Run the server candidate on staging (`deploy/compose.yaml`, image `ghcr.io/<owner>/machiotd:1.0.0-rc.1`, `ota.rollback_window: 120s`).
4. Run the [hardware-in-the-loop checklist](docs/testing.md#hardware-in-the-loop) on every board, with the firmware candidate's images, and record it in a `HIL 1.0.0-rc.1` issue. Any failed box: fix, tag `-rc.2` (both tags), repeat from step 3.
5. Tag the release on the same commit: first `v1.0.0`, so the server release is "Latest" and the protocol version the firmware declares is served by a released server; then `firmware/v1.0.0`, and approve it. This publishes `IotCore` 1.0.0.
6. Upgrade staging from `1.0.0-rc.N` to `1.0.0` and check that devices reconnect.

## Decisions

Significant design decisions are recorded as ADRs in [docs/adr](docs/adr/). To change one, add a new ADR that supersedes it rather than editing the old one.

## Firmware specifics

- No allocation after `begin()`, every loop bounded, every `Result` checked, no `delay()`.
- A third-party library that breaks the coding standard needs an entry in the [deviations register](docs/firmware/deviations.md).
- New boards: follow [porting a board](docs/firmware/porting-a-board.md).

## Security issues

Do not open public issues for vulnerabilities. See [SECURITY.md](SECURITY.md).

## Sign your work

Every commit carries `Signed-off-by:` (`git commit -s`), certifying the [DCO](https://developercertificate.org/). PRs without it fail the DCO check.

## Licence

By contributing, you agree that your contributions are licensed under the licence of the directory they change: AGPL-3.0 for the core, Apache-2.0 for `firmware/`, `spec/` and `loopfmt/`. See [ADR 0023](docs/adr/0023-license-agpl-apache.md).
