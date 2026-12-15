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
	strict bool
	limits Limits
}

// ValidationOption controls built-in schema validation.
type ValidationOption func(*validationSettings)

// WithStrictEPC enables additional EPC SEPA constraints, such as EUR-only amounts.
func WithStrictEPC(strict bool) ValidationOption {
	return func(s *validationSettings) { s.strict = strict }
}

// WithValidationLimits applies XML, payment, transaction and field size limits to validation.
func WithValidationLimits(limits Limits) ValidationOption {
	return func(s *validationSettings) { s.limits = limits }
}

func validationOptions(limits Limits, opts []ValidationOption) []ValidationOption {
	return append([]ValidationOption{WithValidationLimits(limits)}, opts...)
}

// ValidateXML checks the SEPA structures and datatypes defined for format (PHP: TransferFile XSD validation).
// Schema violations return an invalid result. Unsupported formats and resource or encoding failures return an error.
func ValidateXML(xmlData string, format MessageFormat, opts ...ValidationOption) (ValidationResult, error) {
	if !format.IsSupported() {
		return ValidationResult{}, problem(ErrUnsupportedFormat, "MessageFormat", "format is outside the supported catalogue")
	}
	var settings validationSettings
	for _, option := range opts {
		if option != nil {
			option(&settings)
		}
	}
	limits, err := settings.limits.resolve()
	if err != nil {
		return ValidationResult{}, err
	}
	if err = checkString(xmlData, "XML", limits.MaxXMLBytes); err != nil {
		return ValidationResult{}, err
	}
	v := schemaValidator{
		decoder:   xml.NewDecoder(strings.NewReader(strings.TrimPrefix(xmlData, "\uFEFF"))),
		namespace: format.namespace(), limits: limits,
	}
	v.document(schemaFor(format, settings.strict))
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

func schemaFor(f MessageFormat, strict bool) elementRule {
	legacy := f.variant != 1
	credit := f.IsCreditTransfer()
	sepa := legacy || strict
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
	sum := role(leaf("CtrlSum", decimal(false)), declaredSum)
	group := role(node("GrpHdr", required(leaf("MsgId", id35)), required(leaf("CreDtTm", isoDateTime)),
		required(count), optional(sum), required(node("InitgPty", name, optional(organization(!credit))))), groupTotal)

	amount := leaf("InstdAmt", decimal(sepa))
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
	address := postalRules(f)
	party := func(tag string) elementRule { return node(tag, name, optional(address)) }
	svc := node("SvcLvl", required(leaf("Cd", oneOf("SEPA"))))
	localCode := oneOf("CORE", "B2B", "COR1")
	if !credit && sepa {
		localCode = oneOf("CORE", "B2B")
	}
	local := node("LclInstrm", required(leaf("Cd", localCode)))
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
	payment := role(node("PmtInf", required(leaf("PmtInfId", id35)),
		required(leaf("PmtMtd", oneOf("DD"))), optional(leaf("BtchBookg", xmlBoolean)),
		required(count), required(sum), required(paymentType)), paymentTotal)
	charge := required(leaf("ChrgBr", oneOf("SLEV")))

	if credit {
		payment.children[1] = required(leaf("PmtMtd", oneOf("TRF")))
		reqDate := leaf("ReqdExctnDt", isoDate)
		if f.wrappedExecutionDate() {
			reqDate = node("ReqdExctnDt", required(leaf("Dt", isoDate)))
		}
		txType := node("PmtTpInf", optional(svc))
		if !legacy {
			txType.children = append(txType.children, optional(local))
		}
		txType.children = append(txType.children, optional(category))
		purpose := node("Purp", required(leaf("Cd", textLength(4))))
		tx := role(node("CdtTrfTxInf", required(paymentID), optional(txType), required(node("Amt", required(amount))),
			optional(agent("CdtrAgt", legacy)), required(party("Cdtr")), required(account("CdtrAcct", false)),
			optional(purpose), optional(remittance)), transactionCount)
		payment.children = append(payment.children, required(reqDate), required(node("Dbtr", name, optional(organization(false)))),
			required(account("DbtrAcct", true)), required(agent("DbtrAgt", f.variant == 2)), charge, repeated(tx, 1, noMaximum))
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
			required(agent("DbtrAgt", f.variant == 2)), required(party("Dbtr")), required(account("DbtrAcct", false)),
			optional(node("UltmtDbtr", name)), optional(remittance)), transactionCount)
		payment.children = append(payment.children, required(leaf("ReqdColltnDt", isoDate)), required(party("Cdtr")),
			required(account("CdtrAcct", false)), required(agent("CdtrAgt", f.variant == 2)), charge, required(creditorScheme),
			repeated(tx, 1, noMaximum))
	}
	return node("Document", required(role(node(f.initiationTag(), required(group), repeated(payment, 1, noMaximum)), documentTotal)))
}

func postalRules(f MessageFormat) elementRule {
	var fields []childRule
	maxLines := 2
	if f.variant == 1 {
		maxLines = 7
		fields = append(fields, optional(leaf("StrtNm", textLength(70))), optional(leaf("BldgNb", textLength(16))))
		if f.allowsUETRAndFloor() {
			fields = append(fields, optional(leaf("Flr", textLength(70))))
		}
		fields = append(fields, optional(leaf("PstCd", textLength(16))), optional(leaf("TwnNm", textLength(35))))
	}
	fields = append(fields, optional(leaf("Ctry", func(s string) bool { return len(s) == 2 && allBytes(s, asciiUpper) })),
		repeated(leaf("AdrLine", textLength(70)), 0, maxLines))
	return node("PstlAdr", fields...)
}

type schemaValidator struct {
	decoder                *xml.Decoder
	namespace              string
	limits                 Limits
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
			// Namespace scopes are resolved by the decoder.
		case rule.name == "Document" && a.Name.Space == xsiNamespace && a.Name.Local == "schemaLocation":
			// This attribute is a hint. Validation never resolves the schema URL.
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
	case paymentTotal, documentTotal:
		headerPath := path
		if rule.total == documentTotal {
			headerPath += "/GrpHdr"
		}
		if totals.count != totals.actualCount {
			v.fail(headerPath+"/NbOfTxs", "arithmetic.count", "declared transaction count differs from actual count")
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

func isoDateTime(s string) bool {
	if len(s) < 19 || s[10] != 'T' || s[13] != ':' || s[16] != ':' || !isoDate(s[:10]) ||
		!allBytes(s[11:13], asciiDigit) || !allBytes(s[14:16], asciiDigit) || !allBytes(s[17:19], asciiDigit) ||
		number(s[11:13]) > 23 || number(s[14:16]) > 59 || number(s[17:19]) > 59 {
		return false
	}
	zone := s[19:]
	if strings.HasPrefix(zone, ".") {
		i := 1
		for i < len(zone) && asciiDigit(zone[i]) {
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

func decimal(sepa bool) fieldCheck {
	if sepa {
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
