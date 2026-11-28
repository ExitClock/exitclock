# Exitclock

See what your cloud infrastructure would cost on EU providers (Hetzner, OVH, Scaleway), what blocks the move, and how exit-ready you are (L0–L4).

Exitclock reads your cost export (CUR 2.0 / FOCUS CSV) **locally**. Nothing leaves your machine and the tool has no telemetry. Works with AWS.

> Status: early development. First release planned for February 2027.

## Try it (development build)

```sh
go run ./cmd/exitclock summary path/to/cur-export.csv.gz
```

`summary` groups amortised cost by service kind and rates the move to each EU
provider: `ok` (like-for-like), `adapt` (equivalent exists, config or code
changes), `blocker` (no equivalent) or `unknown` (not verified yet). Costs are
amortised: Savings Plan and Reserved Instance
commitments are spread over the usage they cover, so the numbers compare fairly
with an EU provider's monthly price. Legacy CUR headers (`lineItem/...`) work too.
A synthetic sample lives in `testdata/cur2/`.

## Data

Which AWS line items map to which service kind, and what each provider offers,
is data, not code: [`internal/catalog/aws.yaml`](internal/catalog/aws.yaml) and
[`internal/catalog/providers.yaml`](internal/catalog/providers.yaml). Every
managed offering links to the provider page it was checked against. Corrections
are welcome as pull requests.

- Website: https://exitclock.eu
- License: [AGPL-3.0](LICENSE)

Built by [Digital Cloud Consulting](https://digitalcc.hr).
