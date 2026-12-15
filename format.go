package sepaxml

import "strings"

// MessageFormat holds the spelling and numeric components of an ISO message name (PHP: MessageFormat).
type MessageFormat struct {
	name                      string
	subtype, variant, version int
}

func asciiDigit(b byte) bool  { return b >= '0' && b <= '9' }
func asciiUpper(b byte) bool  { return b >= 'A' && b <= 'Z' }
func asciiLetter(b byte) bool { return asciiUpper(b) || b >= 'a' && b <= 'z' }

func allBytes(s string, predicate func(byte) bool) bool {
	for i := 0; i < len(s); i++ {
		if !predicate(s[i]) {
			return false
		}
	}
	return true
}

func number(s string) int {
	value := 0
	for i := 0; i < len(s); i++ {
		value = value*10 + int(s[i]-'0')
	}
	return value
}

// ParseMessageFormat parses identifiers such as "pain.001.001.09" (PHP: MessageFormat).
// Well-formed names outside the supported catalogue can be inspected.
func ParseMessageFormat(name string) (MessageFormat, error) {
	if len(name) != 15 || name[4] != '.' || name[8] != '.' || name[12] != '.' ||
		!allBytes(name[:4], asciiLetter) || !allBytes(name[5:8], asciiDigit) ||
		!allBytes(name[9:12], asciiDigit) || !allBytes(name[13:15], asciiDigit) {
		return MessageFormat{}, problem(ErrInvalidFormat, "MessageFormat", "must use aaaa.ddd.ddd.dd")
	}
	return MessageFormat{name, number(name[5:8]), number(name[9:12]), number(name[13:15])}, nil
}

// MessageName returns the original spelling (PHP: MessageFormat::getMessageName).
func (f MessageFormat) MessageName() string { return f.name }

// CanonicalName returns the lowercase XML schema name.
func (f MessageFormat) CanonicalName() string { return strings.ToLower(f.name) }

// Type returns the original four-letter type.
func (f MessageFormat) Type() string {
	if f.name == "" {
		return ""
	}
	return f.name[:4]
}

// SubType returns the three-digit subtype as an integer.
func (f MessageFormat) SubType() int { return f.subtype }

// Variant returns the three-digit variant as an integer.
func (f MessageFormat) Variant() int { return f.variant }

// Version returns the two-digit version as an integer.
func (f MessageFormat) Version() int { return f.version }

// IsCreditTransfer reports whether f is a pain.001 message.
func (f MessageFormat) IsCreditTransfer() bool {
	return f.subtype == 1 && strings.EqualFold(f.Type(), "pain")
}

// IsDirectDebit reports whether f is a pain.008 message.
func (f MessageFormat) IsDirectDebit() bool {
	return f.subtype == 8 && strings.EqualFold(f.Type(), "pain")
}

// IsSupported reports whether f is in the rendering and validation catalogue.
func (f MessageFormat) IsSupported() bool {
	switch {
	case f.IsCreditTransfer():
		if f.variant == 1 {
			return f.version >= 3 && f.version <= 10 || f.version == 12
		}
		return (f.variant == 2 || f.variant == 3) && f.version == 3
	case f.IsDirectDebit():
		if f.variant == 1 {
			return f.version >= 2 && f.version <= 11
		}
		return (f.variant == 2 || f.variant == 3) && f.version == 2
	default:
		return false
	}
}

// String returns the spelling supplied to ParseMessageFormat.
func (f MessageFormat) String() string { return f.name }

func (f MessageFormat) namespace() string {
	return "urn:iso:std:iso:20022:tech:xsd:" + f.CanonicalName()
}
func (f MessageFormat) bankCodeTag() string {
	if f.variant == 1 && (f.IsCreditTransfer() && f.version >= 4 || f.IsDirectDebit() && f.version >= 3) {
		return "BICFI"
	}
	return "BIC"
}
func (f MessageFormat) wrappedExecutionDate() bool {
	return f.IsCreditTransfer() && f.variant == 1 && f.version >= 8
}
func (f MessageFormat) allowsUETRAndFloor() bool {
	return f.variant == 1 && (f.IsCreditTransfer() && f.version >= 9 || f.IsDirectDebit() && f.version >= 8)
}
func (f MessageFormat) initiationTag() string {
	if f.IsCreditTransfer() {
		return "CstmrCdtTrfInitn"
	}
	return "CstmrDrctDbtInitn"
}

// Pain00100103 returns the pain.001.001.03 message format (PHP: MessageFormat).
func Pain00100103() MessageFormat { return MessageFormat{"pain.001.001.03", 1, 1, 3} }

// Pain00100104 returns the pain.001.001.04 message format (PHP: MessageFormat).
func Pain00100104() MessageFormat { return MessageFormat{"pain.001.001.04", 1, 1, 4} }

// Pain00100105 returns the pain.001.001.05 message format (PHP: MessageFormat).
func Pain00100105() MessageFormat { return MessageFormat{"pain.001.001.05", 1, 1, 5} }

// Pain00100106 returns the pain.001.001.06 message format (PHP: MessageFormat).
func Pain00100106() MessageFormat { return MessageFormat{"pain.001.001.06", 1, 1, 6} }

// Pain00100107 returns the pain.001.001.07 message format (PHP: MessageFormat).
func Pain00100107() MessageFormat { return MessageFormat{"pain.001.001.07", 1, 1, 7} }

// Pain00100108 returns the pain.001.001.08 message format (PHP: MessageFormat).
func Pain00100108() MessageFormat { return MessageFormat{"pain.001.001.08", 1, 1, 8} }

// Pain00100109 returns the pain.001.001.09 message format (PHP: MessageFormat).
func Pain00100109() MessageFormat { return MessageFormat{"pain.001.001.09", 1, 1, 9} }

// Pain00100110 returns the pain.001.001.10 message format (PHP: MessageFormat).
func Pain00100110() MessageFormat { return MessageFormat{"pain.001.001.10", 1, 1, 10} }

// Pain00100112 returns the pain.001.001.12 message format (PHP: MessageFormat).
func Pain00100112() MessageFormat { return MessageFormat{"pain.001.001.12", 1, 1, 12} }

// Pain00100203 returns the pain.001.002.03 message format (PHP: MessageFormat).
func Pain00100203() MessageFormat { return MessageFormat{"pain.001.002.03", 1, 2, 3} }

// Pain00100303 returns the pain.001.003.03 message format (PHP: MessageFormat).
func Pain00100303() MessageFormat { return MessageFormat{"pain.001.003.03", 1, 3, 3} }

// DefaultCreditTransferFormat returns pain.001.001.09.
func DefaultCreditTransferFormat() MessageFormat { return Pain00100109() }

// SupportedCreditTransferFormats returns the supported formats in canonical order.
func SupportedCreditTransferFormats() []MessageFormat {
	return []MessageFormat{Pain00100103(), Pain00100104(), Pain00100105(), Pain00100106(), Pain00100107(), Pain00100108(), Pain00100109(), Pain00100110(), Pain00100112(), Pain00100203(), Pain00100303()}
}

// Pain00800102 returns the pain.008.001.02 message format (PHP: MessageFormat).
func Pain00800102() MessageFormat { return MessageFormat{"pain.008.001.02", 8, 1, 2} }

// Pain00800103 returns the pain.008.001.03 message format (PHP: MessageFormat).
func Pain00800103() MessageFormat { return MessageFormat{"pain.008.001.03", 8, 1, 3} }

// Pain00800104 returns the pain.008.001.04 message format (PHP: MessageFormat).
func Pain00800104() MessageFormat { return MessageFormat{"pain.008.001.04", 8, 1, 4} }

// Pain00800105 returns the pain.008.001.05 message format (PHP: MessageFormat).
func Pain00800105() MessageFormat { return MessageFormat{"pain.008.001.05", 8, 1, 5} }

// Pain00800106 returns the pain.008.001.06 message format (PHP: MessageFormat).
func Pain00800106() MessageFormat { return MessageFormat{"pain.008.001.06", 8, 1, 6} }

// Pain00800107 returns the pain.008.001.07 message format (PHP: MessageFormat).
func Pain00800107() MessageFormat { return MessageFormat{"pain.008.001.07", 8, 1, 7} }

// Pain00800108 returns the pain.008.001.08 message format (PHP: MessageFormat).
func Pain00800108() MessageFormat { return MessageFormat{"pain.008.001.08", 8, 1, 8} }

// Pain00800109 returns the pain.008.001.09 message format (PHP: MessageFormat).
func Pain00800109() MessageFormat { return MessageFormat{"pain.008.001.09", 8, 1, 9} }

// Pain00800110 returns the pain.008.001.10 message format (PHP: MessageFormat).
func Pain00800110() MessageFormat { return MessageFormat{"pain.008.001.10", 8, 1, 10} }

// Pain00800111 returns the pain.008.001.11 message format (PHP: MessageFormat).
func Pain00800111() MessageFormat { return MessageFormat{"pain.008.001.11", 8, 1, 11} }

// Pain00800202 returns the pain.008.002.02 message format (PHP: MessageFormat).
func Pain00800202() MessageFormat { return MessageFormat{"pain.008.002.02", 8, 2, 2} }

// Pain00800302 returns the pain.008.003.02 message format (PHP: MessageFormat).
func Pain00800302() MessageFormat { return MessageFormat{"pain.008.003.02", 8, 3, 2} }

// DefaultDirectDebitFormat returns pain.008.001.09.
func DefaultDirectDebitFormat() MessageFormat { return Pain00800109() }

// SupportedDirectDebitFormats returns the supported formats in canonical order.
func SupportedDirectDebitFormats() []MessageFormat {
	return []MessageFormat{Pain00800102(), Pain00800103(), Pain00800104(), Pain00800105(), Pain00800106(), Pain00800107(), Pain00800108(), Pain00800109(), Pain00800110(), Pain00800111(), Pain00800202(), Pain00800302()}
}

// SupportedFormats returns all supported formats in canonical order.
func SupportedFormats() []MessageFormat {
	return append(SupportedCreditTransferFormats(), SupportedDirectDebitFormats()...)
}
