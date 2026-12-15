package sepaxml

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

type fixtureObject map[string]any

func (o fixtureObject) text(key string) string { value, _ := o[key].(string); return value }
func (o fixtureObject) stringPointer(key string) *string {
	if value, ok := o[key].(string); ok {
		return String(value)
	}
	return nil
}
func (o fixtureObject) boolPointer(key string) *bool {
	if value, ok := o[key].(bool); ok {
		return Bool(value)
	}
	return nil
}
func (o fixtureObject) flag(key string) bool { value, _ := o[key].(bool); return value }
func (o fixtureObject) object(key string) fixtureObject {
	value, _ := o[key].(map[string]any)
	return fixtureObject(value)
}
func (o fixtureObject) array(key string) []any { value, _ := o[key].([]any); return value }
func (o fixtureObject) integer(key string) int64 {
	value, _ := o[key].(json.Number)
	n, _ := value.Int64()
	return n
}
func asObject(value any) fixtureObject { return fixtureObject(value.(map[string]any)) }

func readFixtures(t *testing.T, path string) []fixtureObject {
	t.Helper()
	data, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer data.Close()
	decoder := json.NewDecoder(data)
	decoder.UseNumber()
	var file struct{ Cases []fixtureObject }
	if err := decoder.Decode(&file); err != nil {
		t.Fatal(err)
	}
	return file.Cases
}

func TestConformance(t *testing.T) {
	count := 0
	for _, group := range []string{"credit_transfer", "direct_debit", "utilities", "errors"} {
		inputs := readFixtures(t, "testdata/cases/"+group+".json")
		outputs := readFixtures(t, "testdata/conformance/"+group+".json")
		if len(inputs) != len(outputs) {
			t.Fatalf("%s: input/output count mismatch", group)
		}
		expected := make(map[string]fixtureObject, len(outputs))
		for _, fixture := range outputs {
			expected[fixture.text("id")] = fixture.object("out")
		}
		for _, input := range inputs {
			id := input.text("id")
			out, ok := expected[id]
			if !ok {
				t.Fatalf("%s: missing fixture %q", group, id)
			}
			delete(expected, id)
			count++
			t.Run(id, func(t *testing.T) {
				switch group {
				case "credit_transfer", "direct_debit":
					checkXMLFixture(t, input, out)
				case "utilities":
					checkUtilityFixture(t, input, out)
				case "errors":
					checkErrorFixture(t, input, out)
				}
			})
		}
	}
	if count != 85 {
		t.Fatalf("exercised %d cases, want 85", count)
	}
}

var fixtureClock = time.Date(2026, time.June, 15, 10, 30, 0, 0, time.UTC)

type fixtureRenderer interface{ RenderXML() (string, error) }

func fixtureFile(t *testing.T, in fixtureObject, f MessageFormat) fixtureRenderer {
	t.Helper()
	header := in.object("group_header")
	h := GroupHeader{
		MessageID: header.text("message_id"), InitiatingPartyName: header.text("initiating_party_name"),
		InitiatingPartyID: header.text("initiating_party_id"), InitiatingPartyScheme: header.text("initiating_party_scheme"),
		Issuer: header.text("issuer"),
	}
	if header.text("creation_date_time_format") == `Y-m-d\TH:i:s` {
		h.CreationDateTimeFormat = "2006-01-02T15:04:05"
	}
	opts := []Option{WithFormat(f), WithClock(func() time.Time { return fixtureClock }),
		WithOmitGroupHeaderControlSum(in.flag("omit_group_header_control_sum")),
		WithOmitAgentIfBICMissing(in.flag("omit_agent_if_bic_missing"))}
	if schemaLocation := in.boolPointer("with_schema_location"); schemaLocation != nil {
		opts = append(opts, WithSchemaLocation(*schemaLocation))
	}
	if in.flag("disable_sanitizer") {
		opts = append(opts, WithSanitizer(DisabledSanitizer()))
	}
	if in.text("fn") == "credit_transfer_facade_failed_render_retry" {
		builder := NewCreditTransferBuilder(h, opts...)
		p := CreditTransferPayment{PaymentInfo: facadePayment(t, in.object("payment_info"), "debtor")}
		mustFixture(t, builder.AddPayment("retry", p))
		_, err := builder.RenderXML()
		requireError(t, err, ErrInvalidConfiguration, "Transactions")
		mustFixture(t, builder.AddTransaction("retry", CreditTransferTransaction{Transaction: facadeTransaction(in.object("transfer"), "creditor")}))
		return builder
	}
	if in.text("fn") == "credit_transfer_facade" {
		builder := NewCreditTransferBuilder(h, opts...)
		payments := in.object("payments")
		for _, batch := range sortedNames(payments) {
			p := payments.object(batch)
			mustFixture(t, builder.AddPayment(batch, CreditTransferPayment{PaymentInfo: facadePayment(t, p.object("info"), "debtor")}))
			for _, value := range p.array("transfers") {
				tx := CreditTransferTransaction{Transaction: facadeTransaction(asObject(value), "creditor")}
				mustFixture(t, builder.AddTransaction(batch, tx))
			}
		}
		return builder
	}
	if in.text("fn") == "direct_debit_facade" {
		builder := NewDirectDebitBuilder(h, opts...)
		payments := in.object("payments")
		for _, batch := range sortedNames(payments) {
			p := payments.object(batch)
			info := p.object("info")
			mustFixture(t, builder.AddPayment(batch, DirectDebitPayment{PaymentInfo: facadePayment(t, info, "creditor"), SequenceType: SequenceType(info.text("seqType")), CreditorID: info.text("creditorId")}))
			for _, value := range p.array("transfers") {
				txn := asObject(value)
				tx := DirectDebitTransaction{Transaction: facadeTransaction(txn, "debtor"), MandateID: txn.text("debtorMandate"), MandateSignDate: fixtureDate(t, txn.text("debtorMandateSignDate"))}
				mustFixture(t, builder.AddTransaction(batch, tx))
			}
		}
		return builder
	}
	if f.IsCreditTransfer() {
		file := NewCreditTransferFile(h, opts...)
		for _, value := range in.array("payments") {
			p := asObject(value)
			payment := CreditTransferPayment{
				PaymentInfo: fixturePaymentInfo(t, p), Currency: p.stringPointer("origin_currency"),
				LocalInstrumentProprietary: p.text("local_instrument_proprietary"),
				CategoryPurposeCode:        p.text("category_purpose_code"), OriginPartyID: p.text("origin_party_id"),
				OriginPartyScheme: p.text("origin_party_scheme"),
			}
			for _, value := range p.array("transfers") {
				tx := asObject(value)
				payment.Transactions = append(payment.Transactions, CreditTransferTransaction{
					Transaction: fixtureTransaction(tx), ServiceLevelCode: ServiceLevelCode(tx.text("service_level_code")),
					LocalInstrumentCode: LocalInstrumentCode(tx.text("local_instrument_code")),
					CategoryPurposeCode: tx.text("category_purpose_code"), PurposeCode: tx.text("purpose_code"),
				})
			}
			mustFixture(t, file.AddPayment(payment))
		}
		return file
	}
	file := NewDirectDebitFile(h, opts...)
	for _, value := range in.array("payments") {
		p := asObject(value)
		payment := DirectDebitPayment{
			PaymentInfo: fixturePaymentInfo(t, p), SequenceType: SequenceType(p.text("sequence_type")),
			CreditorID: p.text("creditor_id"), CreditorAddress: fixtureAddress(p, "origin_"),
		}
		for _, value := range p.array("transfers") {
			tx := asObject(value)
			payment.Transactions = append(payment.Transactions, DirectDebitTransaction{
				Transaction: fixtureTransaction(tx), MandateID: tx.text("mandate_id"),
				MandateSignDate:   fixtureDate(t, tx.text("mandate_sign_date")),
				OriginalMandateID: tx.text("original_mandate_id"), OriginalDebtorIBAN: tx.text("original_debtor_iban"),
				AmendedDebtorAccount: tx.flag("amended_debtor_account"), UltimateDebtorName: tx.text("ultimate_debtor_name"),
			})
		}
		mustFixture(t, file.AddPayment(payment))
	}
	return file
}

func sortedNames(m fixtureObject) []string {
	names := make([]string, 0, len(m))
	for key := range m {
		names = append(names, key)
	}
	slices.Sort(names)
	return names
}

func fixtureDate(t *testing.T, value string) Date {
	t.Helper()
	if value == "" {
		return Date{}
	}
	date, err := ParseFlexibleDate(value)
	mustFixture(t, err)
	return date
}

func fixturePaymentInfo(t *testing.T, p fixtureObject) PaymentInfo {
	t.Helper()
	return PaymentInfo{
		ID: p.text("id"), Origin: Party{Name: p.text("origin_name"), IBAN: p.text("origin_iban"), BIC: p.stringPointer("origin_bic")},
		BatchBooking: p.boolPointer("batch_booking"), DueDate: fixtureDate(t, p.text("due_date")),
		InstructionPriority: InstructionPriority(p.text("instruction_priority")), LocalInstrumentCode: LocalInstrumentCode(p.text("local_instrument_code")),
	}
}

func facadePayment(t *testing.T, p fixtureObject, side string) PaymentInfo {
	t.Helper()
	return PaymentInfo{
		ID: p.text("id"), Origin: Party{Name: p.text(side + "Name"), IBAN: p.text(side + "AccountIBAN"), BIC: p.stringPointer(side + "AgentBIC")},
		DueDate: fixtureDate(t, p.text("dueDate")),
	}
}

func facadeTransaction(tx fixtureObject, side string) Transaction {
	return Transaction{
		Counterparty: Party{Name: tx.text(side + "Name"), IBAN: tx.text(side + "Iban"), BIC: tx.stringPointer(side + "Bic")},
		AmountCents:  tx.integer("amount"), RemittanceInformation: tx.text("remittanceInformation"),
	}
}

func fixtureTransaction(tx fixtureObject) Transaction {
	return Transaction{
		Counterparty: Party{Name: tx.text("name"), IBAN: tx.text("iban"), BIC: tx.stringPointer("bic")},
		AmountCents:  tx.integer("amount"), Currency: tx.text("currency"), InstructionID: tx.text("instruction_id"),
		EndToEndID: tx.text("end_to_end_id"), UETR: tx.text("uetr"), Address: fixtureAddress(tx, ""),
		RemittanceInformation: tx.text("remittance_information"), CreditorReference: tx.text("creditor_reference"),
		CreditorReferenceType: tx.text("creditor_reference_type"),
	}
}

func fixtureAddress(o fixtureObject, prefix string) PostalAddress {
	var lines []string
	for _, value := range o.array(prefix + "postal_address") {
		lines = append(lines, value.(string))
	}
	return PostalAddress{
		StreetName: o.text(prefix + "street_name"), BuildingNumber: o.text(prefix + "building_number"),
		FloorNumber: o.text(prefix + "floor_number"), PostCode: o.text(prefix + "post_code"), TownName: o.text(prefix + "town_name"),
		Country: o.text(prefix + "country"), Lines: lines,
	}
}

func checkXMLFixture(t *testing.T, in, out fixtureObject) {
	id := in.text("id")
	if !out.flag("ok") || out.text("pain_format") != in.text("pain_format") {
		t.Fatal("incorrect XML fixture metadata")
	}
	format, err := ParseMessageFormat(in.text("pain_format"))
	mustFixture(t, err)
	phpXML := out.text("xml")
	phpVerdict, err := ValidateXML(phpXML, format)
	mustFixture(t, err)
	if id == "sct-facade-failed-render-retry-php-bug" {
		// XSD does not check totals. Correct only the duplicated file's totals to
		// cross-check its grammar separately from the port's arithmetic checks.
		if !out.flag("xsd_valid") || phpVerdict.Valid || len(phpVerdict.Errors) != 2 ||
			phpVerdict.Errors[0].Rule() != "arithmetic.count" || phpVerdict.Errors[1].Rule() != "arithmetic.sum" {
			t.Fatalf("want official XSD success and Go arithmetic failure: %+v", phpVerdict)
		}
		repaired := strings.Replace(phpXML, "<NbOfTxs>1</NbOfTxs>", "<NbOfTxs>2</NbOfTxs>", 1)
		repaired = strings.Replace(repaired, "<CtrlSum>15.00</CtrlSum>", "<CtrlSum>30.00</CtrlSum>", 1)
		assertSchema(t, repaired, format, true)
	} else if phpVerdict.Valid != out.flag("xsd_valid") {
		t.Errorf("PHP fixture schema got %+v, want valid=%v", phpVerdict, out.flag("xsd_valid"))
	}
	file := fixtureFile(t, in, format)
	got, err := file.RenderXML()
	switch id {
	case "sct-empty-bic-string-php-quirk":
		requireError(t, err, ErrInvalidArgument, "BICFI")
		return
	case "sdd-empty-payment-block-php-bug":
		requireError(t, err, ErrInvalidConfiguration, "Transactions")
		return
	case "sdd-missing-mandate-id-php-bug":
		requireError(t, err, ErrInvalidConfiguration, "MndtId")
		return
	}
	mustFixture(t, err)
	want := phpXML
	switch id {
	case "sct-group-header-org-id-both-php-order-bug":
		want = moveBefore(t, want, "SchmeNm", "Issr")
	case "sdd-amendment-both-php-order-bug":
		want = moveBefore(t, want, "OrgnlMndtId", "OrgnlDbtrAcct")
	case "sdd-pain00800302-amendment-smnda-php-bug":
		old := xmlBlock(t, want, "OrgnlDbtrAcct")
		replacement := strings.NewReplacer("OrgnlDbtrAcct", "OrgnlDbtrAgt", "<Id>\n", "<FinInstnId>\n", "              </Id>", "              </FinInstnId>").Replace(old)
		want = strings.Replace(want, old, replacement, 1)
	case "sct-facade-failed-render-retry-php-bug":
		want = strings.Replace(want, xmlBlock(t, want, "PmtInf"), "", 1)
		if strings.Count(got, "<PmtInf>") != 1 {
			t.Fatal("retry must emit exactly one block")
		}
	case "sct-creditor-structured-only-and-zero-address-php-quirk":
		const opening = "          <PstlAdr>\n"
		const street = "            <StrtNm>Placeholder Lane</StrtNm>\n"
		const zero = "            <BldgNb>0</BldgNb>\n            <Flr>0</Flr>\n"
		const other = "            <PstCd>1000</PstCd>\n            <TwnNm>Exampletown</TwnNm>\n"
		want = strings.Replace(want, opening+street, opening+street+zero, 1)
		want = strings.Replace(want, "          <Nm>Jane Van Placeholder</Nm>\n", "          <Nm>Jane Van Placeholder</Nm>\n"+
			opening+street+zero+other+"          </PstlAdr>\n", 1)
	case "sdd-debtor-zero-building-floor-php-quirk":
		const originStreet = "          <StrtNm>Placeholder Lane</StrtNm>\n"
		want = strings.Replace(want, originStreet, originStreet+"          <BldgNb>0</BldgNb>\n", 1)
		const street = "            <StrtNm>Placeholder Lane</StrtNm>\n"
		want = strings.Replace(want, street, street+"            <BldgNb>0</BldgNb>\n            <Flr>0</Flr>\n", 1)
	}
	if got != want {
		gotLines, wantLines := strings.Split(got, "\n"), strings.Split(want, "\n")
		line := 0
		for line < min(len(gotLines), len(wantLines)) && gotLines[line] == wantLines[line] {
			line++
		}
		if line < min(len(gotLines), len(wantLines)) {
			t.Errorf("first XML difference at line %d\n got: %q\nwant: %q", line+1, gotLines[line], wantLines[line])
		} else {
			t.Error("XML output length mismatch")
		}
	}
	if due := in.text("frozen_due_date"); due != "" {
		expected := DateFromTime(fixtureClock).AddDays(int(in.integer("verify_default_due_date_offset_days"))).String()
		if expected != due || !strings.Contains(got, ">"+due+"</") ||
			out.integer("default_due_date_offset_days") != in.integer("verify_default_due_date_offset_days") {
			t.Fatal("builder used an incorrect default due date")
		}
	}
	wantValid := !in.flag("omit_agent_if_bic_missing")
	assertSchema(t, got, format, wantValid)
	if strings.Contains(in.text("fn"), "facade") {
		repeated, err := file.RenderXML()
		mustFixture(t, err)
		if repeated != got {
			t.Fatal("builder render was not idempotent")
		}
	}
}

func xmlBlock(t *testing.T, data, name string) string {
	t.Helper()
	re := regexp.MustCompile("(?ms)^ *<" + name + ">.*?</" + name + ">\n")
	match := re.FindString(data)
	if match == "" {
		t.Fatalf("fixture missing %s", name)
	}
	return match
}

func moveBefore(t *testing.T, data, moved, target string) string {
	t.Helper()
	block := xmlBlock(t, data, moved)
	before := xmlBlock(t, data, target)
	return strings.Replace(strings.Replace(data, block, "", 1), before, block+before, 1)
}

func assertSchema(t *testing.T, data string, f MessageFormat, valid bool, opts ...ValidationOption) {
	t.Helper()
	result, err := ValidateXML(data, f, opts...)
	mustFixture(t, err)
	if result.Valid != valid {
		t.Fatalf("got %+v, want valid=%t", result, valid)
	}
}

func checkUtilityFixture(t *testing.T, in, out fixtureObject) {
	if !out.flag("ok") {
		t.Fatal("expected utility success")
	}
	var got any
	switch in.text("fn") {
	case "message_format_parse":
		f, err := ParseMessageFormat(in.text("input"))
		mustFixture(t, err)
		got = fixtureObject{
			"message_name": f.MessageName(), "type": f.Type(), "sub_type": f.SubType(), "variant": f.Variant(), "version": f.Version(),
			"is_credit_transfer": f.IsCreditTransfer(), "is_direct_debit": f.IsDirectDebit(),
			"is_supported": f.IsSupported(), "has_bundled_schema": f.IsSupported(),
		}
		if in.text("id") == "format-parse-uppercase-case-insensitive" {
			php := out.object("result")
			// Per SPEC §2.1, uppercase PAIN keeps is_credit_transfer=false and is_supported=false;
			// Go has no bundled XSD files on disk, so has_bundled_schema mirrors is_supported.
			if php.flag("is_credit_transfer") || php.flag("is_supported") || f.IsCreditTransfer() || f.IsSupported() {
				t.Fatal("unexpected uppercase format classification")
			}
			php["has_bundled_schema"] = false
		}
	case "message_format_list":
		var names []string
		for _, f := range SupportedFormats() {
			names = append(names, f.CanonicalName())
		}
		got = fixtureObject{"supported": names, "defaults": fixtureObject{"SCT": DefaultCreditTransferFormat().String(), "SDD": DefaultDirectDebitFormat().String()}}
	case "amount_format":
		results := make(fixtureObject)
		for _, raw := range in.array("amounts") {
			cents, err := raw.(json.Number).Int64()
			mustFixture(t, err)
			amount, err := FormatAmount(cents)
			mustFixture(t, err)
			results[strconv.FormatInt(cents, 10)] = amount
		}
		got = results
	case "sanitize":
		got = DefaultSanitizer().Sanitize(in.text("input"))
	case "sanitize_modes":
		input := in.text("input")
		// This fixture's callback is ASCII uppercase, preserving an accented é.
		custom := CustomSanitizer(func(s string) string {
			return strings.Map(func(r rune) rune {
				if r >= 'a' && r <= 'z' {
					return r - ('a' - 'A')
				}
				return r
			}, s)
		})
		got = fixtureObject{"default": DefaultSanitizer().Sanitize(input), "custom": custom.Sanitize(input),
			"disabled": DisabledSanitizer().Sanitize(input), "reset": DefaultSanitizer().Sanitize(input)}
	case "group_header_test_flag":
		h := GroupHeader{MessageID: in.text("message_id"), InitiatingPartyName: in.text("name")}
		_, p, tx := fixtureCredit()
		p.Transactions = []CreditTransferTransaction{tx}
		normalFile := NewCreditTransferFile(h, WithClock(func() time.Time { return fixtureClock }))
		mustFixture(t, normalFile.AddPayment(p))
		normalXML, err := normalFile.RenderXML()
		mustFixture(t, err)
		defaultFlag := normalFile.Header().TestMessage

		h.TestMessage = true
		testFile := NewCreditTransferFile(h, WithClock(func() time.Time { return fixtureClock }))
		mustFixture(t, testFile.AddPayment(p))
		testXML, err := testFile.RenderXML()
		mustFixture(t, err)
		if testXML != normalXML {
			t.Fatal("TestMessage flag altered rendered XML")
		}
		got = fixtureObject{"default_is_test": defaultFlag, "explicit_true_is_test": testFile.Header().TestMessage}
	default:
		t.Fatal("unhandled utility fixture")
	}
	assertJSONEqual(t, got, out["result"])
}

func assertJSONEqual(t *testing.T, got, want any) {
	t.Helper()
	a, err := json.Marshal(got)
	mustFixture(t, err)
	b, err := json.Marshal(want)
	mustFixture(t, err)
	if string(a) != string(b) {
		t.Fatalf("got %s, want %s", a, b)
	}
}

func fixtureCredit() (GroupHeader, CreditTransferPayment, CreditTransferTransaction) {
	h := GroupHeader{MessageID: "MSG", InitiatingPartyName: "Example Corp", CreationDateTime: fixtureClock}
	p := CreditTransferPayment{PaymentInfo: PaymentInfo{ID: "BATCH", Origin: Party{Name: "Example Corp", IBAN: "BE00000000000000"}}}
	tx := CreditTransferTransaction{Transaction: Transaction{AmountCents: 12345, Counterparty: Party{Name: "Example Payee", IBAN: "BE00000000000001"}}}
	return h, p, tx
}

func fixtureDebit() (GroupHeader, DirectDebitPayment, DirectDebitTransaction) {
	h, p, tx := fixtureCredit()
	payment := DirectDebitPayment{PaymentInfo: p.PaymentInfo, SequenceType: OOFF, CreditorID: "BE00ZZZ0000000001"}
	payment.DueDate = DateFromTime(fixtureClock)
	transaction := DirectDebitTransaction{Transaction: tx.Transaction, MandateID: "MANDATE", MandateSignDate: DateFromTime(fixtureClock)}
	return h, payment, transaction
}

func checkErrorFixture(t *testing.T, in, out fixtureObject) {
	if out.flag("ok") || !in.flag("expect_error") || out.text("error_message") == "" {
		t.Fatal("expected PHP failure fixture")
	}
	var err error
	var cause error = ErrInvalidArgument
	var field string
	phpClass := "Digitick\\Sepa\\Exception\\InvalidArgumentException"
	input := in.text("input")
	h, p, tx := fixtureCredit()
	builder := NewCreditTransferBuilder(h)
	switch in.text("scenario") {
	case "invalid_message_format":
		_, err = ParseMessageFormat(input)
		cause, field, phpClass = ErrInvalidFormat, "MessageFormat", "InvalidArgumentException"
	case "invalid_payment_method":
		_, err = ParsePaymentMethod(input)
		field = "PmtMtd"
	case "invalid_local_instrument_code":
		_, err = ParseLocalInstrumentCode(input)
		field = "LclInstrm"
	case "invalid_instruction_priority":
		_, err = ParseInstructionPriority(input)
		field = "InstrPrty"
	case "invalid_tx_service_level":
		_, err = ParseServiceLevelCode(input)
		field = "SvcLvl"
	case "empty_transfer_file":
		err = NewCreditTransferFile(h).Validate()
		cause, field, phpClass = ErrInvalidConfiguration, "PmtInf", "Digitick\\Sepa\\Exception\\InvalidTransferFileConfiguration"
	case "sct_empty_payment_block":
		file := NewCreditTransferFile(h)
		mustFixture(t, file.AddPayment(p))
		err = file.Validate()
		cause, field, phpClass = ErrInvalidConfiguration, "Transactions", "Digitick\\Sepa\\Exception\\InvalidTransferFileConfiguration"
	case "sct_wrong_transfer_type":
		method := reflect.TypeOf((*CreditTransferBuilder).AddTransaction)
		if reflect.TypeFor[DirectDebitTransaction]().AssignableTo(method.In(2)) ||
			out.text("error_class") != "Digitick\\Sepa\\Exception\\InvalidTransferTypeException" {
			t.Fatal("wrong transaction type should be prevented by Go's type system")
		}
		return
	case "sdd_missing_sequence_type", "sdd_missing_creditor_id", "sdd_missing_mandate_sign_date":
		h, p, tx := fixtureDebit()
		switch in.text("scenario") {
		case "sdd_missing_sequence_type":
			p.SequenceType = ""
			field = "SeqTp"
		case "sdd_missing_creditor_id":
			p.CreditorID = ""
			field = "CdtrSchmeId"
		case "sdd_missing_mandate_sign_date":
			tx.MandateSignDate = Date{}
			field = "DtOfSgntr"
		}
		p.Transactions = []DirectDebitTransaction{tx}
		file := NewDirectDebitFile(h)
		mustFixture(t, file.AddPayment(p))
		err = file.Validate()
		cause, phpClass = ErrInvalidConfiguration, "Digitick\\Sepa\\Exception\\InvalidTransferFileConfiguration"
		if field == "DtOfSgntr" {
			phpClass = "Error"
		}
	case "facade_duplicate_payment":
		mustFixture(t, builder.AddPayment("batch", p))
		err = builder.AddPayment("batch", p)
		field = "PaymentName"
	case "facade_unknown_payment":
		err = builder.AddTransaction("unknown", tx)
		field = "PaymentName"
	case "facade_mutate_after_finalize":
		mustFixture(t, builder.AddPayment("batch", p))
		mustFixture(t, builder.AddTransaction("batch", tx))
		_, err = builder.RenderXML()
		mustFixture(t, err)
		err = builder.AddTransaction("batch", tx)
		cause, field, phpClass = ErrAlreadyFinalized, "Builder", "LogicException"
	case "facade_invalid_due_date":
		_, err = ParseFlexibleDate("31.02.2026")
		field = "Date"
	case "xsd_missing_file":
		// The built-in validator needs only a supported message format.
		if out.text("error_class") != phpClass || !strings.Contains(out.text("error_message"), "does not exist") {
			t.Fatal("expected PHP's external schema file error")
		}
		mustFixture(t, builder.AddPayment("batch", p))
		mustFixture(t, builder.AddTransaction("batch", tx))
		verdict, err := builder.ValidateSchema()
		mustFixture(t, err)
		if !verdict.Valid {
			t.Fatal(verdict.Errors)
		}
		return
	default:
		t.Fatal("unhandled error fixture")
	}
	if out.text("error_class") != phpClass {
		t.Fatalf("unexpected PHP category %q", out.text("error_class"))
	}
	requireError(t, err, cause, field)
	if input != "" && strings.Contains(err.Error(), input) {
		t.Fatal("error disclosed input")
	}
}

func requireError(t *testing.T, err, cause error, field string) *Error {
	t.Helper()
	var detail *Error
	if !errors.Is(err, cause) || !errors.As(err, &detail) || detail.Field() != field || detail.Reason() == "" {
		t.Fatalf("got %v, want %v on %s", err, cause, field)
	}
	return detail
}

func mustFixture(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(fmt.Errorf("fixture setup: %w", err))
	}
}
