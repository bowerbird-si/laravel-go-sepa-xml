package sepaxml

import (
	"encoding/xml"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func creditXML(t testing.TB, h GroupHeader, p CreditTransferPayment, tx CreditTransferTransaction, opts ...Option) (string, error) {
	t.Helper()
	p.Transactions = []CreditTransferTransaction{tx}
	f := NewCreditTransferFile(h, opts...)
	if err := f.AddPayment(p); err != nil {
		return "", err
	}
	return f.RenderXML()
}

func TestValueBounds(t *testing.T) {
	for _, cents := range []int64{-1, 0, MaxAmountCents + 1} {
		requireError(t, ValidateTransactionAmount(cents), ErrInvalidAmount, "Amount")
	}
	for _, cents := range []int64{MinAmountCents, MaxAmountCents} {
		mustFixture(t, ValidateTransactionAmount(cents))
	}
	s, err := FormatAmount(MaxControlSumCents)
	mustFixture(t, err)
	if s != "9999999999999999.99" {
		t.Fatal(s)
	}
	_, err = FormatAmount(MaxControlSumCents + 1)
	requireError(t, err, ErrInvalidAmount, "Amount")
	_, sumErr := addCents(MaxControlSumCents, 1)
	requireError(t, sumErr, ErrInvalidAmount, "CtrlSum")

	for _, input := range []string{"2026-02-29", "2026-06-00", "2026-13-01", "0000-01-01", "2026-6-01", " 2026-06-01", "2026-06-01T00:00:00", "2026-06-01\x00"} {
		_, err := ParseDate(input)
		requireError(t, err, ErrInvalidArgument, "Date")
	}
	for _, input := range []string{"2024-02-29", "29.02.2024"} {
		got, err := ParseFlexibleDate(input)
		mustFixture(t, err)
		if got.Year() != 2024 || got.Month() != time.February || got.Day() != 29 || got.AddDays(1).String() != "2024-03-01" ||
			got.Format("02.01.2006") != "29.02.2024" {
			t.Fatal(got)
		}
	}
	d, err := NewDate(9999, time.December, 31)
	mustFixture(t, err)
	if !d.AddDays(1).IsZero() || !d.AddDays(noMaximum).IsZero() {
		t.Fatal("out-of-range date")
	}
}

func TestLimits(t *testing.T) {
	h, p, tx := fixtureCredit()
	p.Transactions = []CreditTransferTransaction{tx}
	f := NewCreditTransferFile(h, WithLimits(Limits{MaxPaymentBlocks: 1}))
	mustFixture(t, f.AddPayment(p))
	requireError(t, f.AddPayment(p), ErrLimitExceeded, "PmtInf")

	b := NewCreditTransferBuilder(h, WithLimits(Limits{MaxTransactions: 1}))
	mustFixture(t, b.AddPayment("batch", p))
	requireError(t, b.AddTransaction("batch", tx), ErrLimitExceeded, "Transactions")
	requireError(t, b.AddPayment("another", p), ErrLimitExceeded, "Transactions")
	two := p
	two.Transactions = append(two.Transactions, tx)
	requireError(t, b.ReplacePayment("batch", two), ErrLimitExceeded, "Transactions")
	result, err := b.ValidateSchema()
	mustFixture(t, err)
	if !result.Valid {
		t.Fatal(result.Errors)
	}

	f = NewCreditTransferFile(h, WithLimits(Limits{MaxStringBytes: -1}))
	requireError(t, f.AddPayment(p), ErrInvalidArgument, "MaxStringBytes")
	data, err := creditXML(t, h, p, tx)
	mustFixture(t, err)
	rendered, err := creditXML(t, h, p, tx, WithLimits(Limits{MaxXMLBytes: len(data)}))
	mustFixture(t, err)
	if rendered != data {
		t.Fatal("exact byte limit changed XML")
	}
	rendered, err = creditXML(t, h, p, tx, WithLimits(Limits{MaxXMLBytes: len(data) - 1}))
	requireError(t, err, ErrLimitExceeded, "XML")
	if rendered != "" {
		t.Fatal("partial XML was returned")
	}
	_, err = ValidateXML(data, DefaultCreditTransferFormat(), WithValidationLimits(Limits{MaxXMLBytes: len(data) - 1}))
	requireError(t, err, ErrLimitExceeded, "XML")

	f = NewCreditTransferFile(h)
	mustFixture(t, f.AddPayment(p))
	mustFixture(t, f.AddPayment(p))
	double, err := f.RenderXML()
	mustFixture(t, err)
	_, err = ValidateXML(double, f.Format(), WithValidationLimits(Limits{MaxTransactions: 1}))
	requireError(t, err, ErrLimitExceeded, "Transactions")
	_, err = ValidateXML(double, f.Format(), WithValidationLimits(Limits{MaxPaymentBlocks: 1}))
	requireError(t, err, ErrLimitExceeded, "PmtInf")
	_, err = ValidateXML(data, f.Format(), WithValidationLimits(Limits{MaxStringBytes: 16}))
	requireError(t, err, ErrLimitExceeded, "CreDtTm")
}

func TestSanitizerBoundaryAndPrivacy(t *testing.T) {
	for _, test := range []struct {
		name, input string
		sanitize    Sanitizer
		cause       error
	}{
		{"input UTF-8", "Private\xffName", DefaultSanitizer(), ErrInvalidEncoding},
		{"multibyte input", strings.Repeat("é", 20), DefaultSanitizer(), ErrLimitExceeded},
		{"callback UTF-8", "Private Name", CustomSanitizer(func(string) string { return "\xff" }), ErrInvalidEncoding},
		{"callback XML rune", "Private Name", CustomSanitizer(func(string) string { return "\ufffe" }), ErrInvalidXMLCharacter},
		{"callback expansion", "Private Name", CustomSanitizer(func(string) string { return strings.Repeat("x", 33) }), ErrLimitExceeded},
		{"disabled XML rune", "Private\x01Name", DisabledSanitizer(), ErrInvalidXMLCharacter},
	} {
		t.Run(test.name, func(t *testing.T) {
			h, p, tx := fixtureCredit()
			tx.Counterparty.Name = test.input
			tx.EndToEndID = "E2E"
			tx.Counterparty.BIC = String("TESTBEB0")
			sanitizer := test.sanitize
			// Limit custom failure to the intended transaction field.
			if sanitizer.fn != nil {
				fn := sanitizer.fn
				sanitizer = CustomSanitizer(func(s string) string {
					if s == test.input {
						return fn(s)
					}
					return s
				})
			}
			_, err := creditXML(t, h, p, tx, WithSanitizer(sanitizer), WithLimits(Limits{MaxStringBytes: 32}))
			detail := requireError(t, err, test.cause, "Nm")
			if detail.PaymentIndex() != 0 || detail.TransactionIndex() != 0 {
				t.Fatal("missing error location")
			}
			for _, private := range []string{test.input, tx.Counterparty.IBAN, *tx.Counterparty.BIC, "Private Name", "12345", "123.45"} {
				if strings.Contains(err.Error(), private) {
					t.Fatal("error disclosed payment data")
				}
			}
		})
	}
	t.Run("default sanitizer replaces control chars in sanitized fields", func(t *testing.T) {
		h, p, tx := fixtureCredit()
		tx.Counterparty.Name = "Private\x00Name"
		xmlOut, err := creditXML(t, h, p, tx)
		mustFixture(t, err)
		if !strings.Contains(xmlOut, "<Nm>Private Name</Nm>") {
			t.Fatalf("expected control char replaced with space, got:\n%s", xmlOut)
		}
	})
	t.Run("unsanitized field rejects control chars even with default sanitizer", func(t *testing.T) {
		h, p, tx := fixtureCredit()
		h.MessageID = "MSG\x001"
		_, err := creditXML(t, h, p, tx)
		requireError(t, err, ErrInvalidXMLCharacter, "MsgId")
	})
	h, p, tx := fixtureCredit()
	tx.Counterparty.BIC = String("INVALID-BIC")
	raw, err := creditXML(t, h, p, tx)
	mustFixture(t, err)
	verdict, err := ValidateXML(raw, DefaultCreditTransferFormat())
	mustFixture(t, err)
	if verdict.Valid || len(verdict.Errors) == 0 {
		t.Fatal("invalid BIC passed")
	}
	for _, private := range []string{tx.Counterparty.IBAN, *tx.Counterparty.BIC, tx.Counterparty.Name, "123.45"} {
		if strings.Contains(verdict.Errors[0].Error(), private) {
			t.Fatal("validation disclosed payment data")
		}
	}
}

func TestStrictEPCAndVersionBoundaries(t *testing.T) {
	h, p, tx := fixtureCredit()
	tx.Counterparty.Name = strings.Repeat("A", 71)
	tx.EndToEndID = "E2E"
	tx.Currency = "CHF"
	s, err := creditXML(t, h, p, tx)
	mustFixture(t, err)
	f := DefaultCreditTransferFormat()
	assertSchema(t, s, f, true)
	assertSchema(t, s, f, false, WithStrictEPC(true))
	assertSchema(t, strings.Replace(s, tx.Counterparty.Name, "Short Name", 1), f, false, WithStrictEPC(true))
	assertSchema(t, strings.Replace(s, "CHF", "EUR", 1), f, false, WithStrictEPC(true))

	h, p, tx = fixtureCredit()
	p.Origin.BIC = String("TESTBEB0")
	tx.Counterparty.BIC = String("TESTBEB0")
	tx.UETR = "00000000-0000-4000-8000-000000000001"
	tx.Address = PostalAddress{FloorNumber: "0", StreetName: "Example Lane"}
	for _, test := range []struct {
		f                      MessageFormat
		modern, wrapped, floor bool
	}{
		{Pain00100103(), false, false, false}, {Pain00100104(), true, false, false},
		{Pain00100107(), true, false, false}, {Pain00100108(), true, true, false}, {Pain00100109(), true, true, true},
		{Pain00100203(), false, false, false}, {Pain00100303(), false, false, false},
	} {
		s, err := creditXML(t, h, p, tx, WithFormat(test.f))
		mustFixture(t, err)
		assertSchema(t, s, test.f, true)
		if strings.Contains(s, "<BICFI>") != test.modern || strings.Contains(s, "<Dt>") != test.wrapped ||
			strings.Contains(s, "<Flr>") != test.floor || strings.Contains(s, "<UETR>") != test.floor {
			t.Fatalf("incorrect version gating for %s", test.f)
		}
	}
	unsupported, err := ParseMessageFormat("pain.001.001.99")
	mustFixture(t, err)
	_, err = creditXML(t, h, p, tx, WithFormat(unsupported))
	requireError(t, err, ErrUnsupportedFormat, "MessageFormat")
	_, err = ValidateXML(s, unsupported)
	requireError(t, err, ErrUnsupportedFormat, "MessageFormat")
	_, err = creditXML(t, h, p, tx, WithFormat(DefaultDirectDebitFormat()))
	requireError(t, err, ErrSchemaIncompatible, "MessageFormat")
}

func TestLegacyBICAndInstruments(t *testing.T) {
	h, p, tx := fixtureCredit()
	_, err := creditXML(t, h, p, tx, WithFormat(Pain00100203()))
	requireError(t, err, ErrSchemaIncompatible, "BIC")
	data, err := creditXML(t, h, p, tx, WithFormat(Pain00100303()))
	mustFixture(t, err)
	assertSchema(t, data, Pain00100303(), true)
	if strings.Count(data, "NOTPROVIDED") != 1 || strings.Contains(data, "<CdtrAgt>") {
		t.Fatal("SCT variant 3 agent rules")
	}
	p.LocalInstrumentCode = CORE
	_, err = creditXML(t, h, p, tx, WithFormat(Pain00100303()))
	requireError(t, err, ErrSchemaIncompatible, "LclInstrm")
	p.LocalInstrumentCode = ""
	p.Origin.BIC = String("TESTBEB0")
	tx.LocalInstrumentProprietary = "LOCAL"
	_, err = creditXML(t, h, p, tx, WithFormat(Pain00100203()))
	requireError(t, err, ErrSchemaIncompatible, "LclInstrm")

	h, dp, dt := fixtureDebit()
	dp.LocalInstrumentCode = COR1
	dt.OriginalDebtorIBAN = "DE00000000000000000000"
	dp.Transactions = []DirectDebitTransaction{dt}
	f := NewDirectDebitFile(h, WithFormat(Pain00800302()))
	mustFixture(t, f.AddPayment(dp))
	data, err = f.RenderXML()
	mustFixture(t, err)
	if !strings.Contains(data, "<OrgnlDbtrAcct>") || strings.Contains(data, "<OrgnlDbtrAgt>") {
		t.Fatal("legacy original IBAN placement")
	}
	assertSchema(t, data, f.Format(), false)
	assertSchema(t, strings.Replace(data, ">COR1<", ">CORE<", 1), f.Format(), true)
	dp.SequenceType = SequenceType("RPRE")
	f = NewDirectDebitFile(h)
	mustFixture(t, f.AddPayment(dp))
	requireError(t, f.Validate(), ErrInvalidArgument, "SeqTp")
}

func TestSafeXMLAndArithmetic(t *testing.T) {
	h, p, tx := fixtureCredit()
	attack := "<Probe a=\"x\">& '\r</Probe>"
	tx.RemittanceInformation = "source"
	const customText = "source"
	sanitizer := CustomSanitizer(func(s string) string {
		if s == customText {
			return attack
		}
		return s
	})
	data, err := creditXML(t, h, p, tx, WithSanitizer(sanitizer))
	mustFixture(t, err)
	if strings.Contains(data, "<Probe") || strings.Contains(data, "\r") ||
		!strings.Contains(data, `&lt;Probe a="x"&gt;&amp; '&#13;&lt;/Probe&gt;`) {
		t.Fatal("text did not escape XML")
	}
	assertSchema(t, data, DefaultCreditTransferFormat(), true)
	var w xmlWriter
	w.maxBytes = 100
	w.leaf("text", "x", xmlAttribute{"attr", "&<>\042'\t\n\r"})
	if !strings.Contains(w.output.String(), `attr="&amp;&lt;&gt;&quot;&apos;&#9;&#10;&#13;"`) {
		t.Fatal("attribute escaping")
	}
	var element struct {
		Attr string `xml:"attr,attr"`
	}
	if err := xml.Unmarshal([]byte(w.output.String()), &element); err != nil || element.Attr != "&<>\042'\t\n\r" {
		t.Fatal("attribute failed to round-trip")
	}

	f := DefaultCreditTransferFormat()
	for _, invalid := range []string{
		strings.Replace(data, "<Document", "<!DOCTYPE Document [<!ENTITY x SYSTEM 'file:///unavailable'>]>\n<Document", 1),
		strings.Replace(data, "<CstmrCdtTrfInitn>", "<CstmrCdtTrfInitn xmlns=\"urn:different\">", 1),
		strings.Replace(data, "<CtrlSum>123.45</CtrlSum>", "<CtrlSum>123.46</CtrlSum>", 1),
		strings.Replace(data, "<NbOfTxs>1</NbOfTxs>", "<NbOfTxs>2</NbOfTxs>", 1),
		strings.Replace(data, `Ccy="EUR"`, `Ccy="EUR" Ccy="EUR"`, 1),
		strings.Replace(data, "<EndToEndId>", "<InstrId></InstrId><EndToEndId>", 1),
		strings.Replace(data, "<EndToEndId>", "<EndToEndId><Nm>Example</Nm>", 1),
		strings.Replace(data, "<Dt>", "<Dt>2026-02-31</Dt><Dt>", 1),
		data + "<Document/>",
	} {
		assertSchema(t, invalid, f, false)
	}
	for _, bad := range []struct {
		data  string
		cause error
	}{{data + "\xff", ErrInvalidEncoding}, {data + "\x00", ErrInvalidXMLCharacter}} {
		_, err := ValidateXML(bad.data, f)
		requireError(t, err, bad.cause, "XML")
	}
	base := strings.ReplaceAll(data, "123.45", "0.012345")
	assertSchema(t, base, f, false)
	base = strings.ReplaceAll(data, "123.45", "0.01234")
	assertSchema(t, base, f, true)
	assertSchema(t, base, f, false, WithStrictEPC(true))
}

func TestBuilderAtomicAndSnapshots(t *testing.T) {
	h, p, tx := fixtureCredit()
	b := NewCreditTransferBuilder(h)
	p.Origin.BIC = String("TESTBEB0")
	p.Transactions = []CreditTransferTransaction{tx}
	p.Transactions[0].Counterparty.IBAN = "PRIVATE-INVALID-IBAN"
	mustFixture(t, b.AddPayment("batch", p))
	*p.Origin.BIC = ""
	p.Transactions[0] = tx
	snapshot, ok := b.Payment("batch")
	if !ok || snapshot.Transactions[0].Counterparty.IBAN != "PRIVATE-INVALID-IBAN" {
		t.Fatal("shared payment storage")
	}
	*snapshot.Origin.BIC = ""
	result, err := b.ValidateSchema()
	mustFixture(t, err)
	if result.Valid {
		t.Fatal("invalid batch passed")
	}
	p.Origin.BIC = String("TESTBEB0")
	mustFixture(t, b.ReplacePayment("batch", p))
	result, err = b.ValidateSchema()
	mustFixture(t, err)
	if !result.Valid {
		t.Fatal(result.Errors)
	}
	requireError(t, b.ReplacePayment("batch", p), ErrAlreadyFinalized, "Builder")
	requireError(t, b.AddTransaction("batch", tx), ErrAlreadyFinalized, "Builder")
	requireError(t, b.AddPayment("new", p), ErrAlreadyFinalized, "Builder")
}

func TestConcurrentBuildersAndSanitizers(t *testing.T) {
	h, p, tx := fixtureCredit()
	tx.RemittanceInformation = "Café #1"
	const count = 24
	b := NewCreditTransferBuilder(h)
	mustFixture(t, b.AddPayment("batch", p))
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		wg.Go(func() {
			if err := b.AddTransaction("batch", tx); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for i := 0; i < count; i++ {
		wg.Go(func() {
			data, err := b.RenderXML()
			if err != nil || strings.Count(data, "<CdtTrfTxInf>") != count {
				t.Errorf("concurrent render: %v", err)
			}
			disabled, err := creditXML(t, h, p, tx, WithSanitizer(DisabledSanitizer()))
			if err != nil || !strings.Contains(disabled, "Café #1") {
				t.Errorf("concurrent disabled sanitizer: %v", err)
			}
			reset, err := creditXML(t, h, p, tx, WithSanitizer(DisabledSanitizer()), WithSanitizer(DefaultSanitizer()))
			if err != nil || !strings.Contains(reset, "Cafe  1") {
				t.Errorf("concurrent sanitizer reset: %v", err)
			}
		})
	}
	wg.Wait()
	if err := b.AddTransaction("batch", tx); !errors.Is(err, ErrAlreadyFinalized) {
		t.Fatal(err)
	}
}

func TestLegacyOrganizationAndConvenienceRemittance(t *testing.T) {
	h, p, tx := fixtureCredit()
	h.InitiatingPartyID = "ORG-1"
	h.InitiatingPartyScheme = "CUST"
	h.Issuer = "Example Registry"
	p.Origin.BIC = String("TESTBEB0")
	tx.Counterparty.BIC = String("TESTBEB0")
	for _, format := range []MessageFormat{Pain00100203(), Pain00100303()} {
		data, err := creditXML(t, h, p, tx, WithFormat(format))
		mustFixture(t, err)
		assertSchema(t, data, format, true)
		if !strings.Contains(data, "<OrgId>") || strings.Index(data, "<SchmeNm>") > strings.Index(data, "<Issr>") {
			t.Fatal("initiating party identifier must be wrapped and ordered in legacy variants")
		}
	}
	h, dp, dt := fixtureDebit()
	builder := NewDirectDebitBuilder(h)
	mustFixture(t, builder.AddPayment("batch", dp))
	mustFixture(t, builder.AddTransaction("batch", dt))
	dt.CreditorReference = "REFERENCE"
	dt.CreditorReferenceType = "ISO"
	dt.RemittanceInformation = "Unstructured"
	mustFixture(t, builder.AddTransaction("batch", dt))
	data, err := builder.RenderXML()
	mustFixture(t, err)
	assertSchema(t, data, builder.Format(), true)
	if strings.Count(data, "<RmtInf>") != 1 || !strings.Contains(data, "<Issr>ISO</Issr>") || strings.Contains(data, "<Ustrd>") {
		t.Fatal("optional remittance or structured reference precedence was lost")
	}
}
