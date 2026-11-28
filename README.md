# Exitclock

See what your cloud infrastructure would cost on EU providers (Hetzner, OVH, Scaleway), what blocks the move, and how exit-ready you are (L0–L4).

Exitclock reads your cost export (CUR 2.0 / FOCUS CSV) **locally**. Nothing leaves your machine and the tool has no telemetry. Works with AWS.

> Status: early development. First release planned for February 2027.

## Try it (development build)

```sh
go run ./cmd/exitclock summary path/to/cur-export.csv.gz
```

`summary` prints amortised cost per service: Savings Plan and Reserved Instance
commitments are spread over the usage they cover, so the numbers compare fairly
with an EU provider's monthly price. Legacy CUR headers (`lineItem/...`) work too.
A synthetic sample lives in `testdata/cur2/`.

- Website: https://exitclock.eu
- License: [AGPL-3.0](LICENSE)

Built by [Digital Cloud Consulting](https://digitalcc.hr).
