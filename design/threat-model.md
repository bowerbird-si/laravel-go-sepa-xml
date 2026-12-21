# Threat model: `laravel-go-sepa-xml`

This document records the Go-specific threat model for `laravel-go-sepa-xml` (root package `sepaxml` and Laravel adapter `laravelsepaxml`), aligned with the shared security design at [`bowerbird-si/laravel-rust-sepa-xml@91e854b` — `design/threat-model.md`](https://github.com/bowerbird-si/laravel-rust-sepa-xml/blob/91e854b0c022b6e04e9e545fd6ab2a16d4c7fc32/design/threat-model.md).

## 1. Assets and trust boundary

`laravel-go-sepa-xml` generates ISO 20022 SEPA XML payment initiation files (`pain.001` credit transfers and `pain.008` direct debits) submitted directly to banks and clearing houses. Caller-supplied strings, identifiers, dates, amounts, filenames, and custom sanitiser callback outputs cross an untrusted boundary into financial instructions.

Assets to protect:
- **Financial instruction integrity** — Untrusted text or buggy custom sanitiser callbacks must never inject XML elements, close tags, alter amounts, redirect IBANs, duplicate `<PmtInf>` blocks, or corrupt `<NbOfTxs>` / `<CtrlSum>`.
- **Process availability** — No panics, out-of-bounds slices, `int64` overflows, or unbounded memory growth under large batches, adversarial inputs, or expanding callbacks.
- **Banking data privacy** — Errors returned by validation, serialization, or the Laravel adapter must never echo raw IBANs, BICs, creditor identifiers, amounts, or counterparty names.

## 2. Input contract and resource limits

Every file builder, direct serializer, and schema validator enforces bounded `Limits` (configurable via `WithLimits`, zero fields fall back to `DefaultLimits()`):

- `MaxPaymentBlocks`: `10_000` `<PmtInf>` blocks per file (`ErrLimitExceeded`).
- `MaxTransactions`: `100_000` total transactions across all payment blocks (`ErrLimitExceeded`).
- `MaxXMLBytes`: `64 MiB` (`64 * 1024 * 1024` bytes) serialized output cap enforced incrementally during writing (`ErrLimitExceeded`).
- `MaxStringBytes`: `4096` bytes enforced **both** on raw caller input before sanitisation **and** on the string returned by any sanitiser callback (`ErrLimitExceeded`), as well as on XML attribute values (including `xmlns` and `xsi:schemaLocation`) during validation.
- **Address-line preflight cap:** At most `16` input entries per `PostalAddress.Lines` (including empty entries and unused creditor address lines) and field byte limits are enforced before copying/snapshotting on `AddPayment`, `ReplacePayment`, and `AddTransaction` (`ErrLimitExceeded`).
- **Date/time formatting guard:** `CreationDateTimeFormat` and `DueDateFormat` short-circuit on failed checks and bound worst-case timezone-name (`MST`) expansion before calling `time.Format`.
- **XML lexical pre-scan bounds:** `ValidateXML` runs a single-pass linear pre-scan before `encoding/xml` allocates tokens, capping per-element attributes at `16`, start-tag size, character-data size, and comments, enforcing XML 1.0 declaration syntax, rejecting `<!DOCTYPE`/`<!ENTITY` directives, rejecting surrogate and forbidden control character references on the original bytes, and enforcing W3C Namespaces 1.0 reserved prefix rules.
- **Linear time complexity:** Single $O(n)$ serialization and validation pass with no backtracking regular expressions.

## 3. Threats and Go mitigations

### 3.1 XML injection and malformed XML output
- All XML output goes through a dedicated writer (`xml_writer.go`) using compile-time constant ISO 20022 tag names.
- Text nodes unconditionally escape `&` (`&amp;`), `<` (`&lt;`), and `>` (`&gt;`); attribute values unconditionally escape `&`, `<`, `>`, `"` (`&quot;`), and `'` (`&apos;`).
- Every string written to XML (whether sanitised, unsanitised, disabled-sanitiser, or returned from a custom callback) is checked for XML 1.0 legal runes; forbidden control characters (`U+0000`–`U+0008`, `U+000B`, `U+000C`, `U+000E`–`U+001F`, `U+FFFE`, `U+FFFF`) fail with `ErrInvalidXMLCharacter`.
- Never emits DTDs, `<!DOCTYPE`, entity declarations, or external entity references. The built-in XML validator explicitly rejects `xml.Directive` tokens (`<!DOCTYPE`, `<!ENTITY`).

### 3.2 Character-set sanitisation bypass and custom callback boundary
- Raw sanitizable inputs receive `utf8.ValidString` (`ErrInvalidEncoding`) and `MaxStringBytes` (`ErrLimitExceeded`) checks before sanitisation.
- Default sanitisation (`DefaultSanitizer`) restricts output strictly to EPC217-08 SEPA Basic Latin (`[A-Za-z0-9/\-?:().,'+ ]`), mapping every unmapped rune (including bidi override characters, tabs, newlines, and forbidden control runes) to a single ASCII space (`0x20`).
- Emitted pass-through fields (`DisabledSanitizer`), unsanitised fields, and custom sanitiser callback outputs are validated with `utf8.ValidString` (`ErrInvalidEncoding`), `MaxStringBytes` (`ErrLimitExceeded`), and XML 1.0 legal runes (`ErrInvalidXMLCharacter`) before XML escaping. Skipped optional fields (such as unused `<Ustrd>` when `<Strd>` takes precedence) still undergo input UTF-8 and byte-length checks. Bidi control runes are XML 1.0 legal and can survive pass-through or custom callbacks when default sanitisation is disabled.
- All text processing iterates by `rune`, never raw byte offsets.
- Sanitiser configuration is per-document / per-builder (no package-global mutable state), avoiding data races under concurrent requests. Custom callbacks allocate before their return value can be checked and run while the file or builder mutex is held, so callbacks must not re-enter the same instance.

### 3.3 Monetary precision loss, negative amounts, and integer overflow
- Amounts are strictly `int64` minor currency units (cents); floating-point types are never used.
- Transaction amounts must satisfy `1 <= cents <= 99_999_999_999` (`0.01` to `999999999.99`), rejecting zero, negative, or oversized amounts with `ErrInvalidAmount`.
- Control sums accumulate with explicit overflow checks against `MaxControlSumCents` (`999_999_999_999_999_999`, 18 total digits in ISO 20022 `DecimalNumber`).
- Formatting computes `cents / 100` and `cents % 100` directly in ASCII without floats or locale settings.

### 3.4 Failed-render retry duplication and double-finalization
- `CreditTransferBuilder` and `DirectDebitBuilder` render from read-only views and run built-in validation (respecting German DK `WithOmitAgentIfBICMissing` and explicit custom `DueDateFormat`) before transitioning to the finalized state or caching the XML string.
- If `RenderXML` fails rendering or validation, the builder remains unfinalized and unmutated; retrying after fixing the batch emits each `<PmtInf>` block exactly once.
- After `RenderXML` succeeds, subsequent `RenderXML` calls return the cached string idempotently, and subsequent mutations fail with `ErrAlreadyFinalized`.

### 3.5 Schema-invalid identifiers and variant mismatches
- `Date` rejects impossible calendar dates (no silent rollover).
- Explicit empty-string BICs (`String("")`) fail with `ErrInvalidArgument` rather than emitting `<BIC/>` or `<BICFI/>`.
- Unsupported `pain` formats outside the 23-format catalogue fail with `ErrUnsupportedFormat` at render and validation time.
- Variant-incompatible combinations (such as `<LclInstrm>` on SCT variants 2/3, missing BIC on BIC-only variant 2 schemas without the omit flag, or strict EPC `pain.008` files using `COR1` or mixing `CORE` and `B2B` schemes) fail validation (`ErrSchemaIncompatible` or `ValidationError`). Strict EPC requires a non-blank `<TwnNm>` and a valid `<Ctry>` unless the address contains only `<AdrLine>` elements and an optional `<Ctry>`.
- Financial identifiers are never silently truncated.

### 3.6 Privacy in error messages and Laravel integration hardening
- `*Error` and `ValidationError` messages report only field names, payment/transaction indices, and rule identifiers—never raw IBANs, BICs, creditor IDs, names, or amounts.
- `laravelsepaxml.Package.Register` validates configured formats, limits, and default initiating-party strings at application startup.
- `laravelsepaxml.DownloadResponse` validates/sanitizes the download filename against CR/LF, quotes, spaces, control characters, and path separators, and sets `Content-Type: application/xml; charset=utf-8`, `X-Content-Type-Options: nosniff`, and `Cache-Control: private, no-store`.
- Note: on 32-bit `GOARCH=386`, the root `sepaxml` core builds and passes all tests; `laravelsepaxml` is excluded from `test-386` because `go.laravel.com@v0.4.0/pagination` uses a 64-bit integer constant that overflows `int` on 386.

### 3.7 Fuzz targets
The test suite includes Go native fuzz targets (`fuzz_test.go`) with committed seed corpora under `testdata/fuzz/`:
1. `FuzzSanitize` — default EPC217-08 text sanitiser on arbitrary byte strings.
2. `FuzzCustomSanitizerBoundary` — custom callback post-validation and XML escaping boundary (invalid UTF-8, XML control chars, tag injection, oversized expansion).
3. `FuzzParseMessageFormatAndAmount` — message format parser and amount formatter.
4. `FuzzRenderAndValidateXML` — full credit-transfer and direct-debit XML rendering + built-in ISO 20022 schema validator on arbitrary inputs.
