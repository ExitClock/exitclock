# Exitclock

See what your cloud infrastructure would cost on EU providers (Hetzner, OVH, Scaleway), what blocks the move, and how exit-ready you are (L0–L4).

Exitclock reads your cost export (CUR 2.0 CSV; legacy CUR works too, FOCUS is planned) **locally**. Nothing leaves your machine and the tool has no telemetry. Works with AWS.

> Status: early development, no release yet. The browser version, downloads and
> container image below arrive with v0.1.0; until then, run it from source.
> Public launch planned for February 2027.

## Run it

Three ways, same engine and same report:

- **In the browser:** [exitclock.eu/run](https://exitclock.eu/run). The
  WebAssembly build reads the file in your browser tab; nothing is uploaded.
- **CLI:** download the archive for your system from
  [Releases](https://github.com/exitclock/exitclock/releases) (Linux, macOS,
  Windows; amd64 and arm64), then `exitclock report path/to/cur-export.csv.gz`.
- **Container:** see [Container](#container).

From source: `go run ./cmd/exitclock summary path/to/cur-export.csv.gz`.

`summary` groups amortised cost by service kind and rates the move to each EU
provider: `ok` (like-for-like), `adapt` (equivalent exists, config or code
changes), `blocker` (no equivalent) or `unknown` (not verified yet). Costs are
amortised: Savings Plan and Reserved Instance
commitments are spread over the usage they cover, so the numbers compare fairly
with an EU provider's monthly price.
A synthetic sample lives in `testdata/cur2/`.

### Report

```sh
go run ./cmd/exitclock report -answers infra=2,apps=3,deploy=2,rebuild=1,restore=1 path/to/cur-export.csv.gz
```

Writes `exitclock-report.html`: a self-contained page (no scripts, no external
files) with the monthly EUR estimate per provider, blockers, effort per service,
readiness level, lock-in score and every price source. Print it to PDF from the
browser. Items without a published price are carried at their AWS cost, and the
report says how much of the bill that is.

### Exit-readiness level

```sh
go run ./cmd/exitclock level
```

Five questions place you on L0 (manual) to L4 (Kubernetes with GitOps,
recreatable from git). `-answers infra=2,apps=3,deploy=2,rebuild=1,restore=1`
skips the prompts. The level and the lock-in score are models, not measurements.

## Container

```sh
docker run --rm --read-only --network none --user "$(id -u):$(id -g)" \
  -v "$PWD/exports:/data:ro" -v "$PWD:/out" \
  ghcr.io/exitclock/exitclock:vX.Y.Z report /data/cur-export.csv.gz
```

The exports are mounted read-only, the container has no network and no shell,
and the report lands in the current folder as `exitclock-report.html`. The tool
reads export files only; it needs no cloud credentials.

## Verify a release

Every release has `checksums.txt` with a keyless [cosign](https://docs.sigstore.dev/)
signature made by the release workflow, an SPDX SBOM per archive, and a signed
image. Use cosign v3 or newer.

```sh
ID='(?i)^https://github\.com/exitclock/exitclock/\.github/workflows/release\.yml@refs/tags/v'
ISSUER=https://token.actions.githubusercontent.com
cosign verify-blob --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp "$ID" --certificate-oidc-issuer "$ISSUER" checksums.txt
shasum -a 256 --ignore-missing -c checksums.txt
cosign verify --certificate-identity-regexp "$ID" --certificate-oidc-issuer "$ISSUER" \
  ghcr.io/exitclock/exitclock:vX.Y.Z
```

## Data

Which AWS line items map to which service kind, and what each provider offers,
is data, not code: [`internal/catalog/aws.yaml`](internal/catalog/aws.yaml) and
[`internal/catalog/providers.yaml`](internal/catalog/providers.yaml). Every
managed offering links to the provider page it was checked against. Corrections
are welcome as pull requests.

- Website: https://exitclock.eu
- License: [AGPL-3.0](LICENSE)

Built by [Digital Cloud Consulting](https://digitalcc.hr).
