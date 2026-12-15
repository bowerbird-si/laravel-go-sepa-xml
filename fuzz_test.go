package sepaxml

import (
	"encoding/xml"
	"errors"
	"strconv"
	"strings"
	"testing"
)

func FuzzSanitize(f *testing.F) {
	f.Add("Äpfel Öl Über Straße")
	f.Add("Café \x00\xff😀\u202e")
	f.Fuzz(func(t *testing.T, input string) {
		sanitizer := DefaultSanitizer()
		got := sanitizer.Sanitize(input)
		for _, r := range got {
			if !basicLatin(r) {
				t.Fatalf("unexpected character U+%04X", r)
			}
		}
		if sanitizer.Sanitize(got) != got {
			t.Fatal("default sanitizer is not idempotent")
		}
	})
}

func FuzzCustomSanitizerBoundary(f *testing.F) {
	f.Add("<InjectedTag>&'\"\r</InjectedTag>")
	f.Add("control\x00")
	f.Add("broken\xff")
	f.Add(strings.Repeat("x", 257))
	f.Fuzz(func(t *testing.T, output string) {
		h, p, tx := fixtureCredit()
		tx.RemittanceInformation = "remittance"
		custom := CustomSanitizer(func(s string) string {
			if s == "remittance" {
				return output
			}
			return s
		})
		data, err := creditXML(t, h, p, tx, WithLimits(Limits{MaxStringBytes: 256}), WithSanitizer(custom))
		expected := checkString(output, "Ustrd", 256)
		switch {
		case expected != nil:
			requireError(t, err, expected.Unwrap(), "Ustrd")
		case output == "":
			requireError(t, err, ErrInvalidConfiguration, "Ustrd")
		default:
			mustFixture(t, err)
			decoder := xml.NewDecoder(strings.NewReader(data))
			for {
				token, err := decoder.Token()
				if err != nil {
					t.Fatal("cannot read escaped remittance")
				}
				if start, ok := token.(xml.StartElement); ok && start.Name.Local == "Ustrd" {
					var text string
					mustFixture(t, decoder.DecodeElement(&text, &start))
					if text != output {
						t.Fatal("escaped remittance did not round-trip")
					}
					return
				}
			}
		}
	})
}

func FuzzParseMessageFormatAndAmount(f *testing.F) {
	f.Add("PAIN.008.001.09", int64(1))
	f.Add("pain.001.001.99", int64(MaxControlSumCents))
	f.Add("pain.008.001.\xff9", int64(-1))
	f.Fuzz(func(t *testing.T, name string, cents int64) {
		format, err := ParseMessageFormat(name)
		if err == nil {
			if format.MessageName() != name {
				t.Fatal("format spelling changed")
			}
			roundTrip, err := ParseMessageFormat(format.CanonicalName())
			mustFixture(t, err)
			if format.Type() == "pain" && format.IsSupported() != roundTrip.IsSupported() {
				t.Fatal("lowercase pain format support changed after canonicalization")
			}
			if format.Type() != "pain" && format.IsSupported() {
				t.Fatal("non-lowercase pain format reported supported")
			}
		} else if !errors.Is(err, ErrInvalidFormat) {
			t.Fatal("unexpected message format error")
		}
		amount, err := FormatAmount(cents)
		if cents < 0 || cents > MaxControlSumCents {
			requireError(t, err, ErrInvalidAmount, "Amount")
			return
		}
		mustFixture(t, err)
		whole, frac, ok := strings.Cut(amount, ".")
		if !ok || len(frac) != 2 || !allBytes(whole, asciiDigit) || !allBytes(frac, asciiDigit) {
			t.Fatal("invalid decimal output")
		}
		value, err := strconv.ParseInt(whole+frac, 10, 64)
		mustFixture(t, err)
		if value != cents {
			t.Fatal("amount did not round-trip")
		}
	})
}

func FuzzRenderAndValidateXML(f *testing.F) {
	f.Add("Example & <Payee>", int64(42), false)
	f.Add("Café Montréal", int64(1), true)
	f.Add("<!DOCTYPE Document [<!ENTITY x SYSTEM 'urn:test'>]>", int64(MaxAmountCents), true)
	f.Add(`<?xml encoding="UTF-8"?><Document/>`, int64(100), false)
	f.Add(`<?xml version="1.0" encoding="UTF-8"?>`+"\n"+
		`<Document xmlns="urn:iso:std:iso:20022:tech:xsd:pain.001.001.09" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">`+
		`<CstmrCdtTrfInitn><GrpHdr><MsgId>M1</MsgId><CreDtTm>2026-06-15T10:30:00+00:00</CreDtTm><NbOfTxs>1</NbOfTxs><CtrlSum>1.00</CtrlSum><InitgPty><Nm>Example Corp</Nm></InitgPty></GrpHdr>`+
		`<PmtInf><PmtInfId>P1</PmtInfId><PmtMtd>TRF</PmtMtd><NbOfTxs>1</NbOfTxs><CtrlSum>1.00</CtrlSum><PmtTpInf><SvcLvl><Cd>SEPA</Cd></SvcLvl></PmtTpInf><ReqdExctnDt><Dt>2026-06-20</Dt></ReqdExctnDt><Dbtr><Nm>Example Corp</Nm></Dbtr><DbtrAcct><Id><IBAN>BE00000000000000</IBAN></Id><Ccy>EUR</Ccy></DbtrAcct><DbtrAgt><FinInstnId><BICFI>TESTBEB0XXX</BICFI></FinInstnId></DbtrAgt><ChrgBr>SLEV</ChrgBr>`+
		`<CdtTrfTxInf><PmtId><EndToEndId>E1</EndToEndId></PmtId><Amt><InstdAmt Ccy="EUR">1.00</InstdAmt></Amt><CdtrAgt><FinInstnId><BICFI>TESTBEB0</BICFI></FinInstnId></CdtrAgt><Cdtr><Nm>Jane Van Placeholder</Nm></Cdtr><CdtrAcct><Id><IBAN>BE00000000000001</IBAN></Id></CdtrAcct></CdtTrfTxInf></PmtInf></CstmrCdtTrfInitn></Document>`, int64(100), false)
	f.Fuzz(func(t *testing.T, input string, cents int64, debit bool) {
		limits := Limits{MaxStringBytes: 512, MaxXMLBytes: 16 * 1024}
		var (
			format MessageFormat
			data   string
			err    error
		)
		if debit {
			format = DefaultDirectDebitFormat()
			h, p, tx := fixtureDebit()
			tx.Counterparty.Name, tx.EndToEndID, tx.AmountCents = input, "REFERENCE", cents
			p.Transactions = []DirectDebitTransaction{tx}
			file := NewDirectDebitFile(h, WithLimits(limits), WithSanitizer(DisabledSanitizer()))
			if addErr := file.AddPayment(p); addErr != nil {
				err = addErr
			} else {
				data, err = file.RenderXML()
			}
		} else {
			format = DefaultCreditTransferFormat()
			h, p, tx := fixtureCredit()
			tx.Counterparty.Name, tx.EndToEndID, tx.AmountCents = input, "REFERENCE", cents
			p.Transactions = []CreditTransferTransaction{tx}
			file := NewCreditTransferFile(h, WithLimits(limits), WithSanitizer(DisabledSanitizer()))
			if addErr := file.AddPayment(p); addErr != nil {
				err = addErr
			} else {
				data, err = file.RenderXML()
			}
		}
		validInput := input != "" && checkString(input, "Nm", limits.MaxStringBytes) == nil && ValidateTransactionAmount(cents) == nil
		if validInput {
			if err != nil {
				t.Fatalf("known-valid input failed to render: %v", err)
			}
			if len(data) > limits.MaxXMLBytes {
				t.Fatalf("rendered XML exceeded MaxXMLBytes: %d > %d", len(data), limits.MaxXMLBytes)
			}
			withinSchema := textLength(140)(input)
			assertSchema(t, data, format, withinSchema, WithPaymentPolicy(true), WithValidationLimits(limits))
			if withinSchema {
				// Single-rule mutations must fail validation.
				mutated := strings.Replace(data, "<NbOfTxs>1</NbOfTxs>", "<NbOfTxs>2</NbOfTxs>", 1)
				assertSchema(t, mutated, format, false, WithPaymentPolicy(true), WithValidationLimits(limits))
			}
		} else {
			var detail *Error
			if err == nil || data != "" || !errors.As(err, &detail) {
				t.Fatalf("expected typed render failure for invalid input, got data=%d err=%v", len(data), err)
			}
		}
		verdict, valErr := ValidateXML(input, format, WithPaymentPolicy(true), WithValidationLimits(limits))
		if valErr != nil && verdict.Valid {
			t.Fatal("validation returned success and an error")
		}
		if verdict.Valid {
			if valErr != nil || len(input) > limits.MaxXMLBytes {
				t.Fatal("valid raw XML violated invariants")
			}
			dec := xml.NewDecoder(strings.NewReader(strings.TrimPrefix(input, "\uFEFF")))
			for {
				tok, decErr := dec.Token()
				if decErr != nil {
					if decErr.Error() == "EOF" {
						break
					}
					t.Fatalf("valid raw XML failed independent decode: %v", decErr)
				}
				if _, isDir := tok.(xml.Directive); isDir {
					t.Fatal("valid raw XML contained a directive")
				}
			}
		}
	})
}
