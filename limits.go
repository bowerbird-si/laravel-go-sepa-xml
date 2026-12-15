package sepaxml

// Limits bounds document size. Zero fields use the corresponding default.
type Limits struct {
	// MaxPaymentBlocks limits the number of payment blocks in a document.
	MaxPaymentBlocks int
	// MaxTransactions limits the total transaction count in a document.
	MaxTransactions int
	// MaxXMLBytes limits the serialized document size in bytes.
	MaxXMLBytes int
	// MaxStringBytes limits each input and sanitized field in bytes.
	MaxStringBytes int
}

// DefaultLimits returns limits of 10,000 payments, 100,000 transactions, 64 MiB of XML and 4 KiB per field.
func DefaultLimits() Limits {
	return Limits{10_000, 100_000, 64 * 1024 * 1024, 4096}
}

func (l Limits) resolve() (Limits, *Error) {
	d := DefaultLimits()
	for _, entry := range []struct {
		value, fallback *int
		name            string
	}{
		{&l.MaxPaymentBlocks, &d.MaxPaymentBlocks, "MaxPaymentBlocks"},
		{&l.MaxTransactions, &d.MaxTransactions, "MaxTransactions"},
		{&l.MaxXMLBytes, &d.MaxXMLBytes, "MaxXMLBytes"},
		{&l.MaxStringBytes, &d.MaxStringBytes, "MaxStringBytes"},
	} {
		if *entry.value < 0 {
			return Limits{}, problem(ErrInvalidArgument, entry.name, "limit cannot be negative")
		}
		if *entry.value == 0 {
			*entry.value = *entry.fallback
		}
	}
	return l, nil
}
