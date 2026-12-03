# Fuzz testing

The parser has focused Go fuzz targets for its untrusted-input boundaries:

- TS packets and adaptation fields, and the PSI section headers listed by `--output packets`
- PAT, PMT and SDT sections, including TS-packet reassembly and multi-section table assembly
- DVB and ARIB STD-B24 text of SDT service and provider names
- PAT and PMT version tracking during the analysis pass and the PSI layout
  report of `--output analysis`
- descriptors
- PES headers
- 188-byte TS / 192-byte M2TS / 204-byte packet-size detection and PAT discovery
- TS synchronization loss and the bounded realignment of the analysis pass,
  for both packet sizes

The seed corpus includes valid minimal structures, truncated forms, and both
supported packet sizes. Every target rejects inputs larger than a
target-specific bound that still covers its parser-controlled length fields, so
a bounded fuzz run cannot allocate memory proportional to an unbounded input.

Normal tests execute every deterministic seed without starting active fuzzing:

```sh
go test ./...
```

For local active fuzzing, run one target at a time. A five-minute run per target
is recommended for routine changes:

```sh
go test ./tsparser -run '^$' -fuzz '^FuzzTsPacketAndAdaptationField$' -fuzztime 5m
go test ./tsparser -run '^$' -fuzz '^FuzzPsiSections$' -fuzztime 5m
go test ./tsparser -run '^$' -fuzz '^FuzzPsiBuffering$' -fuzztime 5m
go test ./tsparser -run '^$' -fuzz '^FuzzPsiTracking$' -fuzztime 5m
go test ./tsparser -run '^$' -fuzz '^FuzzDescriptors$' -fuzztime 5m
go test ./tsparser -run '^$' -fuzz '^FuzzDVBText$' -fuzztime 5m
go test ./internal/aribtext -run '^$' -fuzz '^FuzzDecode$' -fuzztime 5m
go test ./tsparser -run '^$' -fuzz '^FuzzPesHeader$' -fuzztime 5m
go test ./tsparser -run '^$' -fuzz '^FuzzPacketDiscovery$' -fuzztime 5m
go test ./tsparser -run '^$' -fuzz '^FuzzSyncRecovery$' -fuzztime 5m
go test ./tsparser -run '^$' -fuzz '^FuzzPacketLayout$' -fuzztime 5m
```

Before opening a pull request, use a longer duration (for example, `-fuzztime
30m`) for parser code that changed. Go writes inputs that reproduce a failure
under `testdata/fuzz/<target>/`; commit each minimized reproducer so it remains a
deterministic regression seed in `go test ./...`.
