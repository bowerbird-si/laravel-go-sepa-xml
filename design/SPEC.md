# Specification: `laravel-go-sepa-xml`

This package is an independent MIT-licensed Go implementation of ISO 20022 SEPA XML payment file generation (`pain.001` credit transfers and `pain.008` direct debits) reproducing the public behaviour of `digitick/sepa-xml` `3.2.0` (`1b876013bee9c49d9d9e61e6d17e195898a12037`, `LGPL-3.0-or-later`).

## Normative specification

The full prose specification and conformance fixture contract live in the fixture owner repository at the pinned commit:

- **Specification:** [`bowerbird-si/laravel-rust-sepa-xml@91e854b` — `design/SPEC.md`](https://github.com/bowerbird-si/laravel-rust-sepa-xml/blob/91e854b0c022b6e04e9e545fd6ab2a16d4c7fc32/design/SPEC.md)
- **Shared threat model:** [`bowerbird-si/laravel-rust-sepa-xml@91e854b` — `design/threat-model.md`](https://github.com/bowerbird-si/laravel-rust-sepa-xml/blob/91e854b0c022b6e04e9e545fd6ab2a16d4c7fc32/design/threat-model.md) (Go-specific threat model in [`design/threat-model.md`](threat-model.md))
- **Shared conformance fixtures:** synced unchanged into [`testdata/conformance/`](../testdata/conformance/) from `github.com/bowerbird-si/laravel-rust-sepa-xml@91e854b0c022b6e04e9e545fd6ab2a16d4c7fc32:conformance/fixtures` via `scripts/kit parity sync`.
- **Synthetic conformance case inputs:** copied from `conformance/cases/` at the same commit into [`testdata/cases/`](../testdata/cases/).

## Go module architecture

- **Framework-free core (`github.com/bowerbird-si/laravel-go-sepa-xml`, package `sepaxml`):** Zero third-party dependencies (Go standard library only). Implements ISO 20022 `pain.001` (11 versions) and `pain.008` (12 versions) XML generation, exact `int64` minor-unit money formatting and overflow-checked control sums, strict calendar `Date` handling, independently authored EPC217-08 SEPA Basic Latin text sanitisation with per-builder custom/disabled strategies, unconditional XML escaping with post-sanitiser UTF-8/XML 1.0/size validation, atomic single-shot convenience builders, bank-profile options (German DK), and pure Go built-in ISO 20022 + optional strict EPC schema validation.
- **Laravel for Go adapter (`github.com/bowerbird-si/laravel-go-sepa-xml/laravelsepaxml`, package `laravelsepaxml`):** Thin integration for `go.laravel.com v0.3.0` providing a `laravel.Package` service provider, configured defaults for formats, bank-profile flags, limits, and initiating party, plus a safe `application/xml` download response helper.

## Provenance log

| Date | Role | Actor / Session | Notes |
| --- | --- | --- | --- |
| 2026-12-15 | Spec writer | Spec-writer session (in `laravel-rust-sepa-xml@91e854b`) | Authored `design/SPEC.md`, `design/threat-model.md`, `parity.toml`, and 85 synthetic PHP-generated XSD-validated fixtures. Wrote no Go code. |
| 2026-12-15 | Spec reviewer | Codex `gpt-6.2-sol` (`high`) | Read-only review of the shared specification, threat model, parity matrix, and fixtures in `laravel-rust-sepa-xml@91e854b`. |
| 2026-12-15 | Go implementer | Go implementer session (GIN-5371) + Codex `gpt-6.2-sol` (`high`) | Implemented `laravel-go-sepa-xml` and `laravelsepaxml` strictly from the pinned specification, public ISO 20022 / EPC standards, and synced conformance fixtures; never read the upstream source or tests. |
