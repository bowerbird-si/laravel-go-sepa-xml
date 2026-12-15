package sepaxml

import (
	"strconv"
	"strings"
	"sync"
	"time"
)

// CreditTransferFile holds a directly constructed SCT document (PHP: CreditTransferFile).
// Use NewCreditTransferFile to configure it. A file must not be copied after first use.
type CreditTransferFile struct {
	mu  sync.Mutex
	doc document[CreditTransferTransaction]
}

// NewCreditTransferFile creates a file with the supplied group header (PHP: CreditTransferFile).
func NewCreditTransferFile(header GroupHeader, opts ...Option) *CreditTransferFile {
	return &CreditTransferFile{doc: document[CreditTransferTransaction]{
		header: header, settings: configure(DefaultCreditTransferFormat(), opts),
	}}
}

// AddPayment appends a copy of the supplied credit transfer payment and its transactions.
func (f *CreditTransferFile) AddPayment(p CreditTransferPayment) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.doc.add(creditPayment(p))
}

// Format returns the selected message format.
func (f *CreditTransferFile) Format() MessageFormat { return f.doc.settings.format }

// Header returns the supplied group header and its test-message metadata.
func (f *CreditTransferFile) Header() GroupHeader { return f.doc.header }

// RenderXML returns the UTF-8 payment document (PHP: TransferFile XML generation).
func (f *CreditTransferFile) RenderXML() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.doc.render(false)
}

// Validate checks whether this document can be rendered (PHP: TransferFile validation).
func (f *CreditTransferFile) Validate() error {
	_, err := f.RenderXML()
	return err
}

// ValidateSchema renders and validates the current document (PHP: TransferFile XSD validation).
func (f *CreditTransferFile) ValidateSchema(opts ...ValidationOption) (ValidationResult, error) {
	data, err := f.RenderXML()
	if err != nil {
		return ValidationResult{}, err
	}
	return ValidateXML(data, f.Format(), validationOptions(f.doc.settings.limits, opts)...)
}

// DirectDebitFile holds a directly constructed SDD document (PHP: DirectDebitFile).
// Use NewDirectDebitFile to configure it. A file must not be copied after first use.
type DirectDebitFile struct {
	mu  sync.Mutex
	doc document[DirectDebitTransaction]
}

// NewDirectDebitFile creates a file with the supplied group header (PHP: DirectDebitFile).
func NewDirectDebitFile(header GroupHeader, opts ...Option) *DirectDebitFile {
	return &DirectDebitFile{doc: document[DirectDebitTransaction]{
		header: header, settings: configure(DefaultDirectDebitFormat(), opts),
	}}
}

// AddPayment appends a copy of the supplied direct debit payment and its transactions.
func (f *DirectDebitFile) AddPayment(p DirectDebitPayment) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.doc.add(debitPayment(p))
}

// Format returns the selected message format.
func (f *DirectDebitFile) Format() MessageFormat { return f.doc.settings.format }

// Header returns the supplied group header and its test-message metadata.
func (f *DirectDebitFile) Header() GroupHeader { return f.doc.header }

// RenderXML returns the UTF-8 payment document (PHP: TransferFile XML generation).
func (f *DirectDebitFile) RenderXML() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.doc.render(false)
}

// Validate checks whether this document can be rendered (PHP: TransferFile validation).
func (f *DirectDebitFile) Validate() error {
	_, err := f.RenderXML()
	return err
}

// ValidateSchema renders and validates the current document (PHP: TransferFile XSD validation).
func (f *DirectDebitFile) ValidateSchema(opts ...ValidationOption) (ValidationResult, error) {
	data, err := f.RenderXML()
	if err != nil {
		return ValidationResult{}, err
	}
	return ValidateXML(data, f.Format(), validationOptions(f.doc.settings.limits, opts)...)
}

type document[T transactionModel[T]] struct {
	header       GroupHeader
	settings     settings
	payments     []payment[T]
	transactions int
}

func (d *document[T]) add(p payment[T]) error {
	limits, err := d.settings.limits.resolve()
	if err != nil {
		return err
	}
	if len(d.payments) >= limits.MaxPaymentBlocks {
		return problem(ErrLimitExceeded, "PmtInf", "document exceeds the payment block limit")
	}
	if len(p.transactions) > limits.MaxTransactions-d.transactions {
		return problem(ErrLimitExceeded, "Transactions", "document exceeds the transaction limit")
	}
	if err := p.preflight(limits.MaxStringBytes); err != nil {
		return err.at(len(d.payments), err.transaction)
	}
	d.payments = append(d.payments, p.snapshot())
	d.transactions += len(p.transactions)
	return nil
}

func (d *document[T]) hasCustomDueDateFormat() bool {
	for _, p := range d.payments {
		if p.DueDateFormat != "" {
			return true
		}
	}
	return false
}

func (d *document[T]) sums() ([]int64, int64, *Error) {
	totals := make([]int64, len(d.payments))
	var groupSum int64
	for pi, p := range d.payments {
		if len(p.transactions) == 0 {
			return nil, 0, problem(ErrInvalidConfiguration, "Transactions", "payment requires at least one transaction").at(pi, -1)
		}
		for ti, t := range p.transactions {
			cents := t.amount()
			if err := ValidateTransactionAmount(cents); err != nil {
				return nil, 0, err.(*Error).at(pi, ti)
			}
			sum, err := addCents(totals[pi], cents)
			if err != nil {
				return nil, 0, err.at(pi, ti)
			}
			totals[pi] = sum
		}
		total, err := addCents(groupSum, totals[pi])
		if err != nil {
			return nil, 0, err.at(pi, -1)
		}
		groupSum = total
	}
	return totals, groupSum, nil
}

func (d *document[T]) render(convenience bool) (string, error) {
	s := d.settings
	f := s.format
	if !f.IsSupported() {
		return "", problem(ErrUnsupportedFormat, "MessageFormat", "format is outside the supported catalogue")
	}
	var transaction T
	_, credit := any(transaction).(CreditTransferTransaction)
	if credit != f.IsCreditTransfer() {
		return "", problem(ErrSchemaIncompatible, "MessageFormat", "format does not match the document type")
	}
	limits, err := s.limits.resolve()
	if err != nil {
		return "", err
	}
	if len(d.payments) == 0 {
		return "", problem(ErrInvalidConfiguration, "PmtInf", "document requires at least one payment block")
	}
	totals, total, err := d.sums()
	if err != nil {
		return "", err
	}
	now := s.clock().UTC()
	w := documentWriter{
		xmlWriter: xmlWriter{maxBytes: limits.MaxXMLBytes, payment: -1, transaction: -1},
		settings:  s, limits: limits,
	}
	w.append(xmlDeclaration)
	attributes := []xmlAttribute{{"xmlns", f.namespace()}, {"xmlns:xsi", xsiNamespace}}
	if s.schemaLocation {
		attributes = append(attributes, xmlAttribute{"xsi:schemaLocation", f.namespace() + " " + f.CanonicalName() + ".xsd"})
	}
	w.open("Document", attributes...)
	w.open(f.initiationTag())
	w.groupHeader(d.header, now, d.transactions, total)
	for i, p := range d.payments {
		if w.err != nil {
			break
		}
		w.payment = i
		writePayment(&w, p, totals[i], now, convenience)
	}
	w.close(f.initiationTag())
	w.close("Document")
	if w.err != nil {
		return "", w.err
	}
	return w.output.String(), nil
}

type documentWriter struct {
	xmlWriter
	settings settings
	limits   Limits
}

func (w *documentWriter) rawInput(fields ...xmlAttribute) {
	for _, field := range fields {
		if w.err != nil {
			return
		}
		w.fail(checkInputString(field.value, field.name, w.limits.MaxStringBytes))
	}
}

func (w *documentWriter) raw(fields ...xmlAttribute) {
	for _, field := range fields {
		if w.err != nil {
			return
		}
		w.fail(checkString(field.value, field.name, w.limits.MaxStringBytes))
	}
}

func (w *documentWriter) field(tag, value string, sanitize, required bool) {
	if w.err != nil || value == "" && !required {
		return
	}
	if sanitize {
		w.rawInput(xmlAttribute{tag, value})
		if value != "" && w.err == nil {
			value = w.settings.sanitizer.Sanitize(value)
			w.raw(xmlAttribute{tag, value})
		}
	} else {
		w.raw(xmlAttribute{tag, value})
	}
	if required && value == "" {
		w.fail(problem(ErrInvalidConfiguration, tag, "field is required"))
	}
	w.leaf(tag, value)
}

func (w *documentWriter) groupHeader(h GroupHeader, now time.Time, count int, total int64) {
	w.raw(xmlAttribute{"CreationDateTimeFormat", h.CreationDateTimeFormat}, xmlAttribute{"Issr", h.Issuer})
	w.rawInput(xmlAttribute{"SchmeNm", h.InitiatingPartyScheme})
	if w.err != nil {
		return
	}
	created := h.CreationDateTime
	if created.IsZero() {
		created = now
	}
	layout := h.CreationDateTimeFormat
	if layout == "" {
		layout = DefaultCreationDateTimeFormat
	}
	zoneName, _ := created.Zone()
	if len(zoneName) > w.limits.MaxStringBytes || exceedsTimeFormatLimit(layout, len(zoneName), w.limits.MaxStringBytes) {
		w.fail(problem(ErrLimitExceeded, "CreDtTm", "formatted timestamp exceeds the byte limit"))
		return
	}
	w.open("GrpHdr")
	w.field("MsgId", h.MessageID, false, true)
	w.field("CreDtTm", created.Format(layout), false, true)
	w.leaf("NbOfTxs", strconv.Itoa(count))
	if !w.settings.omitGroupSum {
		w.leaf("CtrlSum", formatCents(total))
	}
	w.open("InitgPty")
	w.field("Nm", h.InitiatingPartyName, true, true)
	w.organization(h.InitiatingPartyID, h.InitiatingPartyScheme, h.Issuer, false, w.settings.format.IsDirectDebit())
	w.close("InitgPty")
	w.close("GrpHdr")
}

func (w *documentWriter) organization(id, scheme, issuer string, sanitizeID, sepaScheme bool) {
	w.raw(xmlAttribute{"Issr", issuer})
	w.rawInput(xmlAttribute{"SchmeNm", scheme})
	if id == "" {
		return
	}
	w.open("Id")
	w.open("OrgId")
	w.open("Othr")
	w.field("Id", id, sanitizeID, true)
	if sepaScheme {
		w.code("SchmeNm", "Prtry", "SEPA", false)
	} else {
		w.code("SchmeNm", "Cd", scheme, true)
	}
	w.field("Issr", issuer, false, false)
	w.close("Othr")
	w.close("OrgId")
	w.close("Id")
}

func (w *documentWriter) code(wrapper, tag, value string, sanitize bool) {
	if value == "" {
		return
	}
	w.open(wrapper)
	w.field(tag, value, sanitize, true)
	w.close(wrapper)
}

func writePayment[T transactionModel[T]](w *documentWriter, p payment[T], total int64, now time.Time, convenience bool) {
	f := w.settings.format
	method := TRF
	if f.IsDirectDebit() {
		method = DD
	}
	if p.Method != "" {
		supplied, ok := readCode(w, "PmtMtd", string(p.Method), ParsePaymentMethod)
		if ok && supplied != method {
			w.fail(problem(ErrInvalidArgument, "PmtMtd", "payment method does not match the document type"))
		}
	}
	w.open("PmtInf")
	w.field("PmtInfId", p.ID, false, true)
	w.leaf("PmtMtd", string(method))
	if p.BatchBooking != nil {
		w.leaf("BtchBookg", strconv.FormatBool(*p.BatchBooking))
	} else if convenience && method == TRF {
		w.leaf("BtchBookg", "false")
	}
	w.leaf("NbOfTxs", strconv.Itoa(len(p.transactions)))
	w.leaf("CtrlSum", formatCents(total))

	priority, _ := readCode(w, "InstrPrty", string(p.InstructionPriority), ParseInstructionPriority)
	instrument, _ := readCode(w, "LclInstrm", string(p.LocalInstrumentCode), ParseLocalInstrumentCode)
	sequence, ok := readCode(w, "SeqTp", string(p.sequenceType), ParseSequenceType)
	if method == DD && !ok && w.err == nil {
		w.fail(problem(ErrInvalidConfiguration, "SeqTp", "direct debits require a collection sequence"))
	}
	if method == DD && instrument == "" {
		instrument = CORE
	}
	w.paymentType(priority, SEPA, instrument, p.localInstrumentProprietary, p.categoryPurposeCode, sequence)

	if method == TRF {
		writeCreditOrigin(w, p, now)
	} else {
		writeDebitOrigin(w, p, now, convenience)
	}
	for i, tx := range p.transactions {
		if w.err != nil {
			break
		}
		w.transaction = i
		fallback := ""
		if convenience {
			fallback = p.ID + strconv.Itoa(i)
		}
		tx.write(w, fallback)
	}
	w.transaction = -1
	w.close("PmtInf")
}

func readCode[T ~string](w *documentWriter, field, value string, parse func(string) (T, error)) (T, bool) {
	w.raw(xmlAttribute{field, value})
	if value == "" || w.err != nil {
		return "", false
	}
	code, err := parse(value)
	if err != nil {
		w.fail(err.(*Error))
		return "", false
	}
	return code, true
}

func (w *documentWriter) paymentType(priority InstructionPriority, level ServiceLevelCode, local LocalInstrumentCode, proprietary, category string, sequence SequenceType) {
	w.raw(xmlAttribute{"LclInstrm", proprietary}, xmlAttribute{"CtgyPurp", category})
	f := w.settings.format
	if f.variant != 1 && f.IsCreditTransfer() && (local != "" || proprietary != "") {
		w.fail(problem(ErrSchemaIncompatible, "LclInstrm", "local instrument is forbidden for this credit transfer variant"))
	}
	if priority == "" && level == "" && local == "" && proprietary == "" && category == "" && sequence == "" {
		return
	}
	w.open("PmtTpInf")
	if f.variant == 1 {
		w.field("InstrPrty", string(priority), false, false)
	}
	w.code("SvcLvl", "Cd", string(level), false)
	if local != "" {
		w.code("LclInstrm", "Cd", string(local), false)
	} else {
		w.code("LclInstrm", "Prtry", proprietary, false)
	}
	w.field("SeqTp", string(sequence), false, false)
	w.code("CtgyPurp", "Cd", category, false)
	w.close("PmtTpInf")
}

func exceedsTimeFormatLimit(layout string, zoneLen, maxBytes int) bool {
	if len(layout) > maxBytes {
		return true
	}
	est := len(layout)
	for i := 0; i < len(layout); {
		switch {
		case strings.HasPrefix(layout[i:], "Monday"):
			est += 3 // "Wednesday" (9) - "Monday" (6)
			i += 6
		case strings.HasPrefix(layout[i:], "January"):
			est += 2 // "September" (9) - "January" (7)
			i += 7
		case strings.HasPrefix(layout[i:], "MST"):
			if zoneLen > 3 {
				extra := zoneLen - 3
				if extra > maxBytes-est {
					return true
				}
				est += extra
			}
			i += 3
		case strings.HasPrefix(layout[i:], "2006"):
			i += 4
		case strings.HasPrefix(layout[i:], "15"),
			strings.HasPrefix(layout[i:], "01"),
			strings.HasPrefix(layout[i:], "02"),
			strings.HasPrefix(layout[i:], "03"),
			strings.HasPrefix(layout[i:], "04"),
			strings.HasPrefix(layout[i:], "05"),
			strings.HasPrefix(layout[i:], "06"),
			strings.HasPrefix(layout[i:], "07"):
			i += 2
		case layout[i] >= '1' && layout[i] <= '5':
			// Single-digit month/day/hour/minute/second tokens can expand from 1 to 2 bytes.
			est++
			i++
		default:
			i++
		}
		if est > maxBytes {
			return true
		}
	}
	return est > maxBytes
}

func (w *documentWriter) dueDate(tag string, date Date, layout string, wrapped bool) {
	w.raw(xmlAttribute{"DueDateFormat", layout})
	if w.err != nil {
		return
	}
	if layout == "" {
		layout = isoDateLayout
	}
	if exceedsTimeFormatLimit(layout, 0, w.limits.MaxStringBytes) {
		w.fail(problem(ErrLimitExceeded, tag, "formatted date exceeds the byte limit"))
		return
	}
	formatted := date.Format(layout)
	if wrapped {
		w.open(tag)
		w.field("Dt", formatted, false, true)
		w.close(tag)
		return
	}
	w.field(tag, formatted, false, true)
}

func writeCreditOrigin[T transactionModel[T]](w *documentWriter, p payment[T], now time.Time) {
	date := p.DueDate
	if date.IsZero() {
		date = DateFromTime(now)
	}
	w.dueDate("ReqdExctnDt", date, p.DueDateFormat, w.settings.format.wrappedExecutionDate())
	w.open("Dbtr")
	w.field("Nm", p.Origin.Name, true, true)
	w.organization(p.originPartyID, p.originPartyScheme, "", true, false)
	w.close("Dbtr")
	currency := "EUR"
	if p.currency != nil {
		currency = *p.currency
	}
	w.account("DbtrAcct", p.Origin.IBAN, currency)
	w.agent("DbtrAgt", p.Origin.BIC)
	w.leaf("ChrgBr", "SLEV")
}

func writeDebitOrigin[T transactionModel[T]](w *documentWriter, p payment[T], now time.Time, convenience bool) {
	date := p.DueDate
	if date.IsZero() && convenience {
		date = DateFromTime(now).AddDays(5)
	}
	w.dueDate("ReqdColltnDt", date, p.DueDateFormat, false)
	w.open("Cdtr")
	w.field("Nm", p.Origin.Name, true, true)
	w.address(p.creditorAddress, true)
	w.close("Cdtr")
	w.account("CdtrAcct", p.Origin.IBAN, "")
	w.agent("CdtrAgt", p.Origin.BIC)
	w.leaf("ChrgBr", "SLEV")
	if p.creditorID == "" {
		w.fail(problem(ErrInvalidConfiguration, "CdtrSchmeId", "creditor scheme identifier is required"))
	}
	w.open("CdtrSchmeId")
	w.open("Id")
	w.open("PrvtId")
	w.open("Othr")
	w.field("Id", p.creditorID, true, true)
	w.code("SchmeNm", "Prtry", "SEPA", false)
	w.close("Othr")
	w.close("PrvtId")
	w.close("Id")
	w.close("CdtrSchmeId")
}

func (w *documentWriter) account(tag, iban, currency string) {
	w.open(tag)
	w.code("Id", "IBAN", iban, false)
	if iban == "" {
		w.fail(problem(ErrInvalidConfiguration, "IBAN", "field is required"))
	}
	w.currency(currency)
	w.field("Ccy", currency, false, false)
	w.close(tag)
}

func (w *documentWriter) agent(tag string, bic *string) {
	f := w.settings.format
	if bic == nil {
		if w.settings.omitMissingAgent || f.IsCreditTransfer() && f.variant == 3 && tag == "CdtrAgt" {
			return
		}
		if f.variant == 2 {
			w.fail(problem(ErrSchemaIncompatible, f.bankCodeTag(), "BIC is required for this variant"))
			return
		}
	} else if *bic == "" {
		w.fail(problem(ErrInvalidArgument, f.bankCodeTag(), "explicit BIC cannot be empty"))
		return
	}
	w.open(tag)
	w.open("FinInstnId")
	if bic == nil {
		w.code("Othr", "Id", "NOTPROVIDED", false)
	} else {
		w.field(f.bankCodeTag(), *bic, false, true)
	}
	w.close("FinInstnId")
	w.close(tag)
}

func (w *documentWriter) address(address PostalAddress, origin bool) {
	f := w.settings.format
	w.rawInput(xmlAttribute{"StrtNm", address.StreetName}, xmlAttribute{"BldgNb", address.BuildingNumber},
		xmlAttribute{"Flr", address.FloorNumber}, xmlAttribute{"PstCd", address.PostCode},
		xmlAttribute{"TwnNm", address.TownName})
	w.raw(xmlAttribute{"Ctry", address.Country})
	hasLines := false
	for _, line := range address.Lines {
		if w.err != nil {
			return
		}
		w.raw(xmlAttribute{"AdrLine", line})
		hasLines = hasLines || line != ""
	}
	floor := !origin && f.allowsUETRAndFloor()
	structured := f.variant == 1 && (address.StreetName != "" || address.BuildingNumber != "" ||
		address.PostCode != "" || address.TownName != "" || floor && address.FloorNumber != "")
	if !structured && address.Country == "" && (origin || !hasLines) {
		return
	}
	w.open("PstlAdr")
	if f.variant == 1 {
		w.field("StrtNm", address.StreetName, true, false)
		w.field("BldgNb", address.BuildingNumber, true, false)
		if floor {
			w.field("Flr", address.FloorNumber, true, false)
		}
		w.field("PstCd", address.PostCode, true, false)
		w.field("TwnNm", address.TownName, true, false)
	}
	country := address.Country
	if origin {
		country = strings.ToUpper(country)
	}
	w.field("Ctry", country, false, false)
	if !origin {
		for _, line := range address.Lines {
			w.field("AdrLine", line, false, false)
		}
	}
	w.close("PstlAdr")
}

func (w *documentWriter) currency(currency string) {
	w.raw(xmlAttribute{"Ccy", currency})
	if currency != "" && (len(currency) != 3 || !allBytes(currency, asciiUpper)) {
		w.fail(problem(ErrInvalidArgument, "Ccy", "currency must use three uppercase letters"))
	}
}

func (w *documentWriter) paymentID(t Transaction, fallback string) {
	w.raw(xmlAttribute{"UETR", t.UETR})
	w.open("PmtId")
	w.field("InstrId", t.InstructionID, false, false)
	id := t.EndToEndID
	if id == "" {
		id = fallback
	}
	if id == "" {
		id = t.Counterparty.Name
	}
	w.field("EndToEndId", id, true, true)
	if w.settings.format.allowsUETRAndFloor() {
		w.field("UETR", t.UETR, false, false)
	}
	w.close("PmtId")
}

func (w *documentWriter) amount(t Transaction) {
	currency := t.Currency
	if currency == "" {
		currency = "EUR"
	}
	w.currency(currency)
	w.leaf("InstdAmt", formatCents(t.AmountCents), xmlAttribute{"Ccy", currency})
}

func (w *documentWriter) remittance(t Transaction) {
	w.rawInput(xmlAttribute{"Ustrd", t.RemittanceInformation}, xmlAttribute{"Issr", t.CreditorReferenceType})
	if t.CreditorReference == "" {
		w.code("RmtInf", "Ustrd", t.RemittanceInformation, true)
		return
	}
	w.open("RmtInf")
	w.open("Strd")
	w.open("CdtrRefInf")
	w.open("Tp")
	w.code("CdOrPrtry", "Cd", "SCOR", false)
	w.field("Issr", t.CreditorReferenceType, true, false)
	w.close("Tp")
	w.field("Ref", t.CreditorReference, true, true)
	w.close("CdtrRefInf")
	w.close("Strd")
	w.close("RmtInf")
}

func (t CreditTransferTransaction) write(w *documentWriter, fallback string) {
	w.open("CdtTrfTxInf")
	w.paymentID(t.Transaction, fallback)
	level, _ := readCode(w, "SvcLvl", string(t.ServiceLevelCode), ParseServiceLevelCode)
	local, _ := readCode(w, "LclInstrm", string(t.LocalInstrumentCode), ParseLocalInstrumentCode)
	w.paymentType("", level, local, t.LocalInstrumentProprietary, t.CategoryPurposeCode, "")
	w.open("Amt")
	w.amount(t.Transaction)
	w.close("Amt")
	w.agent("CdtrAgt", t.Counterparty.BIC)
	w.open("Cdtr")
	w.field("Nm", t.Counterparty.Name, true, true)
	w.address(t.Address, false)
	w.close("Cdtr")
	w.account("CdtrAcct", t.Counterparty.IBAN, "")
	w.code("Purp", "Cd", t.PurposeCode, false)
	w.remittance(t.Transaction)
	w.close("CdtTrfTxInf")
}

func (t DirectDebitTransaction) write(w *documentWriter, fallback string) {
	w.open("DrctDbtTxInf")
	w.paymentID(t.Transaction, fallback)
	w.amount(t.Transaction)
	w.open("DrctDbtTx")
	w.open("MndtRltdInf")
	w.field("MndtId", t.MandateID, true, true)
	w.field("DtOfSgntr", t.MandateSignDate.String(), false, true)
	w.amendment(t)
	w.close("MndtRltdInf")
	w.close("DrctDbtTx")
	w.agent("DbtrAgt", t.Counterparty.BIC)
	w.open("Dbtr")
	w.field("Nm", t.Counterparty.Name, true, true)
	w.address(t.Address, false)
	w.close("Dbtr")
	w.account("DbtrAcct", t.Counterparty.IBAN, "")
	w.code("UltmtDbtr", "Nm", t.UltimateDebtorName, true)
	w.remittance(t.Transaction)
	w.close("DrctDbtTxInf")
}

func (w *documentWriter) amendment(t DirectDebitTransaction) {
	w.raw(xmlAttribute{"OrgnlDbtrAcct", t.OriginalDebtorIBAN})
	if t.OriginalMandateID == "" && t.OriginalDebtorIBAN == "" && !t.AmendedDebtorAccount {
		return
	}
	w.leaf("AmdmntInd", "true")
	w.open("AmdmntInfDtls")
	w.field("OrgnlMndtId", t.OriginalMandateID, true, false)
	switch {
	case w.settings.format.variant == 1 && (t.AmendedDebtorAccount || t.OriginalDebtorIBAN != ""):
		w.open("OrgnlDbtrAcct")
		w.open("Id")
		w.code("Othr", "Id", "SMNDA", false)
		w.close("Id")
		w.close("OrgnlDbtrAcct")
	case t.AmendedDebtorAccount:
		w.open("OrgnlDbtrAgt")
		w.open("FinInstnId")
		w.code("Othr", "Id", "SMNDA", false)
		w.close("FinInstnId")
		w.close("OrgnlDbtrAgt")
	case t.OriginalDebtorIBAN != "":
		w.account("OrgnlDbtrAcct", t.OriginalDebtorIBAN, "")
	}
	w.close("AmdmntInfDtls")
}
