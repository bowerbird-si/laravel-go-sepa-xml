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
	longFieldXML := strings.Replace(data, "<MsgId>", "<MsgId>"+strings.Repeat("A", 120), 1)
	_, err = ValidateXML(longFieldXML, f.Format(), WithValidationLimits(Limits{MaxStringBytes: 100}))
	requireError(t, err, ErrLimitExceeded, "MsgId")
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

func TestSecurityHardeningAndStrictRules(t *testing.T) {
	t.Run("preflight bounds address lines and field sizes before snapshot", func(t *testing.T) {
		h, p, tx := fixtureCredit()
		tx.Address.Lines = make([]string, maxInputAddressLines+1)
		p.Transactions = []CreditTransferTransaction{tx}
		f := NewCreditTransferFile(h)
		requireError(t, f.AddPayment(p), ErrLimitExceeded, "AdrLine")

		b := NewCreditTransferBuilder(h)
		requireError(t, b.AddPayment("batch", p), ErrLimitExceeded, "AdrLine")
		p.Transactions = nil
		mustFixture(t, b.AddPayment("batch", p))
		requireError(t, b.AddTransaction("batch", tx), ErrLimitExceeded, "AdrLine")
		badReplace := p
		badReplace.Transactions = []CreditTransferTransaction{tx}
		requireError(t, b.ReplacePayment("batch", badReplace), ErrLimitExceeded, "AdrLine")

		// Oversized ignored creditor address lines on direct debit are also rejected pre-snapshot,
		// while valid creditor address lines stay preserved in builder snapshots without emitting XML.
		dh, dp, dt := fixtureDebit()
		dp.CreditorAddress.Lines = make([]string, maxInputAddressLines+1)
		dp.Transactions = []DirectDebitTransaction{dt}
		df := NewDirectDebitFile(dh)
		requireError(t, df.AddPayment(dp), ErrLimitExceeded, "AdrLine")

		dpOK := dp
		dpOK.CreditorAddress.Lines = []string{"Suite 10"}
		db := NewDirectDebitBuilder(dh)
		mustFixture(t, db.AddPayment("sdd", dpOK))
		gotPayment, ok := db.Payment("sdd")
		if !ok || len(gotPayment.CreditorAddress.Lines) != 1 || gotPayment.CreditorAddress.Lines[0] != "Suite 10" {
			t.Fatalf("DirectDebitBuilder.Payment dropped accepted creditor address lines: %+v", gotPayment.CreditorAddress.Lines)
		}
		ddXML, err := db.RenderXML()
		mustFixture(t, err)
		if strings.Contains(ddXML, "Suite 10") {
			t.Fatal("creditor AdrLine must not be emitted on direct debit")
		}

		// Oversized field byte length rejected at AddTransaction before snapshot.
		tx2 := CreditTransferTransaction{Transaction: Transaction{Counterparty: Party{Name: strings.Repeat("A", 65), IBAN: "BE00000000000001"}, AmountCents: 100}}
		b2 := NewCreditTransferBuilder(h, WithLimits(Limits{MaxStringBytes: 64}))
		mustFixture(t, b2.AddPayment("batch", p))
		requireError(t, b2.AddTransaction("batch", tx2), ErrLimitExceeded, "Nm")
	})

	t.Run("time format short-circuit and zone expansion bound", func(t *testing.T) {
		h, p, tx := fixtureCredit()
		hugeZone := time.FixedZone(strings.Repeat("Z", 2000), 0)
		h.CreationDateTime = time.Date(2026, time.June, 15, 10, 30, 0, 0, hugeZone)
		h.CreationDateTimeFormat = "2006-01-02T15:04:05 MST"
		_, err := creditXML(t, h, p, tx, WithLimits(Limits{MaxStringBytes: 64}))
		requireError(t, err, ErrLimitExceeded, "CreDtTm")

		h2, p2, tx2 := fixtureCredit()
		h2.CreationDateTimeFormat = strings.Repeat("2006", 30)
		_, err = creditXML(t, h2, p2, tx2, WithLimits(Limits{MaxStringBytes: 64}))
		requireError(t, err, ErrLimitExceeded, "CreationDateTimeFormat")

		h3, p3, tx3 := fixtureCredit()
		p3.DueDateFormat = strings.Repeat("2006", 30)
		_, err = creditXML(t, h3, p3, tx3, WithLimits(Limits{MaxStringBytes: 64}))
		requireError(t, err, ErrLimitExceeded, "DueDateFormat")

		// Expanding non-zone token ("Monday" -> "Wednesday") caught before time.Format allocates.
		h4, p4, tx4 := fixtureCredit()
		p4.DueDateFormat = strings.Repeat("Monday", 5) // 30 bytes input -> 45 bytes formatted
		_, err = creditXML(t, h4, p4, tx4, WithLimits(Limits{MaxStringBytes: 32}))
		requireError(t, err, ErrLimitExceeded, "ReqdExctnDt")
	})

	t.Run("lexical XML declaration, reserved namespaces, surrogate refs, and token caps", func(t *testing.T) {
		h, p, tx := fixtureCredit()
		data, err := creditXML(t, h, p, tx)
		mustFixture(t, err)
		f := DefaultCreditTransferFormat()

		// Malformed XML declarations and PI target mismatches.
		for _, badDecl := range []string{
			strings.Replace(data, `<?xml version="1.0" encoding="UTF-8"?>`, `<?xml encoding="UTF-8"?>`, 1),
			strings.Replace(data, `<?xml version="1.0" encoding="UTF-8"?>`, `<?xml version="1.1" encoding="UTF-8"?>`, 1),
			strings.Replace(data, `<?xml version="1.0" encoding="UTF-8"?>`, `<?xml version="1.0" encoding="ISO-8859-1"?>`, 1),
			strings.Replace(data, `<?xml version="1.0" encoding="UTF-8"?>`, `<?XML version="1.0" encoding="UTF-8"?>`, 1),
			strings.Replace(data, `<?xml version="1.0" encoding="UTF-8"?>`, `<?xml=1?>`, 1),
			strings.Replace(data, `<?xml version="1.0" encoding="UTF-8"?>`, `<?xml/?>`, 1),
		} {
			assertSchema(t, badDecl, f, false)
		}

		// Adjacent attributes without required XML 1.0 whitespace separator.
		noAttrSpace := strings.Replace(data, `" xmlns:xsi=`, `"xmlns:xsi=`, 1)
		assertSchema(t, noAttrSpace, f, false)

		// All-whitespace character-data run capped before decoder allocation.
		hugeWhitespace := strings.Replace(data, "<CstmrCdtTrfInitn>", strings.Repeat(" ", 1000)+"<CstmrCdtTrfInitn>", 1)
		_, err = ValidateXML(hugeWhitespace, f, WithValidationLimits(Limits{MaxStringBytes: 64}))
		requireError(t, err, ErrLimitExceeded, "XML")

		// Reserved / illegal namespace bindings.
		for _, badNS := range []string{
			strings.Replace(data, `xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"`, `xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:xmlns="urn:bad"`, 1),
			strings.Replace(data, `xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"`, `xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:xml="urn:wrong"`, 1),
			strings.Replace(data, `xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"`, `xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:p="http://www.w3.org/2000/xmlns/"`, 1),
			strings.Replace(data, `xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"`, `xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:p=""`, 1),
		} {
			assertSchema(t, badNS, f, false)
		}

		// Surrogate and forbidden control character references in original bytes.
		for _, badRef := range []string{
			strings.Replace(data, "Example Corp", "Example &#xD800; Corp", 1),
			strings.Replace(data, "Example Corp", "Example &#55296; Corp", 1),
			strings.Replace(data, "Example Corp", "Example &#x00; Corp", 1),
			strings.Replace(data, "Example Corp", "Example &#1; Corp", 1),
			strings.Replace(data, "Example Corp", "Example &#xFFFE; Corp", 1),
		} {
			assertSchema(t, badRef, f, false)
		}

		// Excessive attribute count and oversized schemaLocation capped before decoder map allocation.
		var manyAttrs strings.Builder
		for i := 0; i < 20; i++ {
			manyAttrs.WriteString(` a`)
			manyAttrs.WriteString(strings.Repeat("x", i+1))
			manyAttrs.WriteString(`="1"`)
		}
		attrFlood := strings.Replace(data, `xmlns:xsi=`, manyAttrs.String()+` xmlns:xsi=`, 1)
		_, err = ValidateXML(attrFlood, f)
		requireError(t, err, ErrLimitExceeded, "XML")

		hugeLoc := strings.Replace(data, `pain.001.001.09.xsd`, strings.Repeat("x", 5000), 1)
		_, err = ValidateXML(hugeLoc, f)
		requireError(t, err, ErrLimitExceeded, "XML")
	})

	t.Run("payment policy validation and aggregate ceiling without group CtrlSum", func(t *testing.T) {
		h, p, tx := fixtureCredit()
		data, err := creditXML(t, h, p, tx)
		mustFixture(t, err)
		f := DefaultCreditTransferFormat()

		zero := strings.ReplaceAll(data, "123.45", "0.00")
		assertSchema(t, zero, f, true)
		assertSchema(t, zero, f, false, WithPaymentPolicy(true))

		subCent := strings.ReplaceAll(data, "123.45", "0.01234")
		assertSchema(t, subCent, f, true)
		assertSchema(t, subCent, f, false, WithPaymentPolicy(true))
		assertSchema(t, subCent, f, false, WithStrictEPC(true))

		overTx := strings.ReplaceAll(data, "123.45", "1000000000.00")
		assertSchema(t, overTx, f, true)
		assertSchema(t, overTx, f, false, WithPaymentPolicy(true))

		// Base ISO aggregate 18-digit precision ceiling checked even when GrpHdr/CtrlSum is omitted
		// and every individual transaction amount is valid in base ISO mode.
		noGrpSum, err := creditXML(t, h, p, tx, WithOmitGroupHeaderControlSum(true))
		mustFixture(t, err)
		p1 := strings.Replace(noGrpSum, "<NbOfTxs>1</NbOfTxs>\n      <InitgPty>", "<NbOfTxs>2</NbOfTxs>\n      <InitgPty>", 1)
		block := p1[strings.Index(p1, "    <PmtInf>"):strings.Index(p1, "  </CstmrCdtTrfInitn>")]
		// 9999999999999.99999 (18 digits, valid base ISO) + 0.00002 (valid base ISO) = 10000000000000.00001 (19 digits -> arithmetic.ceiling).
		blockA := strings.ReplaceAll(block, "123.45", "9999999999999.99999")
		blockB := strings.ReplaceAll(block, "123.45", "0.00002")
		overBaseISO := p1[:strings.Index(p1, "    <PmtInf>")] + blockA + blockB + "  </CstmrCdtTrfInitn>\n</Document>\n"
		verdict, err := ValidateXML(overBaseISO, f)
		mustFixture(t, err)
		if verdict.Valid || len(verdict.Errors) == 0 || verdict.Errors[0].Rule() != "arithmetic.ceiling" {
			t.Fatalf("expected arithmetic.ceiling on 19-digit base ISO sum, got valid=%t errors=%v", verdict.Valid, verdict.Errors)
		}

		// Direct payment-policy aggregate ceiling check on complete() with valid individual cents.
		v := schemaValidator{paymentPolicy: true}
		overCap, _ := scaledDecimal("10000000000000000.00", 5)
		v.complete(elementRule{total: documentTotal}, "/Document/CstmrCdtTrfInitn", "", schemaTotals{
			actualCount: 2, count: 2, hasCount: true, actualSum: overCap,
		})
		if len(v.violations) != 1 || v.violations[0].Rule() != "arithmetic.ceiling" {
			t.Fatalf("expected arithmetic.ceiling on payment-policy aggregate, got %v", v.violations)
		}
	})

	t.Run("strict EPC caps postal AdrLine at 2 while base ISO allows up to 7", func(t *testing.T) {
		h, p, tx := fixtureCredit()
		tx.Address = PostalAddress{Country: "BE", Lines: []string{"Line 1", "Line 2", "Line 3"}}
		data, err := creditXML(t, h, p, tx)
		mustFixture(t, err)
		f := DefaultCreditTransferFormat()
		assertSchema(t, data, f, true)
		assertSchema(t, data, f, true, WithPaymentPolicy(true))
		assertSchema(t, data, f, false, WithStrictEPC(true))
	})

	t.Run("builder RenderXML validates before freezing and supports DK profile", func(t *testing.T) {
		h, p, tx := fixtureCredit()
		tx.Counterparty.BIC = String("INVALID-BIC")
		p.Transactions = []CreditTransferTransaction{tx}
		b := NewCreditTransferBuilder(h)
		mustFixture(t, b.AddPayment("batch", p))
		if _, err := b.RenderXML(); !errors.Is(err, ErrSchemaIncompatible) {
			t.Fatalf("expected ErrSchemaIncompatible for invalid BIC, got %v", err)
		}
		// Builder must remain open after failed RenderXML so caller can fix and retry.
		tx.Counterparty.BIC = String("TESTBEB0")
		p.Transactions = []CreditTransferTransaction{tx}
		mustFixture(t, b.ReplacePayment("batch", p))
		xmlOut, err := b.RenderXML()
		mustFixture(t, err)
		if strings.Count(xmlOut, "<PmtInf>") != 1 {
			t.Fatal("duplicate PmtInf after render recovery")
		}
		requireError(t, b.ReplacePayment("batch", p), ErrAlreadyFinalized, "Builder")

		// Deliberate German DK profile with omitted agents works on builder RenderXML,
		// while ValidateSchema still flags missing base ISO DbtrAgt.
		dkP := p
		dkP.Origin.BIC = nil
		dkTx := tx
		dkTx.Counterparty.BIC = nil
		dkP.Transactions = []CreditTransferTransaction{dkTx}
		dkBuilder := NewCreditTransferBuilder(h, WithFormat(Pain00100103()), WithOmitGroupHeaderControlSum(true), WithOmitAgentIfBICMissing(true))
		mustFixture(t, dkBuilder.AddPayment("dk", dkP))
		dkXML, err := dkBuilder.RenderXML()
		mustFixture(t, err)
		if strings.Contains(dkXML, "<DbtrAgt>") || strings.Contains(dkXML, "<CdtrAgt>") {
			t.Fatal("expected omitted agents in DK profile")
		}
		verdict, err := dkBuilder.ValidateSchema()
		mustFixture(t, err)
		if verdict.Valid {
			t.Fatal("expected base ISO schema validator to flag omitted DK agent")
		}
	})

	t.Run("builder RenderXML succeeds with 32-byte MaxStringBytes and with custom DueDateFormat", func(t *testing.T) {
		h, p, tx := fixtureCredit()
		p.Transactions = []CreditTransferTransaction{tx}
		b := NewCreditTransferBuilder(h, WithLimits(Limits{MaxStringBytes: 32}))
		mustFixture(t, b.AddPayment("tight", p))
		mustFixture(t, b.Validate())
		xmlOut, err := b.RenderXML()
		mustFixture(t, err)
		if !strings.Contains(xmlOut, "urn:iso:std:iso:20022:tech:xsd:pain.001.001.09") {
			t.Fatal("missing ISO namespace in 32-byte field limit render")
		}

		pCustom := p
		pCustom.DueDate, err = ParseDate("2026-06-20")
		mustFixture(t, err)
		pCustom.DueDateFormat = "02.01.2006"
		bCustom := NewCreditTransferBuilder(h)
		mustFixture(t, bCustom.AddPayment("custom-date", pCustom))
		customXML, err := bCustom.RenderXML()
		mustFixture(t, err)
		if !strings.Contains(customXML, "<Dt>20.06.2026</Dt>") {
			t.Fatalf("expected custom due date format, got:\n%s", customXML)
		}
	})

	t.Run("direct debit schema location opt-out", func(t *testing.T) {
		h, dp, dt := fixtureDebit()
		dp.Transactions = []DirectDebitTransaction{dt}
		df := NewDirectDebitFile(h, WithSchemaLocation(false))
		mustFixture(t, df.AddPayment(dp))
		xmlOut, err := df.RenderXML()
		mustFixture(t, err)
		if strings.Contains(xmlOut, "schemaLocation") {
			t.Fatal("expected xsi:schemaLocation omitted on direct debit")
		}
		assertSchema(t, xmlOut, df.Format(), true, WithStrictEPC(true))
	})

	t.Run("base ISO allows omitted PmtInf CtrlSum and wrapped ReqdExctnDt DtTm while strict EPC rejects both", func(t *testing.T) {
		h, p, tx := fixtureCredit()
		data, err := creditXML(t, h, p, tx)
		mustFixture(t, err)
		f := DefaultCreditTransferFormat() // pain.001.001.09

		// Omit PmtInf/CtrlSum (the second CtrlSum in the document, after GrpHdr/CtrlSum).
		firstIdx := strings.Index(data, "<CtrlSum>")
		secondIdx := strings.Index(data[firstIdx+1:], "      <CtrlSum>123.45</CtrlSum>\n")
		if secondIdx < 0 {
			t.Fatalf("could not locate PmtInf CtrlSum in:\n%s", data)
		}
		cut := firstIdx + 1 + secondIdx
		noPmtSum := data[:cut] + data[cut+len("      <CtrlSum>123.45</CtrlSum>\n"):]
		assertSchema(t, noPmtSum, f, true)
		assertSchema(t, noPmtSum, f, false, WithStrictEPC(true))

		// Replace <ReqdExctnDt><Dt>...</Dt></ReqdExctnDt> with <ReqdExctnDt><DtTm>...</DtTm></ReqdExctnDt>.
		dtStart := strings.Index(data, "<ReqdExctnDt>")
		dtEnd := strings.Index(data, "</ReqdExctnDt>") + len("</ReqdExctnDt>")
		for _, stamp := range []string{"2026-06-20T10:15:30Z", "2026-06-20T24:00:00Z", "2026-06-20T24:00:00.000Z"} {
			withDtTm := data[:dtStart] + "<ReqdExctnDt><DtTm>" + stamp + "</DtTm></ReqdExctnDt>" + data[dtEnd:]
			assertSchema(t, withDtTm, f, true)
			assertSchema(t, withDtTm, f, false, WithStrictEPC(true))
		}
		for _, badStamp := range []string{"2026-06-20T24:00:01Z", "2026-06-20T24:00:00.1Z"} {
			withBadDtTm := data[:dtStart] + "<ReqdExctnDt><DtTm>" + badStamp + "</DtTm></ReqdExctnDt>" + data[dtEnd:]
			assertSchema(t, withBadDtTm, f, false)
		}
		// pain.001.001.08 also accepts DtTm (including 24:00:00) in base ISO mode.
		f08 := Pain00100108()
		data08, err := creditXML(t, h, p, tx, WithFormat(f08))
		mustFixture(t, err)
		dtStart08 := strings.Index(data08, "<ReqdExctnDt>")
		dtEnd08 := strings.Index(data08, "</ReqdExctnDt>") + len("</ReqdExctnDt>")
		for _, stamp := range []string{"2026-06-20T10:15:30Z", "2026-06-20T24:00:00Z"} {
			withDtTm08 := data08[:dtStart08] + "<ReqdExctnDt><DtTm>" + stamp + "</DtTm></ReqdExctnDt>" + data08[dtEnd08:]
			assertSchema(t, withDtTm08, f08, true)
			assertSchema(t, withDtTm08, f08, false, WithStrictEPC(true))
		}
	})

	t.Run("strict EPC requires TwnNm and Ctry on structured PstlAdr and single scheme on pain.008", func(t *testing.T) {
		h, p, tx := fixtureCredit()
		f := DefaultCreditTransferFormat()

		// Structured address with both TwnNm and Ctry passes strict EPC.
		txBoth := tx
		txBoth.Address = PostalAddress{StreetName: "Main Street", TownName: "Exampletown", Country: "BE"}
		xmlBoth, err := creditXML(t, h, p, txBoth)
		mustFixture(t, err)
		assertSchema(t, xmlBoth, f, true, WithStrictEPC(true))

		// Structured address missing TwnNm passes base ISO but fails strict EPC.
		txNoTown := tx
		txNoTown.Address = PostalAddress{StreetName: "Main Street", Country: "BE"}
		xmlNoTown, err := creditXML(t, h, p, txNoTown)
		mustFixture(t, err)
		assertSchema(t, xmlNoTown, f, true)
		assertSchema(t, xmlNoTown, f, false, WithStrictEPC(true))

		// Structured address missing Ctry passes base ISO but fails strict EPC.
		txNoCtry := tx
		txNoCtry.Address = PostalAddress{StreetName: "Main Street", TownName: "Exampletown"}
		xmlNoCtry, err := creditXML(t, h, p, txNoCtry)
		mustFixture(t, err)
		assertSchema(t, xmlNoCtry, f, true)
		assertSchema(t, xmlNoCtry, f, false, WithStrictEPC(true))

		// Whitespace-only TwnNm fails strict EPC (and empty / country-only PstlAdr also fail).
		xmlBlankTown := strings.Replace(xmlBoth, "<TwnNm>Exampletown</TwnNm>", "<TwnNm>   </TwnNm>", 1)
		assertSchema(t, xmlBlankTown, f, true)
		assertSchema(t, xmlBlankTown, f, false, WithStrictEPC(true))

		addrStart := strings.Index(xmlBoth, "<PstlAdr>")
		addrEnd := strings.Index(xmlBoth, "</PstlAdr>") + len("</PstlAdr>")
		if addrStart < 0 || addrEnd < addrStart {
			t.Fatal("failed to construct empty PstlAdr fixture")
		}
		xmlEmptyAddr := xmlBoth[:addrStart] + "<PstlAdr/>" + xmlBoth[addrEnd:]
		assertSchema(t, xmlEmptyAddr, f, true)
		assertSchema(t, xmlEmptyAddr, f, false, WithStrictEPC(true))

		txCountryOnly := tx
		txCountryOnly.Address = PostalAddress{Country: "BE"}
		xmlCountryOnly, err := creditXML(t, h, p, txCountryOnly)
		mustFixture(t, err)
		assertSchema(t, xmlCountryOnly, f, true)
		assertSchema(t, xmlCountryOnly, f, false, WithStrictEPC(true))

		// Unstructured address (AdrLine with or without Ctry, no structured fields) remains allowed in strict EPC.
		txUnstructured := tx
		txUnstructured.Address = PostalAddress{Lines: []string{"Line 1"}}
		xmlUnstructured, err := creditXML(t, h, p, txUnstructured)
		mustFixture(t, err)
		assertSchema(t, xmlUnstructured, f, true, WithStrictEPC(true))

		txUnstructuredCtry := tx
		txUnstructuredCtry.Address = PostalAddress{Country: "BE", Lines: []string{"Line 1"}}
		xmlUnstructuredCtry, err := creditXML(t, h, p, txUnstructuredCtry)
		mustFixture(t, err)
		assertSchema(t, xmlUnstructuredCtry, f, true, WithStrictEPC(true))

		// Strict EPC pain.008 rejects COR1 and mixed CORE+B2B schemes, while allowing two CORE blocks.
		dh, dp1, dt := fixtureDebit()
		dp1.ID = "DD-1"
		dp1.LocalInstrumentCode = CORE
		dp1.Transactions = []DirectDebitTransaction{dt}
		dp2 := dp1
		dp2.ID = "DD-2"
		dp2.LocalInstrumentCode = CORE
		dfSame := NewDirectDebitFile(dh)
		mustFixture(t, dfSame.AddPayment(dp1))
		mustFixture(t, dfSame.AddPayment(dp2))
		sameXML, err := dfSame.RenderXML()
		mustFixture(t, err)
		assertSchema(t, sameXML, dfSame.Format(), true, WithStrictEPC(true))

		dpCOR1 := dp1
		dpCOR1.LocalInstrumentCode = COR1
		dfCOR1 := NewDirectDebitFile(dh)
		mustFixture(t, dfCOR1.AddPayment(dpCOR1))
		cor1XML, err := dfCOR1.RenderXML()
		mustFixture(t, err)
		assertSchema(t, cor1XML, dfCOR1.Format(), true)
		assertSchema(t, cor1XML, dfCOR1.Format(), false, WithStrictEPC(true))

		dpMixed := dp2
		dpMixed.LocalInstrumentCode = B2B
		dfMixed := NewDirectDebitFile(dh)
		mustFixture(t, dfMixed.AddPayment(dp1))
		mustFixture(t, dfMixed.AddPayment(dpMixed))
		mixedXML, err := dfMixed.RenderXML()
		mustFixture(t, err)
		assertSchema(t, mixedXML, dfMixed.Format(), true)
		assertSchema(t, mixedXML, dfMixed.Format(), false, WithStrictEPC(true))
	})
}
