package sepaxml

import "strings"

func parseCode[T ~string](s, field string, allowed ...T) (T, error) {
	// ISO names consist of ASCII letters and digits only.
	if allBytes(s, func(b byte) bool { return asciiLetter(b) || asciiDigit(b) }) {
		code := T(strings.ToUpper(s))
		for _, candidate := range allowed {
			if code == candidate {
				return code, nil
			}
		}
	}
	return "", problem(ErrInvalidArgument, field, "must be a supported code")
}

// PaymentMethod selects the payment method (PHP: PmtMtd model field).
type PaymentMethod string

const (
	// TRF represents credit transfers.
	TRF PaymentMethod = "TRF"
	// DD represents direct debits.
	DD PaymentMethod = "DD"
)

// ParsePaymentMethod normalizes a code such as "trf".
func ParsePaymentMethod(s string) (PaymentMethod, error) {
	return parseCode(s, "PmtMtd", TRF, DD)
}

// InstructionPriority sets the instruction priority (PHP: InstrPrty model field).
type InstructionPriority string

const (
	// NORM represents normal priority.
	NORM InstructionPriority = "NORM"
	// HIGH represents high priority.
	HIGH InstructionPriority = "HIGH"
)

// ParseInstructionPriority normalizes a code such as "norm".
func ParseInstructionPriority(s string) (InstructionPriority, error) {
	return parseCode(s, "InstrPrty", NORM, HIGH)
}

// LocalInstrumentCode identifies a local payment instrument (PHP: LclInstrm model field).
type LocalInstrumentCode string

const (
	// CORE represents the Core scheme.
	CORE LocalInstrumentCode = "CORE"
	// B2B represents the business-to-business scheme.
	B2B LocalInstrumentCode = "B2B"
	// COR1 represents the COR1 instrument.
	COR1 LocalInstrumentCode = "COR1"
)

// ParseLocalInstrumentCode normalizes a code such as "core".
func ParseLocalInstrumentCode(s string) (LocalInstrumentCode, error) {
	return parseCode(s, "LclInstrm", CORE, B2B, COR1)
}

// ServiceLevelCode identifies a service level (PHP: SvcLvl model field).
type ServiceLevelCode string

const (
	// SEPA represents the SEPA service level.
	SEPA ServiceLevelCode = "SEPA"
)

// ParseServiceLevelCode normalizes a code such as "sepa".
func ParseServiceLevelCode(s string) (ServiceLevelCode, error) {
	return parseCode(s, "SvcLvl", SEPA)
}

// SequenceType describes a collection sequence (PHP: SeqTp model field).
type SequenceType string

const (
	// FRST represents the first collection in a recurring series.
	FRST SequenceType = "FRST"
	// RCUR represents a recurring collection.
	RCUR SequenceType = "RCUR"
	// OOFF represents a one-off collection.
	OOFF SequenceType = "OOFF"
	// FNAL represents the final collection in a recurring series.
	FNAL SequenceType = "FNAL"
)

// ParseSequenceType normalizes a code such as "frst".
func ParseSequenceType(s string) (SequenceType, error) {
	return parseCode(s, "SeqTp", FRST, RCUR, OOFF, FNAL)
}
