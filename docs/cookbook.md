# Cookbook

Complete recipes for multi-batch SEPA credit transfers, recurring direct debits with mandate amendments, German DK bank profiles, and Laravel for Go HTTP downloads.

## Multi-batch credit transfer with structured SCOR reference

**Goal:** Build one `pain.001.001.09` file containing multiple payment batches, explicit batch booking flags, and an ISO 11649 structured creditor reference (`SCOR`).

**Setup:** Uses only `github.com/bowerbird-si/laravel-go-sepa-xml`.

```go
dueDate, err := sepaxml.ParseDate("2026-06-20")
if err != nil {
	return "", err
}

builder := sepaxml.NewCreditTransferBuilder(sepaxml.GroupHeader{
	MessageID:           "MSG-PAYROLL-2026-06",
	InitiatingPartyName: "Example Corp",
})

if err := builder.AddPayment("invoices", sepaxml.CreditTransferPayment{
	PaymentInfo: sepaxml.PaymentInfo{
		ID:           "PMT-INV-001",
		DueDate:      dueDate,
		BatchBooking: sepaxml.Bool(true),
		Origin: sepaxml.Party{
			Name: "Example Corp",
			IBAN: "BE00000000000000",
			BIC:  sepaxml.String("TESTBEB0XXX"),
		},
	},
}); err != nil {
	return "", err
}

if err := builder.AddTransaction("invoices", sepaxml.CreditTransferTransaction{
	Transaction: sepaxml.Transaction{
		AmountCents: 19995,
		EndToEndID:  "E2E-INV-001",
		Counterparty: sepaxml.Party{
			Name: "Jane Van Placeholder",
			IBAN: "BE00000000000001",
			BIC:  sepaxml.String("TESTBEB0"),
		},
		CreditorReference:     "RF00123456",
		CreditorReferenceType: "ISO",
	},
}); err != nil {
	return "", err
}

xmlOutput, err := builder.RenderXML()
if err != nil {
	return "", err
}
verdict, err := builder.ValidateSchema(sepaxml.WithStrictEPC(true))
if err != nil || !verdict.Valid {
	return "", fmt.Errorf("schema validation failed: %v %v", err, verdict.Errors)
}
return xmlOutput, nil
```

**How it works and pitfalls:** When `CreditorReference` is non-empty, `sepaxml` emits `<RmtInf><Strd><CdtrRefInf>` with code `SCOR` and omits `<Ustrd>`, matching EPC132-08 rules forbidding both in one transaction. Calling `builder.RenderXML()` a second time returns the cached XML string idempotently.

## Direct debit collection with mandate amendment (SMNDA)

**Goal:** Collect a recurring SEPA Direct Debit (`RCUR`) where the debtor changed both mandate identifier and bank account, emitting valid ISO 20022 `<AmdmntInfDtls>` ordering.

**Setup:** Uses `github.com/bowerbird-si/laravel-go-sepa-xml`.

```go
collectionDate, err := sepaxml.ParseDate("2026-06-25")
if err != nil {
	return "", err
}
signDate, err := sepaxml.ParseDate("2026-01-15")
if err != nil {
	return "", err
}

builder := sepaxml.NewDirectDebitBuilder(sepaxml.GroupHeader{
	MessageID:           "MSG-SDD-2026-06",
	InitiatingPartyName: "Example Corp",
})

if err := builder.AddPayment("subscriptions", sepaxml.DirectDebitPayment{
	PaymentInfo: sepaxml.PaymentInfo{
		ID:      "PMT-SUB-001",
		DueDate: collectionDate,
		Origin: sepaxml.Party{
			Name: "Example Corp",
			IBAN: "BE00000000000000",
			BIC:  sepaxml.String("TESTBEB0XXX"),
		},
	},
	SequenceType: sepaxml.RCUR,
	CreditorID:   "BE00ZZZ0000000001",
}); err != nil {
	return "", err
}

if err := builder.AddTransaction("subscriptions", sepaxml.DirectDebitTransaction{
	Transaction: sepaxml.Transaction{
		AmountCents: 3000,
		EndToEndID:  "E2E-SUB-001",
		Counterparty: sepaxml.Party{
			Name: "Jane Van Placeholder",
			IBAN: "BE00000000000001",
			BIC:  sepaxml.String("TESTBEB0"),
		},
	},
	MandateID:            "MNDT-NEW-001",
	MandateSignDate:      signDate,
	OriginalMandateID:    "MNDT-OLD-001",
	AmendedDebtorAccount: true,
}); err != nil {
	return "", err
}

return builder.RenderXML()
```

**How it works and pitfalls:** On variant 1 (`pain.008.001.xx`), `sepaxml` emits `<OrgnlMndtId>` followed by `<OrgnlDbtrAcct><Id><Othr><Id>SMNDA</Id></Othr></Id></OrgnlDbtrAcct>`. On `pain.008.002.02` and `pain.008.003.02`, `SMNDA` moves automatically under `<OrgnlDbtrAgt><FinInstnId><Othr><Id>SMNDA</Id></Othr></FinInstnId></OrgnlDbtrAgt>` to stay XSD-valid.

## German DK IBAN-only profile (`pain.001.001.03`)

**Goal:** Produce a German Banking Industry Committee (DK) credit transfer without `<GrpHdr><CtrlSum>` and without `<DbtrAgt>` / `<CdtrAgt>` when BICs are absent.

**Setup:** Pass `WithFormat(sepaxml.Pain00100103())`, `WithOmitGroupHeaderControlSum(true)`, and `WithOmitAgentIfBICMissing(true)`.

```go
dueDate, err := sepaxml.ParseDate("2026-06-20")
if err != nil {
	return "", err
}

file := sepaxml.NewCreditTransferFile(
	sepaxml.GroupHeader{
		MessageID:           "MSG-DK-001",
		InitiatingPartyName: "Example Corp",
	},
	sepaxml.WithFormat(sepaxml.Pain00100103()),
	sepaxml.WithOmitGroupHeaderControlSum(true),
	sepaxml.WithOmitAgentIfBICMissing(true),
)

if err := file.AddPayment(sepaxml.CreditTransferPayment{
	PaymentInfo: sepaxml.PaymentInfo{
		ID:      "PMT-DK-001",
		DueDate: dueDate,
		Origin: sepaxml.Party{
			Name: "Example Corp",
			IBAN: "DE00000000000000000000",
			// BIC left nil for IBAN-only flow.
		},
	},
	Transactions: []sepaxml.CreditTransferTransaction{
		{
			Transaction: sepaxml.Transaction{
				AmountCents: 7500,
				EndToEndID:  "E2E-DK-001",
				Counterparty: sepaxml.Party{
					Name: "Placeholder Holdings",
					IBAN: "DE00000000000000000001",
				},
			},
		},
	},
}); err != nil {
	return "", err
}

return file.RenderXML()
```

**How it works and pitfalls:** Because base ISO 20022 XSDs require `<DbtrAgt>`, `ValidateXML` reports the omitted agent under base ISO rules; only enable `WithOmitAgentIfBICMissing(true)` when targeting a bank profile that accepts omitted agents. Leave `BIC` as `nil` (never `sepaxml.String("")`, which fails with `ErrInvalidArgument`).

## Laravel for Go download endpoint

**Goal:** Register `laravelsepaxml.Package` once and return a generated SEPA XML file as a hardened download response from an HTTP route.

**Setup:** Requires `go.laravel.com` v0.3.0 and `github.com/bowerbird-si/laravel-go-sepa-xml/laravelsepaxml`.

```go
package routes

import (
	"github.com/bowerbird-si/laravel-go-sepa-xml"
	"github.com/bowerbird-si/laravel-go-sepa-xml/laravelsepaxml"
	"go.laravel.com/web"
)

func ExportPayout(r *web.Request) *web.Response {
	dueDate, err := sepaxml.ParseDate("2026-06-20")
	if err != nil {
		return web.Fail(err)
	}

	svc := laravelsepaxml.From(r)
	builder := svc.CreditTransfer("MSG-WEB-001")
	if err := builder.AddPayment("payout", sepaxml.CreditTransferPayment{
		PaymentInfo: sepaxml.PaymentInfo{
			ID:      "PMT-WEB-001",
			DueDate: dueDate,
			Origin: sepaxml.Party{
				Name: "Example Corp",
				IBAN: "BE00000000000000",
				BIC:  sepaxml.String("TESTBEB0XXX"),
			},
		},
	}); err != nil {
		return web.Fail(err)
	}
	if err := builder.AddTransaction("payout", sepaxml.CreditTransferTransaction{
		Transaction: sepaxml.Transaction{
			AmountCents: 1500,
			Counterparty: sepaxml.Party{
				Name: "Jane Van Placeholder",
				IBAN: "BE00000000000001",
				BIC:  sepaxml.String("TESTBEB0"),
			},
			RemittanceInformation: "Invoice 2026-100",
		},
	}); err != nil {
		return web.Fail(err)
	}
	xmlBody, err := builder.RenderXML()
	if err != nil {
		return web.Fail(err)
	}
	resp, err := laravelsepaxml.DownloadResponse("payout-2026-06.xml", xmlBody)
	if err != nil {
		return web.Fail(err)
	}
	return resp
}
```

**How it works and pitfalls:** `laravelsepaxml.DownloadResponse` rejects filenames containing quotes, control characters, spaces, or path separators, and sets `Content-Type: application/xml; charset=utf-8`, `X-Content-Type-Options: nosniff`, and `Cache-Control: private, no-store`.
