package sepaxml_test

import (
	"strings"
	"testing"

	"github.com/bowerbird-si/laravel-go-sepa-xml"
)

func TestCookbookRecipes(t *testing.T) {
	t.Run("multi-batch credit transfer with structured SCOR reference", func(t *testing.T) {
		dueDate, err := sepaxml.ParseDate("2026-06-20")
		if err != nil {
			t.Fatal(err)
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
			t.Fatal(err)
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
			t.Fatal(err)
		}
		xmlOutput, err := builder.RenderXML()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(xmlOutput, "<Cd>SCOR</Cd>") || !strings.Contains(xmlOutput, "<Ref>RF00123456</Ref>") {
			t.Fatalf("unexpected SCOR XML:\n%s", xmlOutput)
		}
		verdict, err := builder.ValidateSchema(sepaxml.WithStrictEPC(true))
		if err != nil || !verdict.Valid {
			t.Fatalf("strict EPC validation failed: err=%v errors=%v", err, verdict.Errors)
		}
	})

	t.Run("direct debit with mandate amendment SMNDA", func(t *testing.T) {
		collectionDate, err := sepaxml.ParseDate("2026-06-25")
		if err != nil {
			t.Fatal(err)
		}
		signDate, err := sepaxml.ParseDate("2026-01-15")
		if err != nil {
			t.Fatal(err)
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
			t.Fatal(err)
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
			t.Fatal(err)
		}
		xmlOutput, err := builder.RenderXML()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(xmlOutput, "<OrgnlMndtId>MNDT-OLD-001</OrgnlMndtId>") || !strings.Contains(xmlOutput, "<Id>SMNDA</Id>") {
			t.Fatalf("unexpected amendment XML:\n%s", xmlOutput)
		}
		verdict, err := builder.ValidateSchema(sepaxml.WithStrictEPC(true))
		if err != nil || !verdict.Valid {
			t.Fatalf("strict EPC validation failed: err=%v errors=%v", err, verdict.Errors)
		}
	})

	t.Run("german DK IBAN-only profile", func(t *testing.T) {
		dueDate, err := sepaxml.ParseDate("2026-06-20")
		if err != nil {
			t.Fatal(err)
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
			t.Fatal(err)
		}
		xmlOutput, err := file.RenderXML()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(xmlOutput, "<DbtrAgt>") || strings.Contains(xmlOutput, "<CdtrAgt>") {
			t.Fatalf("expected omitted agents in DK profile:\n%s", xmlOutput)
		}
	})
}
