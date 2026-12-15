package sepaxml

import "time"

// DefaultCreationDateTimeFormat formats ISO timestamps with a numeric timezone offset.
const DefaultCreationDateTimeFormat = "2006-01-02T15:04:05-07:00"

// GroupHeader holds the document-level payment metadata (PHP: GroupHeader).
type GroupHeader struct {
	// MessageID identifies the payment initiation message.
	MessageID string
	// InitiatingPartyName names the initiating party.
	InitiatingPartyName string
	// InitiatingPartyID identifies the initiating organization.
	InitiatingPartyID string
	// InitiatingPartyScheme specifies the credit transfer organization scheme code.
	InitiatingPartyScheme string
	// Issuer identifies the issuer of the organization identifier.
	Issuer string
	// CreationDateTime overrides the document clock if nonzero.
	CreationDateTime time.Time
	// CreationDateTimeFormat overrides the default with a Go time layout.
	CreationDateTimeFormat string
	// TestMessage records test metadata without writing it into the XML.
	TestMessage bool
}

// Party identifies an account holder and their financial institution.
type Party struct {
	// Name is the account holder's name.
	Name string
	// IBAN is the account identifier.
	IBAN string
	// BIC is nil if absent. Use String("TESTBEB0") to set it.
	BIC *string
}

// PostalAddress represents the supported structured and unstructured ISO address fields.
type PostalAddress struct {
	// StreetName is the street.
	StreetName string
	// BuildingNumber identifies the building.
	BuildingNumber string
	// FloorNumber identifies the floor on formats that support it.
	FloorNumber string
	// PostCode is the postal code.
	PostCode string
	// TownName is the town or city.
	TownName string
	// Country is an ISO 3166-1 alpha-2 code.
	Country string
	// Lines are unstructured address lines. Empty entries are skipped.
	Lines []string
}

// PaymentInfo holds fields common to both payment block models (PHP: PaymentInformation).
type PaymentInfo struct {
	// ID identifies the payment block.
	ID string
	// Origin is the debtor of a credit transfer or the creditor of a direct debit.
	Origin Party
	// Method, if set, must match the type of the payment block.
	Method PaymentMethod
	// BatchBooking is nil when unspecified. Use Bool(false) to explicitly request false.
	BatchBooking *bool
	// DueDate is the requested execution or collection date.
	DueDate Date
	// DueDateFormat overrides the ISO date layout with a Go time layout.
	DueDateFormat string
	// InstructionPriority requests NORM or HIGH when supported.
	InstructionPriority InstructionPriority
	// LocalInstrumentCode is the requested instrument code.
	LocalInstrumentCode LocalInstrumentCode
}

// CreditTransferPayment is one payment block of credit transfers (PHP: PaymentInformation).
type CreditTransferPayment struct {
	// PaymentInfo holds the shared payment details.
	PaymentInfo
	// Currency controls the debtor account currency. Nil defaults to EUR and String("") omits it.
	Currency *string
	// LocalInstrumentProprietary supplies an instrument when no code is set.
	LocalInstrumentProprietary string
	// CategoryPurposeCode describes the purpose of the batch.
	CategoryPurposeCode string
	// OriginPartyID is the debtor organization's identifier.
	OriginPartyID string
	// OriginPartyScheme specifies the organization identification scheme code.
	OriginPartyScheme string
	// Transactions are the credit transfers to include in this batch.
	Transactions []CreditTransferTransaction
}

// DirectDebitPayment is one payment block of collections (PHP: PaymentInformation).
type DirectDebitPayment struct {
	// PaymentInfo holds the shared payment details.
	PaymentInfo
	// SequenceType identifies the collection sequence.
	SequenceType SequenceType
	// CreditorID is the creditor scheme identifier.
	CreditorID string
	// CreditorAddress supplies the creditor's structured address.
	CreditorAddress PostalAddress
	// Transactions are the direct debits to include in this batch.
	Transactions []DirectDebitTransaction
}

// Transaction holds fields used by both credit transfers and direct debits (PHP: Transfer).
type Transaction struct {
	// Counterparty is the creditor of a credit transfer or the debtor of a direct debit.
	Counterparty Party
	// AmountCents holds the exact amount, for example 1250 for EUR 12.50.
	AmountCents int64
	// Currency overrides EUR for the transaction.
	Currency string
	// InstructionID is an optional instruction identifier.
	InstructionID string
	// EndToEndID overrides the generated end-to-end identifier.
	EndToEndID string
	// UETR is an optional lowercase version 4 UUID.
	UETR string
	// Address is the counterparty's postal address.
	Address PostalAddress
	// RemittanceInformation is unstructured remittance text.
	RemittanceInformation string
	// CreditorReference is a structured reference that takes precedence over unstructured text.
	CreditorReference string
	// CreditorReferenceType is the optional issuer of the structured reference.
	CreditorReferenceType string
}

// CreditTransferTransaction is a credit transfer (PHP: CreditTransfer).
type CreditTransferTransaction struct {
	// Transaction holds the shared transaction details.
	Transaction
	// ServiceLevelCode optionally supplies SEPA at transaction level.
	ServiceLevelCode ServiceLevelCode
	// LocalInstrumentCode identifies the transaction's local instrument.
	LocalInstrumentCode LocalInstrumentCode
	// LocalInstrumentProprietary supplies an instrument when no code is set.
	LocalInstrumentProprietary string
	// CategoryPurposeCode describes the transaction's category purpose.
	CategoryPurposeCode string
	// PurposeCode describes the payment's external purpose.
	PurposeCode string
}

// DirectDebitTransaction is a direct debit collection (PHP: DirectDebitTransfer).
type DirectDebitTransaction struct {
	// Transaction holds the shared transaction details.
	Transaction
	// MandateID identifies the debtor's mandate.
	MandateID string
	// MandateSignDate is the date the mandate was signed.
	MandateSignDate Date
	// OriginalMandateID identifies the mandate before amendment.
	OriginalMandateID string
	// OriginalDebtorIBAN identifies the original debtor account.
	OriginalDebtorIBAN string
	// AmendedDebtorAccount requests the applicable SMNDA representation.
	AmendedDebtorAccount bool
	// UltimateDebtorName optionally names the ultimate debtor.
	UltimateDebtorName string
	// FinalCollectionDate is metadata and is omitted from XML.
	FinalCollectionDate Date
}

const maxInputAddressLines = 16

func checkByteLimit(value, field string, maxBytes int) *Error {
	if len(value) > maxBytes {
		return problem(ErrLimitExceeded, field, "field exceeds the byte limit")
	}
	return nil
}

func preflightParty(party Party, maxBytes int) *Error {
	if err := checkByteLimit(party.Name, "Nm", maxBytes); err != nil {
		return err
	}
	if err := checkByteLimit(party.IBAN, "IBAN", maxBytes); err != nil {
		return err
	}
	if party.BIC != nil {
		if err := checkByteLimit(*party.BIC, "BIC", maxBytes); err != nil {
			return err
		}
	}
	return nil
}

func preflightAddress(addr PostalAddress, maxBytes int) *Error {
	if len(addr.Lines) > maxInputAddressLines {
		return problem(ErrLimitExceeded, "AdrLine", "address exceeds the line count limit")
	}
	for _, pair := range []struct{ field, value string }{
		{"StrtNm", addr.StreetName},
		{"BldgNb", addr.BuildingNumber},
		{"Flr", addr.FloorNumber},
		{"PstCd", addr.PostCode},
		{"TwnNm", addr.TownName},
		{"Ctry", addr.Country},
	} {
		if err := checkByteLimit(pair.value, pair.field, maxBytes); err != nil {
			return err
		}
	}
	for _, line := range addr.Lines {
		if err := checkByteLimit(line, "AdrLine", maxBytes); err != nil {
			return err
		}
	}
	return nil
}

func (t Transaction) preflightBase(maxBytes int) *Error {
	if err := preflightParty(t.Counterparty, maxBytes); err != nil {
		return err
	}
	if err := preflightAddress(t.Address, maxBytes); err != nil {
		return err
	}
	for _, pair := range []struct{ field, value string }{
		{"Ccy", t.Currency},
		{"InstrId", t.InstructionID},
		{"EndToEndId", t.EndToEndID},
		{"UETR", t.UETR},
		{"Ustrd", t.RemittanceInformation},
		{"Ref", t.CreditorReference},
		{"Issr", t.CreditorReferenceType},
	} {
		if err := checkByteLimit(pair.value, pair.field, maxBytes); err != nil {
			return err
		}
	}
	return nil
}

func (t CreditTransferTransaction) preflight(maxBytes int) *Error {
	if err := t.preflightBase(maxBytes); err != nil {
		return err
	}
	for _, pair := range []struct{ field, value string }{
		{"SvcLvl", string(t.ServiceLevelCode)},
		{"LclInstrm", string(t.LocalInstrumentCode)},
		{"LclInstrm", t.LocalInstrumentProprietary},
		{"CtgyPurp", t.CategoryPurposeCode},
		{"Purp", t.PurposeCode},
	} {
		if err := checkByteLimit(pair.value, pair.field, maxBytes); err != nil {
			return err
		}
	}
	return nil
}

func (t DirectDebitTransaction) preflight(maxBytes int) *Error {
	if err := t.preflightBase(maxBytes); err != nil {
		return err
	}
	for _, pair := range []struct{ field, value string }{
		{"MndtId", t.MandateID},
		{"OrgnlMndtId", t.OriginalMandateID},
		{"OrgnlDbtrAcct", t.OriginalDebtorIBAN},
		{"UltmtDbtr", t.UltimateDebtorName},
	} {
		if err := checkByteLimit(pair.value, pair.field, maxBytes); err != nil {
			return err
		}
	}
	return nil
}

func clonePointer[T any](p *T) *T {
	if p == nil {
		return nil
	}
	copy := *p
	return &copy
}

func (p *PaymentInfo) copyPointers() {
	p.Origin.BIC = clonePointer(p.Origin.BIC)
	p.BatchBooking = clonePointer(p.BatchBooking)
}

func (t *Transaction) copyReferences() {
	t.Counterparty.BIC = clonePointer(t.Counterparty.BIC)
	t.Address.Lines = append([]string(nil), t.Address.Lines...)
}

func (t CreditTransferTransaction) amount() int64 { return t.AmountCents }
func (t DirectDebitTransaction) amount() int64    { return t.AmountCents }

func (t CreditTransferTransaction) snapshot() CreditTransferTransaction {
	t.copyReferences()
	return t
}

func (t DirectDebitTransaction) snapshot() DirectDebitTransaction {
	t.copyReferences()
	return t
}

type transactionModel[T any] interface {
	amount() int64
	preflight(int) *Error
	snapshot() T
	write(*documentWriter, string)
}

type payment[T transactionModel[T]] struct {
	PaymentInfo
	currency                                        *string
	localInstrumentProprietary, categoryPurposeCode string
	originPartyID, originPartyScheme                string
	sequenceType                                    SequenceType
	creditorID                                      string
	creditorAddress                                 PostalAddress
	transactions                                    []T
}

func creditPayment(p CreditTransferPayment) payment[CreditTransferTransaction] {
	return payment[CreditTransferTransaction]{
		PaymentInfo: p.PaymentInfo, currency: p.Currency, localInstrumentProprietary: p.LocalInstrumentProprietary,
		categoryPurposeCode: p.CategoryPurposeCode, originPartyID: p.OriginPartyID, originPartyScheme: p.OriginPartyScheme,
		transactions: p.Transactions,
	}
}

func debitPayment(p DirectDebitPayment) payment[DirectDebitTransaction] {
	return payment[DirectDebitTransaction]{
		PaymentInfo: p.PaymentInfo, sequenceType: p.SequenceType, creditorID: p.CreditorID,
		creditorAddress: p.CreditorAddress, transactions: p.Transactions,
	}
}

func (p payment[T]) preflight(maxBytes int) *Error {
	if err := preflightParty(p.Origin, maxBytes); err != nil {
		return err
	}
	if err := preflightAddress(p.creditorAddress, maxBytes); err != nil {
		return err
	}
	if p.currency != nil {
		if err := checkByteLimit(*p.currency, "Ccy", maxBytes); err != nil {
			return err
		}
	}
	for _, pair := range []struct{ field, value string }{
		{"PmtInfId", p.ID},
		{"PmtMtd", string(p.Method)},
		{"DueDateFormat", p.DueDateFormat},
		{"InstrPrty", string(p.InstructionPriority)},
		{"LclInstrm", string(p.LocalInstrumentCode)},
		{"LclInstrm", p.localInstrumentProprietary},
		{"CtgyPurp", p.categoryPurposeCode},
		{"Id", p.originPartyID},
		{"SchmeNm", p.originPartyScheme},
		{"SeqTp", string(p.sequenceType)},
		{"CdtrSchmeId", p.creditorID},
	} {
		if err := checkByteLimit(pair.value, pair.field, maxBytes); err != nil {
			return err
		}
	}
	for i, tx := range p.transactions {
		if err := tx.preflight(maxBytes); err != nil {
			return err.at(-1, i)
		}
	}
	return nil
}

func (p payment[T]) snapshot() payment[T] {
	p.copyPointers()
	p.currency = clonePointer(p.currency)
	// Direct debit creditor postal addresses never emit AdrLine elements.
	p.creditorAddress.Lines = nil
	transactions := make([]T, len(p.transactions))
	for i, t := range p.transactions {
		transactions[i] = t.snapshot()
	}
	p.transactions = transactions
	return p
}
