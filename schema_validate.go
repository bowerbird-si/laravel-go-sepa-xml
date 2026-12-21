package sepaxml

import (
	"encoding/xml"
	"errors"
	"io"
	"math/big"
	"strconv"
	"strings"
)

type validationSettings struct {
	strict             bool
	paymentPolicy      bool
	limits             Limits
	allowOmittedAgents bool
	allowCustomDueDate bool
}

// ValidationOption controls built-in schema validation.
type ValidationOption func(*validationSettings)

// WithStrictEPC enables additional EPC SEPA constraints (EUR-only amounts, 70-character party names,
// at most 2 address lines, EPC creditor scheme pattern, and positive whole-cent payment policy bounds).
func WithStrictEPC(strict bool) ValidationOption {
	return func(s *validationSettings) { s.strict = strict }
}

// WithPaymentPolicy enforces positive whole-cent transaction amounts (0.01 to 999999999.99)
// and the 18-digit aggregate control-sum ceiling (9999999999999999.99) on all formats,
// including base ISO variant 1 documents without a group control sum.
func WithPaymentPolicy(enforce bool) ValidationOption {
	return func(s *validationSettings) { s.paymentPolicy = enforce }
}

// WithValidationLimits applies XML, payment, transaction and field size limits to validation.
func WithValidationLimits(limits Limits) ValidationOption {
	return func(s *validationSettings) { s.limits = limits }
}

func validationOptions(limits Limits, opts []ValidationOption) []ValidationOption {
	return append([]ValidationOption{WithValidationLimits(limits)}, opts...)
}

// ValidateXML checks the SEPA structures and datatypes defined for format (PHP: TransferFile XSD validation).
// By default on variant 1, it enforces base ISO 20022 XSD rules (which permit up to 5 fractional digits and
// non-EUR currencies). Pass WithPaymentPolicy(true) to enforce positive whole-cent SEPA amount limits across
// all currencies, or WithStrictEPC(true) to enforce full EPC132-08/EPC130-08/EPC131-08 scheme rules.
// Schema violations return an invalid result. Unsupported formats and resource or encoding failures return an error.
func ValidateXML(xmlData string, format MessageFormat, opts ...ValidationOption) (ValidationResult, error) {
	var settings validationSettings
	for _, option := range opts {
		if option != nil {
			option(&settings)
		}
	}
	return validateXMLWithSettings(xmlData, format, settings)
}

func validateXMLWithSettings(xmlData string, format MessageFormat, settings validationSettings) (ValidationResult, error) {
	if !format.IsSupported() {
		return ValidationResult{}, problem(ErrUnsupportedFormat, "MessageFormat", "format is outside the supported catalogue")
	}
	limits, err := settings.limits.resolve()
	if err != nil {
		return ValidationResult{}, err
	}
	if err = checkString(xmlData, "XML", limits.MaxXMLBytes); err != nil {
		return ValidationResult{}, err
	}
	trimmed := strings.TrimPrefix(xmlData, "\uFEFF")
	preViolations, preErr := prescanXML(trimmed, limits)
	if preErr != nil {
		return ValidationResult{}, preErr
	}
	if len(preViolations) > 0 {
		return ValidationResult{Valid: false, Errors: preViolations}, nil
	}
	v := schemaValidator{
		decoder:       xml.NewDecoder(strings.NewReader(trimmed)),
		namespace:     format.namespace(),
		limits:        limits,
		paymentPolicy: settings.paymentPolicy || settings.strict || format.variant != 1,
	}
	v.document(schemaFor(format, settings))
	if v.err != nil {
		return ValidationResult{}, v.err
	}
	return ValidationResult{Valid: len(v.violations) == 0, Errors: v.violations}, nil
}

type fieldCheck func(string) bool

type elementRule struct {
	name          string
	check         fieldCheck
	children      []childRule
	requireChoice bool
	currency      fieldCheck
	// total describes elements with declared group/payment totals or a transaction amount.
	total totalKind
}

type childRule struct {
	element  elementRule
	min, max int
}

type totalKind uint8

const (
	noTotal totalKind = iota
	groupTotal
	paymentTotal
	transactionTotal
	documentTotal
	transactionCount
	declaredCount
	declaredSum
	postalAddressStrict
	debitScheme
)

func node(name string, children ...childRule) elementRule {
	return elementRule{name: name, children: children}
}
func choice(name string, pairs ...elementRule) elementRule {
	rule := elementRule{name: name, requireChoice: true}
	for _, pair := range pairs {
		rule.children = append(rule.children, optional(pair))
	}
	return rule
}
func leaf(name string, check fieldCheck) elementRule       { return elementRule{name: name, check: check} }
func required(element elementRule) childRule               { return childRule{element, 1, 1} }
func optional(element elementRule) childRule               { return childRule{element, 0, 1} }
func repeated(element elementRule, min, max int) childRule { return childRule{element, min, max} }
func role(element elementRule, kind totalKind) elementRule {
	element.total = kind
	return element
}

const noMaximum = int(^uint(0) >> 1)

func schemaFor(f MessageFormat, settings validationSettings) elementRule {
	legacy := f.variant != 1
	credit := f.IsCreditTransfer()
	sepa := legacy || settings.strict
	paymentPolicy := sepa || settings.paymentPolicy
	nameLimit := 140
	if sepa {
		nameLimit = 70
	}
	name := required(leaf("Nm", textLength(nameLimit)))
	id35 := textLength(35)
	if sepa {
		id35 = restrictedID(false)
	}
	schemeName := choice("SchmeNm", leaf("Cd", textLength(4)), leaf("Prtry", textLength(35)))
	organization := func(debit bool) elementRule {
		scheme := optional(schemeName)
		if debit {
			scheme = required(node("SchmeNm", required(leaf("Prtry", oneOf("SEPA")))))
		}
		return node("Id", required(node("OrgId", required(node("Othr",
			required(leaf("Id", id35)), scheme, optional(leaf("Issr", id35)),
		)))))
	}
	count := role(leaf("NbOfTxs", func(s string) bool { return len(s) > 0 && len(s) <= 15 && allBytes(s, asciiDigit) }), declaredCount)
	sum := role(leaf("CtrlSum", controlSumCheck(paymentPolicy)), declaredSum)
	group := role(node("GrpHdr", required(leaf("MsgId", id35)), required(leaf("CreDtTm", isoDateTime)),
		required(count), optional(sum), required(node("InitgPty", name, optional(organization(!credit))))), groupTotal)

	amount := leaf("InstdAmt", decimal(paymentPolicy))
	currency := currencyCode(sepa)
	amount.currency = currency
	amount.total = transactionTotal
	iban := leaf("IBAN", validIBAN)
	account := func(tag string, accountCurrency bool) elementRule {
		fields := []childRule{required(node("Id", required(iban)))}
		if accountCurrency {
			fields = append(fields, optional(leaf("Ccy", currencyCode(false))))
		}
		return node(tag, fields...)
	}
	agent := func(tag string, onlyBIC bool) elementRule {
		bic := leaf(f.bankCodeTag(), validBIC(f.bankCodeTag() == "BICFI"))
		fin := node("FinInstnId", required(bic))
		if !onlyBIC {
			fin = choice("FinInstnId", bic, node("Othr", required(leaf("Id", oneOf("NOTPROVIDED")))))
		}
		return node(tag, required(fin))
	}
	agentRule := func(tag string, onlyBIC, alwaysOptional bool) childRule {
		a := agent(tag, onlyBIC)
		if alwaysOptional || settings.allowOmittedAgents {
			return optional(a)
		}
		return required(a)
	}
	schemeID := id35
	if sepa {
		schemeID = creditorIdentifier
	}
	creditorScheme := node("CdtrSchmeId", required(node("Id", required(node("PrvtId", required(node("Othr",
		required(leaf("Id", schemeID)), required(node("SchmeNm", required(leaf("Prtry", oneOf("SEPA"))))),
	)))))))
	paymentID := node("PmtId", optional(leaf("InstrId", id35)), required(leaf("EndToEndId", id35)))
	if f.allowsUETRAndFloor() {
		paymentID.children = append(paymentID.children, optional(leaf("UETR", validUETR)))
	}
	address := postalRules(f, settings.strict)
	party := func(tag string) elementRule { return node(tag, name, optional(address)) }
	svc := node("SvcLvl", required(leaf("Cd", oneOf("SEPA"))))
	localCode := oneOf("CORE", "B2B", "COR1")
	if !credit && sepa {
		localCode = oneOf("CORE", "B2B")
	}
	localCd := leaf("Cd", localCode)
	if !credit && settings.strict {
		localCd = role(localCd, debitScheme)
	}
	local := node("LclInstrm", required(localCd))
	if credit {
		local = choice("LclInstrm", leaf("Cd", localCode), leaf("Prtry", textLength(35)))
	}
	category := node("CtgyPurp", required(leaf("Cd", textLength(4))))
	paymentType := node("PmtTpInf")
	if !legacy {
		paymentType.children = append(paymentType.children, optional(leaf("InstrPrty", oneOf("NORM", "HIGH"))))
	}
	paymentType.children = append(paymentType.children, required(svc))
	if credit {
		if !legacy {
			paymentType.children = append(paymentType.children, optional(local))
		}
		paymentType.children = append(paymentType.children, optional(category))
	} else {
		sequence := oneOf("FRST", "RCUR", "OOFF", "FNAL")
		if !sepa && f.version >= 8 {
			sequence = oneOf("FRST", "RCUR", "OOFF", "FNAL", "RPRE")
		}
		paymentType.children = append(paymentType.children, required(local), required(leaf("SeqTp", sequence)))
	}
	refType := node("Tp",
		required(node("CdOrPrtry", required(leaf("Cd", oneOf("SCOR"))))),
		optional(leaf("Issr", id35)),
	)
	ref := node("CdtrRefInf", required(refType), required(leaf("Ref", id35)))
	remittance := choice("RmtInf", leaf("Ustrd", textLength(140)), node("Strd", required(ref)))
	pmtSum := optional(sum)
	if sepa {
		pmtSum = required(sum)
	}
	payment := role(node("PmtInf", required(leaf("PmtInfId", id35)),
		required(leaf("PmtMtd", oneOf("DD"))), optional(leaf("BtchBookg", xmlBoolean)),
		required(count), pmtSum, required(paymentType)), paymentTotal)
	charge := required(leaf("ChrgBr", oneOf("SLEV")))
	dueDateCheck := isoDate
	if settings.allowCustomDueDate {
		dueDateCheck = textLength(35)
	}

	if credit {
		payment.children[1] = required(leaf("PmtMtd", oneOf("TRF")))
		reqDate := leaf("ReqdExctnDt", dueDateCheck)
		if f.wrappedExecutionDate() {
			if sepa {
				reqDate = node("ReqdExctnDt", required(leaf("Dt", dueDateCheck)))
			} else {
				reqDate = choice("ReqdExctnDt", leaf("Dt", dueDateCheck), leaf("DtTm", isoDateTime))
			}
		}
		txType := node("PmtTpInf", optional(svc))
		if !legacy {
			txType.children = append(txType.children, optional(local))
		}
		txType.children = append(txType.children, optional(category))
		purpose := node("Purp", required(leaf("Cd", textLength(4))))
		tx := role(node("CdtTrfTxInf", required(paymentID), optional(txType), required(node("Amt", required(amount))),
			agentRule("CdtrAgt", legacy, true), required(party("Cdtr")), required(account("CdtrAcct", false)),
			optional(purpose), optional(remittance)), transactionCount)
		payment.children = append(payment.children, required(reqDate), required(node("Dbtr", name, optional(organization(false)))),
			required(account("DbtrAcct", true)), agentRule("DbtrAgt", f.variant == 2, false), charge, repeated(tx, 1, noMaximum))
	} else {
		mandateID := id35
		if legacy {
			mandateID = restrictedID(true)
		}
		originalAccount := account("OrgnlDbtrAcct", false)
		amendment := node("AmdmntInfDtls", optional(leaf("OrgnlMndtId", mandateID)))
		if !legacy {
			other := node("Othr", required(leaf("Id", oneOf("SMNDA"))))
			originalAccount = node("OrgnlDbtrAcct", required(choice("Id", iban, other)))
		}
		amendment.children = append(amendment.children, optional(originalAccount))
		if legacy {
			other := node("Othr", required(leaf("Id", oneOf("SMNDA"))))
			originalAgent := node("OrgnlDbtrAgt", required(node("FinInstnId", required(other))))
			amendment.children = append(amendment.children, optional(originalAgent))
		}
		mandate := node("MndtRltdInf", required(leaf("MndtId", mandateID)), required(leaf("DtOfSgntr", isoDate)),
			optional(leaf("AmdmntInd", xmlBoolean)), optional(amendment))
		tx := role(node("DrctDbtTxInf", required(paymentID), required(amount), required(node("DrctDbtTx", required(mandate))),
			agentRule("DbtrAgt", f.variant == 2, false), required(party("Dbtr")), required(account("DbtrAcct", false)),
			optional(node("UltmtDbtr", name)), optional(remittance)), transactionCount)
		payment.children = append(payment.children, required(leaf("ReqdColltnDt", dueDateCheck)), required(party("Cdtr")),
			required(account("CdtrAcct", false)), agentRule("CdtrAgt", f.variant == 2, false), charge, required(creditorScheme),
			repeated(tx, 1, noMaximum))
	}
	return node("Document", required(role(node(f.initiationTag(), required(group), repeated(payment, 1, noMaximum)), documentTotal)))
}

func postalRules(f MessageFormat, strict bool) elementRule {
	var fields []childRule
	maxLines := 2
	if f.variant == 1 {
		if !strict {
			maxLines = 7
		}
		fields = append(fields, optional(leaf("StrtNm", textLength(70))), optional(leaf("BldgNb", textLength(16))))
		if f.allowsUETRAndFloor() {
			fields = append(fields, optional(leaf("Flr", textLength(70))))
		}
		townCheck := textLength(35)
		if strict {
			townCheck = nonBlankTextLength(35)
		}
		fields = append(fields, optional(leaf("PstCd", textLength(16))), optional(leaf("TwnNm", townCheck)))
	}
	fields = append(fields, optional(leaf("Ctry", func(s string) bool { return len(s) == 2 && allBytes(s, asciiUpper) })),
		repeated(leaf("AdrLine", textLength(70)), 0, maxLines))
	addr := node("PstlAdr", fields...)
	if strict {
		addr = role(addr, postalAddressStrict)
	}
	return addr
}

type schemaValidator struct {
	decoder                *xml.Decoder
	namespace              string
	limits                 Limits
	paymentPolicy          bool
	debitScheme            string
	payments, transactions int
	violations             []ValidationError
	err                    *Error
}

func (v *schemaValidator) stop() bool { return v.err != nil || len(v.violations) > 0 }

func (v *schemaValidator) fail(path, rule, message string) {
	v.violations = append(v.violations, ValidationError{path, rule, message})
}

func (v *schemaValidator) token(path string) (xml.Token, bool) {
	token, err := v.decoder.Token()
	if err != nil {
		if !errors.Is(err, io.EOF) {
			v.fail(path, "xml.syntax", "malformed XML")
		}
		return nil, false
	}
	if _, ok := token.(xml.Directive); ok {
		v.fail(path, "xml.directive", "XML directives are forbidden")
		return nil, false
	}
	return token, true
}

func xmlSpace(s []byte) bool {
	for _, b := range s {
		switch b {
		case ' ', '\r', '\n', '\t':
		default:
			return false
		}
	}
	return true
}

func (v *schemaValidator) document(root elementRule) {
	path := "/Document"
	seenRoot := false
	for !v.stop() {
		startOffset := v.decoder.InputOffset()
		token, ok := v.token(path)
		if !ok {
			if !seenRoot && !v.stop() {
				v.fail(path, "xml.root", "document root is required")
			}
			return
		}
		switch t := token.(type) {
		case xml.StartElement:
			if seenRoot || t.Name.Local != root.name || t.Name.Space != v.namespace {
				v.fail(path, "xml.root", "expected one Document in the selected ISO namespace")
				return
			}
			seenRoot = true
			v.element(t, root, path)
		case xml.CharData:
			if !xmlSpace(t) {
				v.fail(path, "xml.content", "character data outside the document root")
			}
		case xml.ProcInst:
			if t.Target == "xml" && startOffset != 0 {
				v.fail(path, "xml.declaration", "XML declaration must precede the document")
			}
		}
	}
}

type schemaTotals struct {
	actualCount, count int64
	hasCount           bool
	actualSum, sum     *big.Int
}

func (t *schemaTotals) merge(child schemaTotals) {
	t.actualCount += child.actualCount
	if child.actualSum != nil {
		if t.actualSum == nil {
			t.actualSum = child.actualSum
		} else {
			t.actualSum.Add(t.actualSum, child.actualSum)
		}
	}
	if child.hasCount {
		t.hasCount, t.count = true, child.count
	}
	if child.sum != nil {
		t.sum = child.sum
	}
}

func (v *schemaValidator) attributes(start xml.StartElement, rule elementRule, path string) {
	hasCurrency := false
	var seen map[xml.Name]struct{}
	if len(start.Attr) > 1 {
		seen = make(map[xml.Name]struct{}, len(start.Attr))
	}
	for _, a := range start.Attr {
		if seen != nil {
			if _, duplicate := seen[a.Name]; duplicate {
				v.fail(path, "attribute.duplicate", "attribute appears more than once")
				return
			}
			seen[a.Name] = struct{}{}
		}
		switch {
		case a.Name.Space == "xmlns" || a.Name.Space == "" && a.Name.Local == "xmlns":
			if len(a.Value) > maxMetadataAttrBytes(v.limits.MaxStringBytes) {
				v.err = problem(ErrLimitExceeded, "xmlns", "namespace attribute exceeds the byte limit")
			}
		case rule.name == "Document" && a.Name.Space == xsiNamespace && a.Name.Local == "schemaLocation":
			if len(a.Value) > maxMetadataAttrBytes(v.limits.MaxStringBytes) {
				v.err = problem(ErrLimitExceeded, "schemaLocation", "attribute exceeds the byte limit")
			}
		case rule.currency != nil && !hasCurrency && a.Name.Space == "" && a.Name.Local == "Ccy":
			if len(a.Value) > v.limits.MaxStringBytes {
				v.err = problem(ErrLimitExceeded, "Ccy", "attribute exceeds the byte limit")
			} else if !rule.currency(a.Value) {
				v.fail(path+"/@Ccy", "datatype", "currency is incompatible with the schema")
			}
			hasCurrency = true
		default:
			v.fail(path, "attribute.unexpected", "attribute is forbidden at this location")
		}
		if v.stop() {
			return
		}
	}
	if rule.currency != nil && !hasCurrency {
		v.fail(path+"/@Ccy", "attribute.required", "currency attribute is required")
	}
}

func (v *schemaValidator) element(start xml.StartElement, rule elementRule, path string) schemaTotals {
	var totals schemaTotals
	switch rule.total {
	case paymentTotal:
		v.payments++
		if v.payments > v.limits.MaxPaymentBlocks {
			v.err = problem(ErrLimitExceeded, "PmtInf", "document exceeds the payment block limit")
		}
	case transactionCount:
		v.transactions++
		if v.transactions > v.limits.MaxTransactions {
			v.err = problem(ErrLimitExceeded, "Transactions", "document exceeds the transaction limit")
		}
	}
	if v.stop() {
		return totals
	}
	v.attributes(start, rule, path)
	var content strings.Builder
	index, repeats, children := 0, 0, 0
	var hasStructuredAddr, hasTownName, hasCountry, hasAdrLine bool
	for !v.stop() {
		token, ok := v.token(path)
		if !ok {
			if !v.stop() {
				v.fail(path, "xml.syntax", "element is incomplete")
			}
			break
		}
		switch t := token.(type) {
		case xml.CharData:
			if rule.check == nil {
				if !xmlSpace(t) {
					v.fail(path, "element.content", "element must contain only child elements")
				}
			} else if len(t) > v.limits.MaxStringBytes-content.Len() {
				v.err = problem(ErrLimitExceeded, rule.name, "field exceeds the byte limit")
			} else {
				content.Write(t)
			}
		case xml.StartElement:
			if t.Name.Space != v.namespace || rule.requireChoice && children != 0 {
				v.fail(path, "element.sequence", "unexpected element or namespace")
				return totals
			}
			for index < len(rule.children) {
				allowed := rule.children[index]
				if t.Name.Local == allowed.element.name && repeats < allowed.max {
					break
				}
				if repeats < allowed.min {
					v.fail(path+"/"+allowed.element.name, "element.sequence", "required child is missing or out of order")
					return totals
				}
				index++
				repeats = 0
			}
			if index == len(rule.children) {
				v.fail(path, "element.sequence", "unexpected or out-of-order child element")
				return totals
			}
			child := rule.children[index].element
			if rule.total == postalAddressStrict {
				switch child.name {
				case "StrtNm", "BldgNb", "Flr", "PstCd":
					hasStructuredAddr = true
				case "TwnNm":
					hasStructuredAddr = true
					hasTownName = true
				case "Ctry":
					hasCountry = true
				case "AdrLine":
					hasAdrLine = true
				}
			}
			totals.merge(v.element(t, child, path+"/"+child.name))
			repeats++
			children++
		case xml.EndElement:
			for ; index < len(rule.children); index++ {
				allowed := rule.children[index]
				if repeats < allowed.min {
					v.fail(path+"/"+allowed.element.name, "element.required", "required child is missing")
					return totals
				}
				repeats = 0
			}
			if rule.requireChoice && children == 0 {
				v.fail(path, "element.required", "a child is required")
				return totals
			}
			if rule.total == postalAddressStrict && (hasStructuredAddr || !hasAdrLine) && (!hasTownName || !hasCountry) {
				v.fail(path, "epc.address", "strict EPC addresses require non-blank TwnNm and Ctry unless using unstructured AdrLine")
				return totals
			}
			return v.complete(rule, path, content.String(), totals)
		case xml.ProcInst:
			if t.Target == "xml" {
				v.fail(path, "xml.declaration", "XML declaration cannot appear inside an element")
			}
		}
	}
	return totals
}

func (v *schemaValidator) complete(rule elementRule, path, text string, totals schemaTotals) schemaTotals {
	if rule.check != nil && !rule.check(text) {
		v.fail(path, "datatype", "field does not satisfy the schema datatype")
		return totals
	}
	switch rule.total {
	case declaredCount:
		totals.count, _ = strconv.ParseInt(text, 10, 64)
		totals.hasCount = true
	case declaredSum:
		totals.sum, _ = scaledDecimal(text, 5)
	case transactionTotal:
		totals.actualSum, _ = scaledDecimal(text, 5)
	case transactionCount:
		totals.actualCount = 1
	case debitScheme:
		if v.debitScheme == "" {
			v.debitScheme = text
		} else if v.debitScheme != text {
			v.fail(path, "epc.scheme", "strict EPC direct debit messages must use one local instrument scheme")
		}
	case paymentTotal, documentTotal:
		headerPath := path
		if rule.total == documentTotal {
			headerPath += "/GrpHdr"
		}
		if totals.count != totals.actualCount {
			v.fail(headerPath+"/NbOfTxs", "arithmetic.count", "declared transaction count differs from actual count")
		}
		if totals.actualSum != nil && exceedsAggregateCeiling(totals.actualSum, v.paymentPolicy) {
			v.fail(headerPath+"/CtrlSum", "arithmetic.ceiling", "aggregate control sum exceeds the maximum allowed total")
		}
		if totals.sum != nil && (totals.actualSum == nil || totals.sum.Cmp(totals.actualSum) != 0) {
			v.fail(headerPath+"/CtrlSum", "arithmetic.sum", "declared control sum differs from actual sum")
		}
		totals.hasCount, totals.sum = false, nil
	}
	return totals
}

func textLength(max int) fieldCheck {
	return func(s string) bool {
		// UTF-8 has already been checked before parsing.
		count := 0
		for range s {
			count++
		}
		return count >= 1 && count <= max
	}
}

func oneOf(values ...string) fieldCheck {
	return func(s string) bool {
		for _, value := range values {
			if s == value {
				return true
			}
		}
		return false
	}
}

func restrictedID(noSpace bool) fieldCheck {
	return func(s string) bool {
		if len(s) == 0 || len(s) > 35 {
			return false
		}
		for _, r := range s {
			if !basicLatin(r) || noSpace && r == ' ' {
				return false
			}
		}
		return true
	}
}

func creditorIdentifier(s string) bool {
	return len(s) >= 8 && len(s) <= 35 && allBytes(s[:2], asciiLetter) && allBytes(s[2:4], asciiDigit) &&
		allBytes(s[4:], func(b byte) bool { return basicLatin(rune(b)) && b != ' ' })
}

func currencyCode(sepa bool) fieldCheck {
	if sepa {
		return oneOf("EUR")
	}
	return func(s string) bool { return len(s) == 3 && allBytes(s, asciiUpper) }
}

func validIBAN(s string) bool {
	return len(s) >= 5 && len(s) <= 34 && allBytes(s[:2], asciiUpper) && allBytes(s[2:4], asciiDigit) &&
		allBytes(s[4:], func(b byte) bool { return asciiLetter(b) || asciiDigit(b) })
}

func validBIC(modern bool) fieldCheck {
	return func(s string) bool {
		if len(s) != 8 && len(s) != 11 {
			return false
		}
		alphanumeric := func(b byte) bool { return asciiUpper(b) || asciiDigit(b) }
		if modern {
			return allBytes(s[:4], alphanumeric) && allBytes(s[4:6], asciiUpper) && allBytes(s[6:], alphanumeric)
		}
		return allBytes(s[:6], asciiUpper) && (asciiUpper(s[6]) || s[6] >= '2' && s[6] <= '9') &&
			alphanumeric(s[7]) && s[7] != 'O' && allBytes(s[8:], alphanumeric)
	}
}

func validUETR(s string) bool {
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' ||
		s[14] != '4' || !strings.ContainsRune("89ab", rune(s[19])) {
		return false
	}
	hex := func(b byte) bool { return asciiDigit(b) || b >= 'a' && b <= 'f' }
	return allBytes(s[:8], hex) && allBytes(s[9:13], hex) && allBytes(s[14:18], hex) &&
		allBytes(s[19:23], hex) && allBytes(s[24:], hex)
}

func xmlBoolean(s string) bool { return s == "true" || s == "false" || s == "0" || s == "1" }

func isoDate(s string) bool {
	_, err := ParseDate(s)
	return err == nil
}

func nonBlankTextLength(max int) fieldCheck {
	checkLen := textLength(max)
	return func(s string) bool {
		return checkLen(s) && strings.TrimSpace(s) != ""
	}
}

func isoDateTime(s string) bool {
	if len(s) < 19 || s[10] != 'T' || s[13] != ':' || s[16] != ':' || !isoDate(s[:10]) ||
		!allBytes(s[11:13], asciiDigit) || !allBytes(s[14:16], asciiDigit) || !allBytes(s[17:19], asciiDigit) {
		return false
	}
	hour, minute, second := number(s[11:13]), number(s[14:16]), number(s[17:19])
	endOfDay := hour == 24 && minute == 0 && second == 0
	if !endOfDay && (hour > 23 || minute > 59 || second > 59) {
		return false
	}
	zone := s[19:]
	if strings.HasPrefix(zone, ".") {
		i := 1
		for i < len(zone) && asciiDigit(zone[i]) {
			if endOfDay && zone[i] != '0' {
				return false
			}
			i++
		}
		if i == 1 {
			return false
		}
		zone = zone[i:]
	}
	if zone == "" || zone == "Z" {
		return true
	}
	return len(zone) == 6 && (zone[0] == '+' || zone[0] == '-') && zone[3] == ':' &&
		allBytes(zone[1:3], asciiDigit) && allBytes(zone[4:6], asciiDigit) &&
		number(zone[4:6]) < 60 && (number(zone[1:3]) < 14 || zone[1:3] == "14" && zone[4:6] == "00")
}

// scaledDecimal returns an exact decimal at the given scale. The schema limits
// significant digits, so arithmetic remains bounded even for long lexical zeros.
func scaledDecimal(s string, scale int) (*big.Int, bool) {
	s = strings.Trim(s, " \r\n\t")
	negative := strings.HasPrefix(s, "-")
	if negative || strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	whole, frac, _ := strings.Cut(s, ".")
	if (len(whole) == 0 && len(frac) == 0) || !allBytes(whole, asciiDigit) || !allBytes(frac, asciiDigit) {
		return nil, false
	}
	whole = strings.TrimLeft(whole, "0")
	frac = strings.TrimRight(frac, "0")
	if len(whole)+len(frac) > 18 || len(frac) > scale || negative && (whole != "" || frac != "") {
		return nil, false
	}
	value, _ := new(big.Int).SetString(whole+frac+strings.Repeat("0", scale-len(frac)), 10)
	return value, true
}

var (
	// Scale-5 representation of 9999999999999999.99 (18 total digits, 2 decimal places).
	maxPaymentAggregateScaled, _ = new(big.Int).SetString("999999999999999999000", 10)
)

func exceedsAggregateCeiling(sum *big.Int, paymentPolicy bool) bool {
	if sum.Sign() < 0 {
		return true
	}
	if paymentPolicy {
		return sum.Cmp(maxPaymentAggregateScaled) > 0
	}
	// Base ISO DecimalNumber permits at most 18 total significant digits (whole + fractional without trailing fractional zeros).
	digits := sum.String()
	if len(digits) <= 5 {
		digits = strings.Repeat("0", 6-len(digits)) + digits
	}
	whole := strings.TrimLeft(digits[:len(digits)-5], "0")
	frac := strings.TrimRight(digits[len(digits)-5:], "0")
	return len(whole)+len(frac) > 18
}

func maxMetadataAttrBytes(maxStringBytes int) int {
	const minEnvelopeMetadataBytes = 256
	if maxStringBytes < minEnvelopeMetadataBytes {
		return minEnvelopeMetadataBytes
	}
	return maxStringBytes
}

func controlSumCheck(paymentPolicy bool) fieldCheck {
	if paymentPolicy {
		maximum := big.NewInt(MaxControlSumCents)
		return func(s string) bool {
			amount, ok := scaledDecimal(s, 2)
			return ok && amount.Cmp(maximum) <= 0
		}
	}
	return func(s string) bool {
		_, ok := scaledDecimal(s, 5)
		return ok
	}
}

func decimal(paymentPolicy bool) fieldCheck {
	if paymentPolicy {
		minimum := big.NewInt(MinAmountCents)
		maximum := big.NewInt(MaxAmountCents)
		return func(s string) bool {
			amount, ok := scaledDecimal(s, 2)
			return ok && amount.Cmp(minimum) >= 0 && amount.Cmp(maximum) <= 0
		}
	}
	return func(s string) bool {
		_, ok := scaledDecimal(s, 5)
		return ok
	}
}

const (
	xmlNamespaceURI   = "http://www.w3.org/XML/1998/namespace"
	xmlnsNamespaceURI = "http://www.w3.org/2000/xmlns/"
	maxXMLAttributes  = 16
)

// prescanXML enforces lexical bounds and XML 1.0 / Namespaces 1.0 constraints on raw input bytes
// before encoding/xml allocates tokens, attributes, or unescaped character strings.
func prescanXML(raw string, limits Limits) ([]ValidationError, *Error) {
	metaLimit := maxMetadataAttrBytes(limits.MaxStringBytes)
	maxTagBytes := metaLimit*8 + 256
	if maxTagBytes <= 0 || maxTagBytes > limits.MaxXMLBytes {
		maxTagBytes = limits.MaxXMLBytes
	}
	maxTextBytes := limits.MaxStringBytes * 6
	if maxTextBytes <= 0 || maxTextBytes > limits.MaxXMLBytes {
		maxTextBytes = limits.MaxXMLBytes
	}
	n := len(raw)
	i := 0
	for i < n {
		if raw[i] != '<' {
			start := i
			for i < n && raw[i] != '<' {
				b := raw[i]
				if b == ']' && i+2 < n && raw[i+1] == ']' && raw[i+2] == '>' {
					return []ValidationError{{"/Document", "xml.syntax", "character data cannot contain ]]>"}}, nil
				}
				if b == '&' {
					next, ok := scanXMLReference(raw, i)
					if !ok {
						return []ValidationError{{"/Document", "xml.charref", "invalid or forbidden XML character reference"}}, nil
					}
					if next-start > maxTextBytes {
						return nil, problem(ErrLimitExceeded, "XML", "character data exceeds the byte limit")
					}
					i = next
					continue
				}
				if i-start+1 > maxTextBytes {
					return nil, problem(ErrLimitExceeded, "XML", "character data exceeds the byte limit")
				}
				i++
			}
			continue
		}
		// Starts with '<'
		if i+1 >= n {
			return []ValidationError{{"/Document", "xml.syntax", "unterminated XML markup"}}, nil
		}
		switch raw[i+1] {
		case '!':
			if strings.HasPrefix(raw[i:], "<!--") {
				end := strings.Index(raw[i+4:], "-->")
				if end < 0 {
					return []ValidationError{{"/Document", "xml.syntax", "unterminated XML comment"}}, nil
				}
				body := raw[i+4 : i+4+end]
				if len(body) > limits.MaxStringBytes {
					return nil, problem(ErrLimitExceeded, "XML", "comment exceeds the byte limit")
				}
				if strings.Contains(body, "--") || strings.HasSuffix(body, "-") {
					return []ValidationError{{"/Document", "xml.syntax", "malformed XML comment"}}, nil
				}
				i = i + 4 + end + 3
				continue
			}
			return []ValidationError{{"/Document", "xml.directive", "XML directives are forbidden"}}, nil
		case '?':
			end := strings.Index(raw[i+2:], "?>")
			if end < 0 {
				return []ValidationError{{"/Document", "xml.syntax", "unterminated processing instruction"}}, nil
			}
			body := raw[i+2 : i+2+end]
			if len(body) > metaLimit {
				return nil, problem(ErrLimitExceeded, "XML", "processing instruction exceeds the byte limit")
			}
			targetEnd, ok := scanXMLNameEnd(body)
			if !ok {
				return []ValidationError{{"/Document", "xml.syntax", "malformed processing instruction target"}}, nil
			}
			target := body[:targetEnd]
			rest := body[targetEnd:]
			if len(rest) > 0 && !isXMLSpaceByte(rest[0]) {
				return []ValidationError{{"/Document", "xml.syntax", "malformed processing instruction"}}, nil
			}
			if strings.EqualFold(target, "xml") {
				if i != 0 || target != "xml" || !validXMLDeclaration(rest) {
					return []ValidationError{{"/Document", "xml.declaration", "malformed or misplaced XML declaration"}}, nil
				}
			}
			i = i + 2 + end + 2
		case '/':
			end := strings.IndexByte(raw[i+2:], '>')
			if end < 0 {
				return []ValidationError{{"/Document", "xml.syntax", "unterminated end tag"}}, nil
			}
			if end+3 > maxTagBytes {
				return nil, problem(ErrLimitExceeded, "XML", "tag exceeds the byte limit")
			}
			i = i + 2 + end + 1
		default:
			next, violations, err := scanStartTag(raw, i, maxTagBytes, limits.MaxStringBytes, metaLimit)
			if err != nil {
				return nil, err
			}
			if len(violations) > 0 {
				return violations, nil
			}
			i = next
		}
	}
	return nil, nil
}

func scanXMLNameEnd(s string) (int, bool) {
	if len(s) == 0 {
		return 0, false
	}
	// XML 1.0 NameStartChar: ASCII letter, '_', ':', or non-ASCII UTF-8 leading byte (>= 0x80).
	b0 := s[0]
	if !(asciiLetter(b0) || b0 == '_' || b0 == ':' || b0 >= 0x80) {
		return 0, false
	}
	i := 1
	for i < len(s) {
		b := s[i]
		if asciiLetter(b) || asciiDigit(b) || b == '_' || b == ':' || b == '-' || b == '.' || b >= 0x80 {
			i++
			continue
		}
		break
	}
	return i, true
}

func isXMLSpaceByte(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

func scanXMLReference(raw string, start int) (int, bool) {
	semi := strings.IndexByte(raw[start+1:], ';')
	if semi <= 0 || semi > 16 {
		return 0, false
	}
	ref := raw[start+1 : start+1+semi]
	end := start + 1 + semi + 1
	switch ref {
	case "amp", "lt", "gt", "quot", "apos":
		return end, true
	}
	if ref[0] != '#' || len(ref) < 2 {
		return 0, false
	}
	var value uint64
	var err error
	if ref[1] == 'x' {
		if len(ref) < 3 || !allBytes(ref[2:], func(b byte) bool {
			return asciiDigit(b) || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
		}) {
			return 0, false
		}
		value, err = strconv.ParseUint(ref[2:], 16, 32)
	} else {
		if !allBytes(ref[1:], asciiDigit) {
			return 0, false
		}
		value, err = strconv.ParseUint(ref[1:], 10, 32)
	}
	if err != nil || value > 0x10ffff || (value >= 0xd800 && value <= 0xdfff) || !xmlRune(rune(value)) {
		return 0, false
	}
	return end, true
}

func validXMLDeclaration(rest string) bool {
	i := 0
	n := len(rest)
	skipSpace := func() bool {
		start := i
		for i < n && isXMLSpaceByte(rest[i]) {
			i++
		}
		return i > start
	}
	readAttr := func(expectedName string) (string, bool) {
		if !strings.HasPrefix(rest[i:], expectedName) {
			return "", false
		}
		i += len(expectedName)
		for i < n && isXMLSpaceByte(rest[i]) {
			i++
		}
		if i >= n || rest[i] != '=' {
			return "", false
		}
		i++
		for i < n && isXMLSpaceByte(rest[i]) {
			i++
		}
		if i >= n || (rest[i] != '"' && rest[i] != '\'') {
			return "", false
		}
		quote := rest[i]
		i++
		valStart := i
		for i < n && rest[i] != quote {
			i++
		}
		if i >= n {
			return "", false
		}
		val := rest[valStart:i]
		i++
		return val, true
	}

	if !skipSpace() {
		return false
	}
	version, ok := readAttr("version")
	if !ok || version != "1.0" {
		return false
	}
	hadSpace := skipSpace()
	if i < n && strings.HasPrefix(rest[i:], "encoding") {
		if !hadSpace {
			return false
		}
		enc, ok := readAttr("encoding")
		if !ok || !strings.EqualFold(enc, "UTF-8") {
			return false
		}
		hadSpace = skipSpace()
	}
	if i < n && strings.HasPrefix(rest[i:], "standalone") {
		if !hadSpace {
			return false
		}
		standalone, ok := readAttr("standalone")
		if !ok || (standalone != "yes" && standalone != "no") {
			return false
		}
		skipSpace()
	}
	return i == n
}

func scanStartTag(raw string, start, maxTagBytes, maxStringBytes, metaLimit int) (int, []ValidationError, *Error) {
	n := len(raw)
	limit := start + maxTagBytes
	if limit > n {
		limit = n
	}
	i := start + 1
	// Skip element name.
	for i < limit && !isXMLSpaceByte(raw[i]) && raw[i] != '>' && raw[i] != '/' {
		if raw[i] == '<' {
			return 0, []ValidationError{{"/Document", "xml.syntax", "malformed start tag"}}, nil
		}
		i++
	}
	attrs := 0
	needSpace := false
	for i < limit {
		wsStart := i
		for i < limit && isXMLSpaceByte(raw[i]) {
			i++
		}
		hadSpace := i > wsStart
		if i >= limit {
			break
		}
		if raw[i] == '>' {
			return i + 1, nil, nil
		}
		if raw[i] == '/' {
			if i+1 < limit && raw[i+1] == '>' {
				return i + 2, nil, nil
			}
			return 0, []ValidationError{{"/Document", "xml.syntax", "malformed empty-element tag"}}, nil
		}
		if needSpace && !hadSpace {
			return 0, []ValidationError{{"/Document", "xml.syntax", "missing whitespace between XML attributes"}}, nil
		}
		attrs++
		if attrs > maxXMLAttributes {
			return 0, nil, problem(ErrLimitExceeded, "XML", "element exceeds the attribute count limit")
		}
		nameStart := i
		for i < limit && !isXMLSpaceByte(raw[i]) && raw[i] != '=' && raw[i] != '>' && raw[i] != '<' {
			i++
		}
		attrName := raw[nameStart:i]
		if len(attrName) == 0 || len(attrName) > metaLimit {
			if len(attrName) > metaLimit {
				return 0, nil, problem(ErrLimitExceeded, "XML", "attribute name exceeds the byte limit")
			}
			return 0, []ValidationError{{"/Document", "xml.syntax", "malformed attribute"}}, nil
		}
		for i < limit && isXMLSpaceByte(raw[i]) {
			i++
		}
		if i >= limit || raw[i] != '=' {
			return 0, []ValidationError{{"/Document", "xml.syntax", "malformed attribute"}}, nil
		}
		i++
		for i < limit && isXMLSpaceByte(raw[i]) {
			i++
		}
		if i >= limit || (raw[i] != '"' && raw[i] != '\'') {
			return 0, []ValidationError{{"/Document", "xml.syntax", "malformed attribute value"}}, nil
		}
		quote := raw[i]
		i++
		valLimit := maxStringBytes
		isMetaAttr := attrName == "xmlns" || strings.HasPrefix(attrName, "xmlns:") || strings.HasSuffix(attrName, ":schemaLocation")
		if isMetaAttr {
			valLimit = metaLimit
		}
		valStart := i
		for i < limit && raw[i] != quote {
			if raw[i] == '<' {
				return 0, []ValidationError{{"/Document", "xml.syntax", "malformed attribute value"}}, nil
			}
			if raw[i] == '&' {
				next, ok := scanXMLReference(raw, i)
				if !ok || next > limit {
					return 0, []ValidationError{{"/Document", "xml.charref", "invalid or forbidden XML character reference"}}, nil
				}
				if next-valStart > valLimit {
					return 0, nil, problem(ErrLimitExceeded, "XML", "attribute exceeds the byte limit")
				}
				i = next
				continue
			}
			if i-valStart+1 > valLimit {
				return 0, nil, problem(ErrLimitExceeded, "XML", "attribute exceeds the byte limit")
			}
			i++
		}
		if i >= limit {
			break
		}
		rawVal := raw[valStart:i]
		i++
		needSpace = true
		if attrName == "xmlns" || strings.HasPrefix(attrName, "xmlns:") {
			if !validNamespaceBinding(attrName, unescapeBasicEntities(rawVal)) {
				return 0, []ValidationError{{"/Document", "xml.namespace", "invalid or reserved XML namespace binding"}}, nil
			}
		}
	}
	if limit < n {
		return 0, nil, problem(ErrLimitExceeded, "XML", "tag exceeds the byte limit")
	}
	return 0, []ValidationError{{"/Document", "xml.syntax", "unterminated start tag"}}, nil
}

func unescapeBasicEntities(s string) string {
	if !strings.ContainsRune(s, '&') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] != '&' {
			b.WriteByte(s[i])
			i++
			continue
		}
		semi := strings.IndexByte(s[i+1:], ';')
		if semi <= 0 {
			b.WriteByte(s[i])
			i++
			continue
		}
		ref := s[i+1 : i+1+semi]
		i += semi + 2
		switch ref {
		case "amp":
			b.WriteByte('&')
		case "lt":
			b.WriteByte('<')
		case "gt":
			b.WriteByte('>')
		case "quot":
			b.WriteByte('"')
		case "apos":
			b.WriteByte('\'')
		default:
			if len(ref) >= 2 && ref[0] == '#' {
				var v uint64
				if ref[1] == 'x' {
					v, _ = strconv.ParseUint(ref[2:], 16, 32)
				} else {
					v, _ = strconv.ParseUint(ref[1:], 10, 32)
				}
				b.WriteRune(rune(v))
			}
		}
	}
	return b.String()
}

func validNamespaceBinding(attrName, uri string) bool {
	if attrName == "xmlns" {
		return uri != xmlNamespaceURI && uri != xmlnsNamespaceURI
	}
	prefix := strings.TrimPrefix(attrName, "xmlns:")
	if prefix == "" || prefix == "xmlns" {
		return false
	}
	if prefix == "xml" {
		return uri == xmlNamespaceURI
	}
	if uri == "" || uri == xmlNamespaceURI || uri == xmlnsNamespaceURI {
		return false
	}
	return true
}
