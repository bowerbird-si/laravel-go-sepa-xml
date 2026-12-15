# Troubleshooting

Diagnose common errors returned by `sepaxml` builders, direct files, built-in schema validation, and the `laravelsepaxml` download helper.

## Common errors

| Symptom | Cause | Fix |
| --- | --- | --- |
| `errors.Is(err, sepaxml.ErrInvalidArgument)` on `BIC` or `BICFI` | `Party.BIC` was set to `sepaxml.String("")` instead of `nil`. | Leave `Party.BIC` as `nil` for IBAN-only transfers; only wrap non-empty BIC strings with `sepaxml.String(...)`. |
| `errors.Is(err, sepaxml.ErrSchemaIncompatible)` on `LclInstrm` | Payment-block or transaction `LocalInstrumentCode` / `LocalInstrumentProprietary` was set on `pain.001.002.03` or `pain.001.003.03`. | Remove local instrument fields for SCT variants 2/3, or switch to variant 1 (`sepaxml.Pain00100109()`). |
| `errors.Is(err, sepaxml.ErrSchemaIncompatible)` on `BIC` | A `nil` BIC was supplied on a variant 2 schema (`pain.001.002.03` or `pain.008.002.02`) without opting into agent omission. | Supply valid BICs, use a variant 1 or variant 3 format, or opt into `sepaxml.WithOmitAgentIfBICMissing(true)` if your bank profile accepts omitted agents. |
| `errors.Is(err, sepaxml.ErrInvalidAmount)` | `AmountCents` is `<= 0` or `> 99_999_999_999`, or the aggregate `<CtrlSum>` exceeds `999_999_999_999_999_999` cents. | Convert amounts to positive `int64` minor units (cents) before constructing transactions; split oversized batches across files. |
| `errors.Is(err, sepaxml.ErrAlreadyFinalized)` | `AddPayment`, `ReplacePayment`, or `AddTransaction` was called on a builder after `RenderXML` (or a valid `ValidateSchema`) succeeded. | Create a new builder for additional payments; repeated `RenderXML` calls on the finalized builder return the cached XML. |
| `errors.Is(err, sepaxml.ErrInvalidXMLCharacter)` | An unsanitised field (such as `MessageID` or `Address.Lines`), a disabled sanitiser, or a custom sanitiser callback produced an XML 1.0 illegal control rune (`U+0000`–`U+0008`, `U+000B`, `U+000C`, `U+000E`–`U+001F`, `U+FFFE`, `U+FFFF`). | Strip control characters from identifiers before passing them, or use `sepaxml.DefaultSanitizer()` on text fields. |
| `errors.Is(err, sepaxml.ErrInvalidEncoding)` | A Go string contained invalid UTF-8 bytes, either in caller input or returned by a custom sanitiser callback. | Validate or decode non-UTF-8 upstream input (for example ISO-8859-1) into valid UTF-8 before passing it to `sepaxml`. |
| `errors.Is(err, sepaxml.ErrLimitExceeded)` | Document exceeded `MaxPaymentBlocks` (`10_000`), `MaxTransactions` (`100_000`), `MaxXMLBytes` (`64 MiB`), or `MaxStringBytes` (`4096`) before or after sanitisation. | Split large batches into multiple files, verify custom callbacks do not expand text excessively, or raise limits explicitly via `sepaxml.WithLimits(...)`. |
| `ValidateXML` fails on a German DK file with omitted agents | Base ISO 20022 XSDs require `<DbtrAgt>` / `<CdtrAgt>`, so `WithOmitAgentIfBICMissing(true)` intentionally produces profile-specific XML. | Validate against your bank's DK profile schema when agent omission is enabled, or disable agent omission to emit `<Othr><Id>NOTPROVIDED</Id></Othr>`. |
| `laravelsepaxml.DownloadResponse` returns `ErrInvalidArgument` | Filename was empty, longer than 255 bytes, contained spaces, quotes, control characters, `/`, `\`, `;`, or `..`, or `xmlBody` was empty. | Pass a plain ASCII filename such as `"sepa-payout-2026-06.xml"` and non-empty UTF-8 XML. |

## Frequently asked questions

### Why does `error.Error()` not show the bad IBAN or name?

By design. Payment errors often land in logs, traces, and alert channels. `*sepaxml.Error` reports the field name, zero-based payment/transaction index, and violated rule without echoing sensitive banking data.

### How do I make `<CreDtTm>` and default due dates deterministic in tests?

Pass `sepaxml.WithClock(func() time.Time { return fixedTime })` to `NewCreditTransferBuilder`, `NewDirectDebitBuilder`, `NewCreditTransferFile`, `NewDirectDebitFile`, or `laravelsepaxml.Config.Clock`.

### Why does `ParseDate` reject `"15.01.2026"`?

`ParseDate` enforces strict ISO 8601 `YYYY-MM-DD` dates. Use `ParseFlexibleDate` when accepting `DD.MM.YYYY` user input alongside `YYYY-MM-DD`; both reject impossible calendar dates such as `"2026-02-31"`.
