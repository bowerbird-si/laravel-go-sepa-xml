# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

## [0.3.0] - 2026-12-28

Requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Migration from 0.2

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-sepa-xml v0.2.1
    go.laravel.com v0.4.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.7.0 github.com/bowerbird-si/laravel-go-sepa-xml@v0.3.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-sepa-xml v0.3.0
    go.laravel.com v0.7.0
)
```

No package API changes are needed.

## [0.2.1] - 2026-12-22

### Fixed

- In base ISO 20022 validation mode, allow `<PmtInf><CtrlSum>` to be omitted and accept `<ReqdExctnDt><DtTm>` on `pain.001.001.08+` (closes #3).
- In strict EPC validation mode, require `<TwnNm>` and `<Ctry>` when a structured `<PstlAdr>` is present and restrict `pain.008` files to a single local instrument scheme (`CORE` or `B2B`, disallowing `COR1` and mixed schemes).

### Changed

- Upgraded the package kit to v0.3.31 and added community support links (`SUPPORT.md` and README badge).

## [0.2.0] - 2026-12-17

Requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Migration from 0.1

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-sepa-xml v0.1.0
    go.laravel.com v0.3.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.4.0 github.com/bowerbird-si/laravel-go-sepa-xml@v0.2.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-sepa-xml v0.2.0
    go.laravel.com v0.4.0
)
```

No package API changes are needed.

## [0.1.0] - 2026-12-15

### Added

- Independent Go implementation (`package sepaxml`, Go standard library only) of ISO 20022 SEPA XML credit transfer (`pain.001`, 11 formats, default `pain.001.001.09`) and direct debit (`pain.008`, 12 formats, default `pain.008.001.09`) file generation reproducing the public behaviour of `digitick/sepa-xml` 3.2.0.
- Exact `int64` minor-unit monetary amounts (`1` to `99_999_999_999` cents) with overflow-checked control sums, strict calendar `Date` parsing, typed enums (`PaymentMethod`, `InstructionPriority`, `LocalInstrumentCode`, `ServiceLevelCode`, `SequenceType`), and privacy-safe `*Error` reporting.
- Independently authored EPC217-08 SEPA Basic Latin text sanitiser with per-document `DefaultSanitizer`, `CustomSanitizer`, and `DisabledSanitizer` strategies, post-sanitiser UTF-8/XML 1.0/size validation, and unconditional XML escaping.
- Atomic single-shot `CreditTransferBuilder` and `DirectDebitBuilder` facades alongside direct `CreditTransferFile` and `DirectDebitFile` APIs, plus German DK bank-profile options (`WithOmitGroupHeaderControlSum`, `WithOmitAgentIfBICMissing`) and `WithSchemaLocation`.
- Pure Go built-in ISO 20022 schema validator (`ValidateXML`, `ValidateSchema`) with base ISO 20022, payment-policy (`WithPaymentPolicy`), and strict EPC (`WithStrictEPC`) validation modes and linear-time lexical pre-scanning.
- Laravel for Go v0.3.0 adapter (`package laravelsepaxml`) providing `Package`, `Config`, `Service`, and hardened `DownloadResponse` headers.
- Conformance suite verified against 85 shared PHP-generated fixtures (`parity.toml` level `full`: 22 covered, 15 diverged, 0 planned), four native Go fuzz targets with committed seed corpora, user documentation under `docs/`, and migration guide.
