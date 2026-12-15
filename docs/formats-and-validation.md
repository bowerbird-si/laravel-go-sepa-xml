# Formats and validation

Choose among all 23 ISO 20022 `pain.001` and `pain.008` message formats, configure bank profiles, and validate generated XML against base ISO 20022 or strict EPC rules.

## Supported message formats

Pass a format constructor to `sepaxml.WithFormat(...)`, or parse a string with `sepaxml.ParseMessageFormat`.

| Message family | Supported formats | Default |
| --- | --- | --- |
| Credit transfer (`pain.001`) | `pain.001.001.03` through `pain.001.001.10`, `pain.001.001.12`, `pain.001.002.03`, `pain.001.003.03` | `pain.001.001.09` (`Pain00100109()`) |
| Direct debit (`pain.008`) | `pain.008.001.02` through `pain.008.001.11`, `pain.008.002.02`, `pain.008.003.02` | `pain.008.001.09` (`Pain00800109()`) |

`ParseMessageFormat` accepts any syntactically valid `aaaa.ddd.ddd.dd` identifier so callers can inspect unknown formats, while `RenderXML` and `ValidateXML` reject formats outside the 23-entry catalogue with `sepaxml.ErrUnsupportedFormat`.

## Version-gated XML behaviour

The serializer selects XML elements automatically for the configured `(subtype, variant, version)`:

- **Bank code tag:** `<BIC>` on `pain.001.001.03`, `pain.008.001.02`, and variants 2 and 3; `<BICFI>` on `pain.001.001.04+` and `pain.008.001.03+`.
- **Execution date:** plain `<ReqdExctnDt>YYYY-MM-DD</ReqdExctnDt>` on `pain.001` variant 1 below v8 and variants 2/3; wrapped `<ReqdExctnDt><Dt>YYYY-MM-DD</Dt></ReqdExctnDt>` on `pain.001.001.08+`. Direct debit `<ReqdColltnDt>` is always plain `ISODate`.
- **`<UETR>` and `<PstlAdr><Flr>`:** emitted on `pain.001.001.09+` and `pain.008.001.08+`.
- **Variants 2 and 3 (`002` / `003`):** restrict `<PstlAdr>` to `<Ctry>` and `<AdrLine>` (no structured street/building/postal/town elements), omit `<InstrPrty>`, reject `<LclInstrm>` on `pain.001`, require BICs on variant 2 unless `WithOmitAgentIfBICMissing(true)` is set, omit optional `<CdtrAgt>` when BIC is absent on `pain.001.003.03`, and place direct debit `SMNDA` under `<OrgnlDbtrAgt>`.

## Bank-profile options

| Option | Effect |
| --- | --- |
| `WithSchemaLocation(false)` | Omits `xsi:schemaLocation` on `<Document>` for portals that reject it |
| `WithOmitGroupHeaderControlSum(true)` | Omits `<GrpHdr><CtrlSum>` while keeping `<PmtInf><CtrlSum>` (German DK profile) |
| `WithOmitAgentIfBICMissing(true)` | Omits `<DbtrAgt>` and `<CdtrAgt>` when `BIC` is `nil` (German DK profile) |
| `WithSanitizer(...)` | Selects `DefaultSanitizer()`, `CustomSanitizer(fn)`, or `DisabledSanitizer()` |
| `WithLimits(...)` | Overrides payment block, transaction, XML byte, or single-string byte limits |
| `WithClock(fn)` | Injects a deterministic clock for default `<CreDtTm>` and builder default due dates |

## Built-in ISO 20022 and strict EPC validation

Every file and builder exposes `ValidateSchema`, and `sepaxml.ValidateXML` validates any rendered XML string directly without C `libxml2` or bundled third-party XSD files:

```go
result, err := sepaxml.ValidateXML(xmlOutput, sepaxml.Pain00100109())
if err != nil {
	return err // structural, encoding, DTD, or resource limit error
}
if !result.Valid {
	for _, violation := range result.Errors {
		// Safe to log: contains only static XML path and rule description.
		log.Println(violation.Path(), violation.Rule(), violation.Message())
	}
}
```

`ValidateXML` supports three validation tiers:

1. **Base ISO 20022 mode (default on variant 1):** Validates XML 1.0 well-formedness (strict XML declaration, forbidden directives, non-surrogate XML 1.0 character references, W3C reserved namespace bindings), exact XSD child sequence order, version-gated elements, field datatypes, transaction counts, and 18-digit aggregate control-sum limits. Matches ISO 20022 XSD rules, which permit non-`EUR` currencies (such as `CHF`) and up to 5 fractional digits on variant 1.
2. **Payment-policy mode (`sepaxml.WithPaymentPolicy(true)`):** Adds positive whole-cent SEPA transaction amount bounds (`0.01` to `999999999.99`, at most 2 fractional digits) and the `9999999999999999.99` aggregate ceiling (even when `<GrpHdr><CtrlSum>` is omitted) while still permitting non-`EUR` ISO 4217 currencies on variant 1.
3. **Strict EPC mode (`sepaxml.WithStrictEPC(true)`):** Enables payment-policy mode plus EPC132-08 / EPC130-08 / EPC131-08 scheme constraints:
   - Party names `<Nm>` capped at 70 characters (base ISO variant 1 allows 140).
   - Unstructured postal `<AdrLine>` capped at 2 lines (base ISO variant 1 allows 7).
   - Currency `@Ccy` restricted to `EUR`.
   - `<CdtrSchmeId>` checked against the EPC `RestrictedPersonIdentifierSEPA` pattern.

## Error sentinels

Inspect errors with `errors.Is` and optional field/index detail with `errors.As` into `*sepaxml.Error`:

| Sentinel | Meaning |
| --- | --- |
| `ErrInvalidFormat` | Malformed message format syntax (not `aaaa.ddd.ddd.dd`) |
| `ErrUnsupportedFormat` | Well-formed format outside the 23 supported `pain` schemas |
| `ErrInvalidArgument` | Invalid enum, invalid calendar date, explicit empty BIC `String("")`, duplicate or unknown payment name |
| `ErrInvalidAmount` | Transaction amount outside `1..=99_999_999_999` cents or control sum overflow |
| `ErrInvalidConfiguration` | Missing payment blocks, empty payment block, missing required field (`MsgId`, `IBAN`, `SeqTp`, `CdtrSchmeId`, `MndtId`, `DtOfSgntr`) |
| `ErrSchemaIncompatible` | Model option forbidden by the chosen schema variant (for example `LclInstrm` on `pain.001.002.03` or missing BIC on variant 2) |
| `ErrAlreadyFinalized` | Mutating a convenience builder after a successful `RenderXML` or valid `ValidateSchema` |
| `ErrLimitExceeded` | Exceeded `MaxPaymentBlocks`, `MaxTransactions`, `MaxXMLBytes`, or `MaxStringBytes` |
| `ErrInvalidEncoding` | Malformed UTF-8 in caller input or custom sanitiser output |
| `ErrInvalidXMLCharacter` | XML 1.0 forbidden control character in an unsanitised field, disabled sanitiser, or custom callback output |
