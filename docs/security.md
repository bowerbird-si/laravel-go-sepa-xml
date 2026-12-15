# Security

Review the trust boundaries, input limits, XML escaping guarantees, and application responsibilities when generating SEPA payment files from untrusted input.

For the full threat analysis, see [`design/threat-model.md`](../design/threat-model.md). To report a vulnerability privately, follow [`SECURITY.md`](../SECURITY.md).

## Trust boundaries

Every caller-supplied string, identifier, date, amount, download filename, and custom sanitiser callback output is treated as untrusted input crossing into a financial instruction file.

### What `laravel-go-sepa-xml` enforces

- **Unconditional XML escaping:** Every element text node escapes `&`, `<`, and `>`; every attribute value escapes `&`, `<`, `>`, `"`, and `'`. Element names come only from compile-time ISO 20022 constants. No DTDs, `<!DOCTYPE`, or entity declarations are ever emitted, and `ValidateXML` rejects `xml.Directive` tokens.
- **Post-sanitiser boundary:** Even when you pass `DisabledSanitizer()` or `CustomSanitizer(fn)`, `sepaxml` checks UTF-8 validity (`ErrInvalidEncoding`), `MaxStringBytes` (`ErrLimitExceeded`), and XML 1.0 legal runes (`ErrInvalidXMLCharacter`) on the string returned by the callback before writing XML.
- **Default EPC217-08 restriction:** `DefaultSanitizer()` restricts sanitised text fields strictly to `[A-Za-z0-9/\-?:().,'+ ]`, mapping unmapped code points (including bidirectional override characters, newlines, tabs, and control runes) to ASCII space (`0x20`).
- **Bounded resource limits:** Defaults cap payment blocks at `10_000`, total transactions at `100_000`, serialized XML at `64 MiB`, and individual strings at `4096` bytes (both before and after sanitisation). Serialization and validation run in linear time with no backtracking regular expressions.
- **Exact integer money arithmetic:** Amounts use `int64` minor units (`1..=99_999_999_999` cents) with overflow-checked control sum accumulation and ASCII integer formatting (never floats).
- **Atomic builder finalization:** A failed `RenderXML` call never mutates builder state or duplicates `<PmtInf>` blocks on retry.
- **Privacy-safe errors:** `*sepaxml.Error` and `ValidationError` never echo raw IBANs, BICs, creditor IDs, names, or amounts.
- **Hardened HTTP download headers:** `laravelsepaxml.DownloadResponse` restricts filenames to safe ASCII tokens (no CR/LF, quotes, spaces, or path separators) and sets `Content-Type: application/xml; charset=utf-8`, `X-Content-Type-Options: nosniff`, and `Cache-Control: private, no-store`.

### What your application must still do

- **Authorise payment creation and downloads:** Enforce authentication, role checks, and dual-approval workflows before generating or serving SEPA XML files.
- **Validate domain ownership and IBAN checksums:** `ValidateXML` validates ISO 20022 `IBAN2007Identifier` syntax and structure; verify account ownership, MOD-97 IBAN checksums, and mandate consent against your own records before initiating transfers.
- **Audit custom or disabled sanitisers:** If you disable `DefaultSanitizer()`, your application is responsible for EPC217-08 character-set compliance expected by your bank.
- **Tune limits for multi-tenant endpoints:** Lower `Limits` via `WithLimits(...)` or `laravelsepaxml.Config.Limits` on endpoints reachable by untrusted or lower-privilege users.
