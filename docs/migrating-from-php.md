# Migrating from PHP

Map `digitick/sepa-xml` 3.2.0 classes and options to `laravel-go-sepa-xml`, and review every deliberate behavioural difference before switching production payment exports.

## Before and after

In PHP (`digitick/sepa-xml`):

```php
$credit = TransferFileFacadeFactory::createCustomerCredit('MSG-1', 'Example Corp');
$credit->addPaymentInfo('expenses', [
    'id'                => 'PMT-1',
    'debtorName'        => 'Example Corp',
    'debtorAccountIBAN' => 'BE00000000000000',
    'debtorAgentBIC'    => 'TESTBEB0XXX',
    'dueDate'           => '2026-06-20',
]);
$credit->addTransfer('expenses', [
    'amount'                => 1250,
    'creditorIban'          => 'BE00000000000001',
    'creditorBic'           => 'TESTBEB0',
    'creditorName'          => 'Jane Van Placeholder',
    'remittanceInformation' => 'Invoice 2026-001',
]);
$xml = $credit->asXML();
```

In Go (`sepaxml`):

```go
dueDate, _ := sepaxml.ParseDate("2026-06-20")
builder := sepaxml.NewCreditTransferBuilder(sepaxml.GroupHeader{
	MessageID:           "MSG-1",
	InitiatingPartyName: "Example Corp",
})
_ = builder.AddPayment("expenses", sepaxml.CreditTransferPayment{
	PaymentInfo: sepaxml.PaymentInfo{
		ID:      "PMT-1",
		DueDate: dueDate,
		Origin: sepaxml.Party{
			Name: "Example Corp",
			IBAN: "BE00000000000000",
			BIC:  sepaxml.String("TESTBEB0XXX"),
		},
	},
})
_ = builder.AddTransaction("expenses", sepaxml.CreditTransferTransaction{
	Transaction: sepaxml.Transaction{
		AmountCents: 1250,
		Counterparty: sepaxml.Party{
			Name: "Jane Van Placeholder",
			IBAN: "BE00000000000001",
			BIC:  sepaxml.String("TESTBEB0"),
		},
		RemittanceInformation: "Invoice 2026-001",
	},
})
xmlOutput, err := builder.RenderXML()
```

## API mapping table

| PHP (`digitick/sepa-xml`) | Go (`sepaxml`) |
| --- | --- |
| `TransferFileFacadeFactory::createCustomerCredit` | `sepaxml.NewCreditTransferBuilder` |
| `TransferFileFacadeFactory::createCustomerDirectDebit` | `sepaxml.NewDirectDebitBuilder` |
| `CustomerCreditTransferFile` | `sepaxml.NewCreditTransferFile` |
| `CustomerDirectDebitTransferFile` | `sepaxml.NewDirectDebitFile` |
| `GroupHeader` | `sepaxml.GroupHeader` |
| `PaymentInformation` | `sepaxml.CreditTransferPayment` / `sepaxml.DirectDebitPayment` |
| `CustomerCreditTransferInformation` | `sepaxml.CreditTransferTransaction` |
| `CustomerDirectDebitTransferInformation` | `sepaxml.DirectDebitTransaction` |
| `MessageFormat` | `sepaxml.MessageFormat` / `sepaxml.ParseMessageFormat` |
| `asXML()` | `RenderXML() (string, error)` |
| `validate()` / `DomBuilder::validate()` | `ValidateSchema(...)` / `sepaxml.ValidateXML(...)` |
| `StringHelper::sanitizeString` / custom callback | `sepaxml.WithSanitizer(sepaxml.DefaultSanitizer() \| CustomSanitizer(fn) \| DisabledSanitizer())` |
| German DK options (`withoutCtrlSum`, omit agent) | `sepaxml.WithOmitGroupHeaderControlSum(true)`, `sepaxml.WithOmitAgentIfBICMissing(true)` |
| `withSchemaLocation` | `sepaxml.WithSchemaLocation(bool)` |

## Deliberate differences from PHP

All 15 `diverged` abilities in [`parity.toml`](../parity.toml) are intentional fixes for XSD validity, memory/arithmetic safety, or independent licensing:

1. **Unsupported message formats (`format.parse`):** `ParseMessageFormat` parses well-formed strings outside the 23 supported `pain` versions so you can inspect them, preserves input casing, and compares against lowercase `pain` and the 23-entry lowercase supported catalogue; `RenderXML` and `ValidateXML` return `ErrUnsupportedFormat` for unsupported formats instead of emitting unverified XML.
2. **Group header organisation ID order (`group-header.initiating-party-id`):** Always emits `<Id>`, then `<SchmeNm>`, then `<Issr>`, and wraps organisation IDs in `<OrgId><Othr>` on all variants. PHP emits `<Issr>` before `<SchmeNm>` on credit transfers and bare text inside `<InitgPty><Id>` on variants 2 and 3.
3. **Local instrument on SCT variants 2/3 (`payment-info.local-instrument`, `credit-transfer.tx-payment-type`):** Setting payment-block or transaction `<LclInstrm>` on `pain.001.002.03` or `pain.001.003.03` fails with `ErrSchemaIncompatible` because those schemas disallow `<LclInstrm>`. Remove local instrument fields or use variant 1 (`pain.001.001.09`).
4. **Postal addresses (`payment-info.creditor-postal-address`, `credit-transfer.postal-address`, `direct-debit.postal-address`):** Literal `"0"` values (building `"0"`, floor `"0"`) are preserved, and credit transfer `<PstlAdr>` is emitted whenever any supported field is non-empty even if `<Ctry>` and `<AdrLine>` are omitted.
5. **Direct debit sequence type (`payment-info.sequence-type`):** Only `FRST`, `RCUR`, `OOFF`, and `FNAL` are accepted (`ParseSequenceType` returns `ErrInvalidArgument` for anything else).
6. **Optional BIC handling (`agent.bic-optional`):** Passing `sepaxml.String("")` fails with `ErrInvalidArgument` instead of emitting `<BIC/>` or `<BICFI/>`. Leave `BIC` as `nil` for IBAN-only flows. On variant 2 (`pain.001.002.03`, `pain.008.002.02`), `nil` BIC fails with `ErrSchemaIncompatible` unless `WithOmitAgentIfBICMissing(true)` is set. On `pain.001.003.03`, a `nil` creditor BIC omits `<CdtrAgt>` instead of emitting schema-invalid `NOTPROVIDED`.
7. **Mandate amendments (`direct-debit.amendments`):** Always emits `<OrgnlMndtId>` before `<OrgnlDbtrAcct>` per XSD order. On `pain.008.002.02` and `pain.008.003.02`, `AmendedDebtorAccount: true` emits `SMNDA` under `<OrgnlDbtrAgt>`, while `OriginalDebtorIBAN` alone emits `<OrgnlDbtrAcct><Id><IBAN>`.
8. **Monetary amounts (`value.amount`):** Amounts must be strictly positive (`1` to `99_999_999_999` cents) and control sums use checked `int64` arithmetic capped at 18 total digits (`999_999_999_999_999_999` cents).
9. **Default transliteration table (`sanitization.default`):** Authored independently from EPC217-08 and Unicode Latin decompositions. Basic Latin preservation, German umlauts/`ß`, and common European diacritics match PHP; rare symbols outside EPC217-08 map to ASCII space.
10. **Atomic convenience builders (`builder.convenience-api`):** Failed `RenderXML` calls never corrupt state or duplicate `<PmtInf>` blocks on retry. No mutable DOM handle is returned; parse the returned UTF-8 XML string if you need XML-DSig post-processing. Both SCT and SDD builders accept optional remittance and structured reference issuer.
11. **Direct debit pre-render validation (`validation.transfer-file`):** Empty direct debit payment blocks, missing `MandateID`, and zero `MandateSignDate` fail cleanly with `ErrInvalidConfiguration` before XML rendering.
12. **Built-in schema validation (`validation.xsd`):** Pure Go validation covers all 23 supported `pain.001` and `pain.008` schemas without bundling third-party XSD files or linking C `libxml2`. Default variant 1 mode enforces base ISO 20022 rules; pass `WithPaymentPolicy(true)` to enforce positive whole-cent SEPA amount bounds (`0.01` to `999999999.99`) and the 18-digit aggregate ceiling across all currencies, or `WithStrictEPC(true)` for full EPC rules (`EUR` only, 70-character party names, at most 2 `<AdrLine>` entries, and EPC creditor scheme syntax). For proprietary bank XSD files, validate the rendered UTF-8 XML string with an external XSD tool.

## Migration traps

- **Go time layouts:** `CreationDateTimeFormat` and `DueDateFormat` use Go time layouts (`"2006-01-02T15:04:05"`), not PHP `date()` letters (`"Y-m-d\\TH:i:s"`). The default creation timestamp layout is `sepaxml.DefaultCreationDateTimeFormat` (`"2006-01-02T15:04:05-07:00"`), which formats UTC as `+00:00`.
- **Per-builder sanitisers:** Unlike PHP's global static sanitiser configuration, Go configures sanitisers per file or builder via `sepaxml.WithSanitizer(...)`, making concurrent requests race-free.
- **No silent date rollover:** `sepaxml.ParseDate("2026-02-31")` returns `ErrInvalidArgument` instead of rolling over to March.
