# laravel-go-sepa-xml

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-sepa-xml/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-sepa-xml/actions/workflows/ci.yml) [![status: alpha](https://img.shields.io/badge/status-alpha-orange?style=flat)](#status-and-licence) [![Go reference](https://img.shields.io/badge/pkg.go.dev-reference-blue?style=flat&logo=go)](https://pkg.go.dev/github.com/bowerbird-si/laravel-go-sepa-xml) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://oss.bowerbird.si/go-sepa-xml/) [![PHP parity: full](https://img.shields.io/badge/parity-full%20%C2%B7%2085%20fixtures-brightgreen?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE) [![Discord](https://img.shields.io/badge/community-Discord-5865F2?style=flat&logo=discord)](https://bowerbird.si/community)
<!-- /kit:badges -->

Independent Go implementation of the behaviour of [`digitick/sepa-xml`](https://github.com/php-sepa-xml/php-sepa-xml): generate ISO 20022 SEPA XML credit transfer (`pain.001`) and direct debit (`pain.008`) files in pure Go, with an optional Laravel for Go adapter.

The root `sepaxml` package uses only the Go standard library and produces UTF-8 XML tested against 85 synthetic fixtures recorded from PHP `digitick/sepa-xml` 3.2.0. The `laravelsepaxml` subpackage integrates defaults and XML download responses into `go.laravel.com` v0.4.0.

## Quick start

```sh
go get github.com/bowerbird-si/laravel-go-sepa-xml
```

```go
package sepaxml_test

import (
	"fmt"
	"strings"

	"github.com/bowerbird-si/laravel-go-sepa-xml"
)

func Example() {
	builder := sepaxml.NewCreditTransferBuilder(sepaxml.GroupHeader{
		MessageID: "MSG-1", InitiatingPartyName: "Example Corp",
	})
	dueDate, err := sepaxml.ParseDate("2026-06-20")
	if err != nil {
		fmt.Println(err)
		return
	}
	err = builder.AddPayment("expenses", sepaxml.CreditTransferPayment{
		PaymentInfo: sepaxml.PaymentInfo{
			ID: "PMT-1", DueDate: dueDate,
			Origin: sepaxml.Party{Name: "Example Corp", IBAN: "BE00000000000000"},
		},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	err = builder.AddTransaction("expenses", sepaxml.CreditTransferTransaction{
		Transaction: sepaxml.Transaction{
			Counterparty: sepaxml.Party{Name: "Example Supplier", IBAN: "BE00000000000001"},
			AmountCents:  1250,
		},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	document, err := builder.RenderXML()
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(strings.Contains(document, `<InstdAmt Ccy="EUR">12.50</InstdAmt>`))
	// Output: true
}
```

The same code is in [`example_test.go`](example_test.go); CI compiles and runs it.

## PHP parity

<!-- kit:parity -->
Follows [digitick/sepa-xml](https://github.com/php-sepa-xml/php-sepa-xml) 3.2.0 (commit `1b876013bee9`).

| Parity level | Abilities | Covered | Diverged | Planned | PHP fixtures | Last verified |
| --- | --- | --- | --- | --- | --- | --- |
| full | 37 | 22 | 15 | 0 | 85 | 2026-12-15 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-sepa-xml/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

Every deliberate difference from `digitick/sepa-xml` 3.2.0 is recorded in [`parity.toml`](parity.toml) and explained in [Migrating from PHP](docs/migrating-from-php.md):

1. **Unsupported formats (`format.parse`):** `ParseMessageFormat` parses any well-formed four-part identifier, preserves input casing, and compares against lowercase `pain` and the 23-entry lowercase supported catalogue; rendering and schema validation reject unsupported formats with `ErrUnsupportedFormat` instead of emitting unverified XML.
2. **Initiating party organisation ID (`group-header.initiating-party-id`):** Always emits ISO 20022 XSD order (`<Id>`, `<SchmeNm>`, `<Issr>`) and wraps organisation identification in `<OrgId><Othr>` on all variants, fixing PHP's invalid element order and bare `<Id>` text on variants 2 and 3.
3. **Local instrument on SCT variants 2/3 (`payment-info.local-instrument`, `credit-transfer.tx-payment-type`):** Rejects payment-block and transaction-level `<LclInstrm>` on `pain.001.002.03` and `pain.001.003.03` with `ErrSchemaIncompatible` because those schemas forbid `<LclInstrm>`.
4. **Postal addresses (`payment-info.creditor-postal-address`, `credit-transfer.postal-address`, `direct-debit.postal-address`):** Preserves literal `"0"` values (such as ground floor `"0"` or building `"0"`) and emits credit transfer `<PstlAdr>` whenever any supported field is non-empty, even without `<Ctry>` or `<AdrLine>`.
5. **Direct debit sequence type (`payment-info.sequence-type`):** Uses a closed SEPA enum (`FRST`, `RCUR`, `OOFF`, `FNAL`) and rejects any other value with `ErrInvalidArgument`.
6. **Optional BIC handling (`agent.bic-optional`):** Rejects explicit empty-string BICs (`String("")`) with `ErrInvalidArgument`, rejects missing BICs on BIC-only variant 2 schemas unless `WithOmitAgentIfBICMissing(true)` is set, and omits optional `<CdtrAgt>` on `pain.001.003.03` instead of emitting schema-invalid `NOTPROVIDED`.
7. **Mandate amendments (`direct-debit.amendments`):** Always emits `<OrgnlMndtId>` before `<OrgnlDbtrAcct>` per ISO 20022 XSD order, and places `SMNDA` under `<OrgnlDbtrAgt>` (or `<IBAN>` under `<OrgnlDbtrAcct>`) on `pain.008.002.02` and `pain.008.003.02`.
8. **Monetary amounts (`value.amount`):** Enforces positive SEPA transaction amounts (`1` to `99_999_999_999` cents) and checked `int64` arithmetic without floating-point division or overflow.
9. **Default text sanitisation (`sanitization.default`):** Uses an independently authored EPC217-08 and Unicode European Latin transliteration table rather than copying PHP's LGPL table.
10. **Atomic convenience builders (`builder.convenience-api`):** Failed `RenderXML` attempts leave the builder uncorrupted so retrying never duplicates `<PmtInf>` blocks; output is a UTF-8 XML string with no mutable DOM handle; both SCT and SDD builders accept optional remittance and structured reference issuer consistently.
11. **Pre-render structural validation (`validation.transfer-file`):** Rejects empty direct debit payment blocks and direct debit transactions missing `<MndtId>` or `<DtOfSgntr>` with typed pre-render errors.
12. **Built-in schema validation (`validation.xsd`):** Validates all 23 supported ISO 20022 schemas in pure Go without bundling third-party XSD files or linking C `libxml2`. Default variant 1 validation follows base ISO 20022 rules; pass `WithPaymentPolicy(true)` to enforce positive whole-cent SEPA amount limits (`0.01` to `999999999.99`) and the 18-digit aggregate ceiling across all currencies, or `WithStrictEPC(true)` for full EPC132-08 / EPC130-08 / EPC131-08 rules (`EUR` only, 70-character party names, at most 2 `<AdrLine>` entries, and EPC creditor scheme syntax).

## Provenance

This package is an independent implementation of the behaviour of
[digitick/sepa-xml](https://github.com/php-sepa-xml/php-sepa-xml), which is licensed under LGPL-3.0-or-later. It was written from
public specifications and from the observed behaviour of the PHP package, and contains no code from it.
The parity fixtures are outputs recorded by running the PHP package.

## Installation and configuration

Install the module with Go 1.27 or newer:

```sh
go get github.com/bowerbird-si/laravel-go-sepa-xml
```

Import `github.com/bowerbird-si/laravel-go-sepa-xml` (`package sepaxml`) for framework-free XML generation, or register `github.com/bowerbird-si/laravel-go-sepa-xml/laravelsepaxml` in a Laravel for Go application. See the [guide](docs/index.md) for configuration, recipes, and security notes.

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-sepa-xml` | `go.laravel.com` v0.4.0 | v0.4.0 | v0.4.0 | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
19 tests · 85 PHP fixtures · 4 fuzz targets (counted by `kit readme`)
<!-- /kit:counts -->

<!-- kit:related -->
## Related packages

- [`laravel-rust-sepa-xml`](https://github.com/bowerbird-si/laravel-rust-sepa-xml): the Rust version of this package.
<!-- /kit:related -->

## Contributing

Issues and pull requests are welcome, of any size: bug reports, failing test cases, docs fixes, new
features. Contributions written with AI coding agents are welcome too; please say what you checked. Run
`scripts/kit ci` before opening a pull request, and see [CONTRIBUTING.md](CONTRIBUTING.md). If you aren't
sure, open an issue first.

## Credits

Follows the behaviour of [digitick/sepa-xml](https://github.com/php-sepa-xml/php-sepa-xml); see [Provenance](#provenance).

## Status and licence

Maintenance status: active.

<!-- kit:licence -->
Licence: [MIT](LICENSE).
<!-- /kit:licence -->

Community package, not affiliated with Laravel.
