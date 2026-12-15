# Security

Review the trust boundaries, input limits, XML escaping guarantees, and application responsibilities when generating SEPA payment files from untrusted input.

For the full threat analysis, see [`design/threat-model.md`](../design/threat-model.md). To report a vulnerability privately, follow [`SECURITY.md`](../SECURITY.md).

## Trust boundaries

Every caller-supplied string, identifier, date, amount, download filename, and custom sanitiser callback output is treated as untrusted input crossing into a financial instruction file.

### What `laravel-go-sepa-xml` enforces

- **Unconditional XML escaping and lexical validation:** Every element text node escapes `&`, `<`, and `>`; every attribute value escapes `&`, `<`, `>`, `"`, and `'`. Element names come only from compile-time ISO 20022 constants. No DTDs, `<!DOCTYPE`, or entity declarations are ever emitted. `ValidateXML` runs a linear-time lexical pre-scan before decoding that enforces XML 1.0 declaration syntax, rejects `<!DOCTYPE` / `<!ENTITY`, rejects surrogate and control character references (`&#xD800;`, `&#0;`), enforces W3C reserved namespace prefix rules, and caps tag size and attribute count (`16` per element).
- **Sanitiser contract and custom callback boundary:** Raw sanitizable fields receive UTF-8 (`ErrInvalidEncoding`) and `MaxStringBytes` (`ErrLimitExceeded`) checks before sanitisation; `DefaultSanitizer()` converts forbidden control runes and unmapped code points to ASCII space (`0x20`). Emitted pass-through fields (`DisabledSanitizer()`), unsanitised fields, and custom sanitiser callback outputs receive UTF-8, `MaxStringBytes`, and XML 1.0 legal rune (`ErrInvalidXMLCharacter`) checks before XML escaping. Bidirectional override runes are XML-legal and can survive `DisabledSanitizer()` or custom callbacks. Custom callbacks allocate before their results are checked and run while holding the file or builder mutex, so callbacks must not re-enter the same instance.
- **Bounded resource limits and preflight caps:** Defaults cap payment blocks at `10_000`, total transactions at `100_000`, serialized XML at `64 MiB`, individual strings at `4096` bytes (both before and after sanitisation), and `PostalAddress.Lines` at `16` input entries (checked before snapshotting). Date/time formatting short-circuits on invalid layouts and bounds timezone-name expansion before calling `time.Format`. Serialization and validation run in linear time with no backtracking regular expressions.
- **Exact integer money arithmetic and payment-policy validation:** Rendering uses `int64` minor units (`1..=99_999_999_999` cents) with overflow-checked control sum accumulation and ASCII integer formatting (never floats). When validating externally supplied XML, pass `WithPaymentPolicy(true)` or `WithStrictEPC(true)` to enforce positive whole-cent bounds and the 18-digit aggregate ceiling (even when `<GrpHdr><CtrlSum>` is omitted); default base ISO variant 1 mode follows the wider ISO 20022 XSD decimal rules.
- **Atomic builder finalization:** `CreditTransferBuilder.RenderXML()` and `DirectDebitBuilder.RenderXML()` validate the rendered XML before freezing, so failed renders never mutate builder state, freeze invalid output, or duplicate `<PmtInf>` blocks on retry.
- **Privacy-safe errors:** `*sepaxml.Error` and `ValidationError` never echo raw IBANs, BICs, creditor IDs, names, or amounts.
- **Hardened Laravel integration:** `laravelsepaxml.Package.Register` validates configured formats, limits, and default initiating-party strings at startup. `laravelsepaxml.DownloadResponse` restricts filenames to safe ASCII tokens (no CR/LF, quotes, spaces, or path separators) and sets `Content-Type: application/xml; charset=utf-8`, `X-Content-Type-Options: nosniff`, and `Cache-Control: private, no-store`.

### What your application must still do

- **Authorise payment creation and downloads:** Enforce authentication, role checks, and dual-approval workflows before generating or serving SEPA XML files.
- **Validate domain ownership and IBAN checksums:** `ValidateXML` validates ISO 20022 `IBAN2007Identifier` syntax and structure; verify account ownership, MOD-97 IBAN checksums, and mandate consent against your own records before initiating transfers.
- **Audit custom or disabled sanitisers:** If you disable `DefaultSanitizer()`, your application is responsible for EPC217-08 character-set compliance expected by your bank.
- **Tune limits for multi-tenant endpoints:** Lower `Limits` via `WithLimits(...)` or `laravelsepaxml.Config.Limits` on endpoints reachable by untrusted or lower-privilege users.
