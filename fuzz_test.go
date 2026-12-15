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
			if format.IsSupported() != roundTrip.IsSupported() {
				t.Fatal("format support changed after canonicalization")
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
			mustFixture(t, file.AddPayment(p))
			data, err = file.RenderXML()
		} else {
			format = DefaultCreditTransferFormat()
			h, p, tx := fixtureCredit()
			tx.Counterparty.Name, tx.EndToEndID, tx.AmountCents = input, "REFERENCE", cents
			data, err = creditXML(t, h, p, tx, WithLimits(limits), WithSanitizer(DisabledSanitizer()))
		}
		if err == nil {
			withinSchema := textLength(140)(input)
			assertSchema(t, data, format, withinSchema, WithValidationLimits(limits))
		} else {
			var detail *Error
			if data != "" || !errors.As(err, &detail) {
				t.Fatal("unexpected render failure")
			}
		}
		verdict, err := ValidateXML(input, format, WithValidationLimits(limits))
		if err != nil && verdict.Valid {
			t.Fatal("validation returned success and an error")
		}
	})
}
