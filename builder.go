package sepaxml

import "sync"

// CreditTransferBuilder manages named SCT batches (PHP: credit transfer facade).
// Use NewCreditTransferBuilder to configure it. A builder must not be copied after first use.
type CreditTransferBuilder struct {
	state builder[CreditTransferTransaction]
}

// NewCreditTransferBuilder starts a named-batch credit transfer document (PHP: TransferFileFacadeFactory::createCustomerCredit).
func NewCreditTransferBuilder(header GroupHeader, opts ...Option) *CreditTransferBuilder {
	return &CreditTransferBuilder{state: newBuilder[CreditTransferTransaction](header, DefaultCreditTransferFormat(), opts)}
}

// AddPayment appends a named payment (PHP: addPaymentInfo). For example, use "payroll" to identify a batch.
func (b *CreditTransferBuilder) AddPayment(name string, p CreditTransferPayment) error {
	return b.state.add(name, creditPayment(p))
}

// ReplacePayment replaces the payment under name while preserving its position.
func (b *CreditTransferBuilder) ReplacePayment(name string, p CreditTransferPayment) error {
	return b.state.replace(name, creditPayment(p))
}

// AddTransaction appends a credit transfer to a named payment (PHP: addTransfer).
func (b *CreditTransferBuilder) AddTransaction(name string, t CreditTransferTransaction) error {
	return b.state.addTransaction(name, t)
}

// Payment returns an independent snapshot of a named payment and reports whether it exists (PHP: getPaymentInfo).
func (b *CreditTransferBuilder) Payment(name string) (CreditTransferPayment, bool) {
	p, ok := b.state.lookup(name)
	return CreditTransferPayment{
		PaymentInfo: p.PaymentInfo, Currency: p.currency, LocalInstrumentProprietary: p.localInstrumentProprietary,
		CategoryPurposeCode: p.categoryPurposeCode, OriginPartyID: p.originPartyID, OriginPartyScheme: p.originPartyScheme,
		Transactions: p.transactions,
	}, ok
}

// Format returns the selected message format.
func (b *CreditTransferBuilder) Format() MessageFormat { return b.state.doc.settings.format }

// RenderXML validates, builds, and caches the credit transfer XML (PHP: asXML).
// Failed renders leave the builder open so the caller can fix the batch and retry without duplicating payments.
func (b *CreditTransferBuilder) RenderXML() (string, error) { return b.state.render() }

// Validate checks renderability and schema rules without finalizing the builder.
func (b *CreditTransferBuilder) Validate() error { return b.state.validate() }

// ValidateSchema checks the document and finalizes an open builder only on a valid result (PHP: validate).
func (b *CreditTransferBuilder) ValidateSchema(opts ...ValidationOption) (ValidationResult, error) {
	return b.state.validateSchema(opts)
}

// DirectDebitBuilder manages named SDD batches (PHP: direct debit facade).
// Use NewDirectDebitBuilder to configure it. A builder must not be copied after first use.
type DirectDebitBuilder struct {
	state builder[DirectDebitTransaction]
}

// NewDirectDebitBuilder starts a named-batch direct debit document (PHP: TransferFileFacadeFactory::createCustomerDirectDebit).
func NewDirectDebitBuilder(header GroupHeader, opts ...Option) *DirectDebitBuilder {
	return &DirectDebitBuilder{state: newBuilder[DirectDebitTransaction](header, DefaultDirectDebitFormat(), opts)}
}

// AddPayment appends a named payment (PHP: addPaymentInfo). For example, use "subscriptions" to identify a batch.
func (b *DirectDebitBuilder) AddPayment(name string, p DirectDebitPayment) error {
	return b.state.add(name, debitPayment(p))
}

// ReplacePayment replaces the payment under name while preserving its position.
func (b *DirectDebitBuilder) ReplacePayment(name string, p DirectDebitPayment) error {
	return b.state.replace(name, debitPayment(p))
}

// AddTransaction appends a direct debit to a named payment (PHP: addTransfer).
func (b *DirectDebitBuilder) AddTransaction(name string, t DirectDebitTransaction) error {
	return b.state.addTransaction(name, t)
}

// Payment returns an independent snapshot of a named payment and reports whether it exists (PHP: getPaymentInfo).
func (b *DirectDebitBuilder) Payment(name string) (DirectDebitPayment, bool) {
	p, ok := b.state.lookup(name)
	return DirectDebitPayment{
		PaymentInfo: p.PaymentInfo, SequenceType: p.sequenceType, CreditorID: p.creditorID,
		CreditorAddress: p.creditorAddress, Transactions: p.transactions,
	}, ok
}

// Format returns the selected message format.
func (b *DirectDebitBuilder) Format() MessageFormat { return b.state.doc.settings.format }

// RenderXML validates, builds, and caches the direct debit XML (PHP: asXML).
// Failed renders leave the builder open so the caller can fix the batch and retry without duplicating payments.
func (b *DirectDebitBuilder) RenderXML() (string, error) { return b.state.render() }

// Validate checks renderability and schema rules without finalizing the builder.
func (b *DirectDebitBuilder) Validate() error { return b.state.validate() }

// ValidateSchema checks the document and finalizes an open builder only on a valid result (PHP: validate).
func (b *DirectDebitBuilder) ValidateSchema(opts ...ValidationOption) (ValidationResult, error) {
	return b.state.validateSchema(opts)
}

type builder[T transactionModel[T]] struct {
	mu        sync.Mutex
	doc       document[T]
	names     map[string]int
	cachedXML string
}

func newBuilder[T transactionModel[T]](header GroupHeader, format MessageFormat, opts []Option) builder[T] {
	return builder[T]{doc: document[T]{header: header, settings: configure(format, opts)}, names: make(map[string]int)}
}

func (b *builder[T]) mutationLimits(name string) (Limits, *Error) {
	if b.cachedXML != "" {
		return Limits{}, problem(ErrAlreadyFinalized, "Builder", "document is frozen")
	}
	limits, err := b.doc.settings.limits.resolve()
	if err != nil {
		return Limits{}, err
	}
	if name == "" {
		return Limits{}, problem(ErrInvalidArgument, "PaymentName", "payment name is required")
	}
	return limits, checkString(name, "PaymentName", limits.MaxStringBytes)
}

func (b *builder[T]) add(name string, p payment[T]) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, err := b.mutationLimits(name); err != nil {
		return err
	}
	if _, found := b.names[name]; found {
		return problem(ErrInvalidArgument, "PaymentName", "payment name is already in use")
	}
	index := len(b.doc.payments)
	if err := b.doc.add(p); err != nil {
		return err
	}
	if b.names == nil {
		b.names = make(map[string]int)
	}
	b.names[name] = index
	return nil
}

func (b *builder[T]) replace(name string, p payment[T]) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	limits, err := b.mutationLimits(name)
	if err != nil {
		return err
	}
	index, found := b.names[name]
	if !found {
		return problem(ErrInvalidArgument, "PaymentName", "payment name is unknown")
	}
	remaining := b.doc.transactions - len(b.doc.payments[index].transactions)
	if len(p.transactions) > limits.MaxTransactions-remaining {
		return problem(ErrLimitExceeded, "Transactions", "document exceeds the transaction limit").at(index, -1)
	}
	if err := p.preflight(limits.MaxStringBytes); err != nil {
		return err.at(index, err.transaction)
	}
	b.doc.payments[index] = p.snapshot()
	b.doc.transactions = remaining + len(p.transactions)
	return nil
}

func (b *builder[T]) addTransaction(name string, tx T) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	limits, err := b.mutationLimits(name)
	if err != nil {
		return err
	}
	index, found := b.names[name]
	if !found {
		return problem(ErrInvalidArgument, "PaymentName", "payment name is unknown")
	}
	p := &b.doc.payments[index]
	if b.doc.transactions >= limits.MaxTransactions {
		return problem(ErrLimitExceeded, "Transactions", "document exceeds the transaction limit").at(index, len(p.transactions))
	}
	if err := tx.preflight(limits.MaxStringBytes); err != nil {
		return err.at(index, len(p.transactions))
	}
	p.transactions = append(p.transactions, tx.snapshot())
	b.doc.transactions++
	return nil
}

func (b *builder[T]) lookup(name string) (payment[T], bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	index, found := b.names[name]
	if !found {
		return payment[T]{}, false
	}
	return b.doc.payments[index].snapshot(), true
}

func (b *builder[T]) renderChecked() (string, error) {
	data, err := b.doc.render(true)
	if err != nil {
		return "", err
	}
	verdict, err := validateXMLWithSettings(data, b.doc.settings.format, validationSettings{
		paymentPolicy:      true,
		limits:             b.doc.settings.limits,
		allowOmittedAgents: b.doc.settings.omitMissingAgent,
		allowCustomDueDate: b.doc.hasCustomDueDateFormat(),
	})
	if err != nil {
		return "", err
	}
	if !verdict.Valid {
		first := verdict.Errors[0]
		return "", problem(ErrSchemaIncompatible, first.Path(), first.Message())
	}
	return data, nil
}

func (b *builder[T]) render() (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cachedXML != "" {
		return b.cachedXML, nil
	}
	data, err := b.renderChecked()
	if err == nil {
		b.cachedXML = data
	}
	return data, err
}

func (b *builder[T]) validate() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cachedXML != "" {
		return nil
	}
	_, err := b.renderChecked()
	return err
}

func (b *builder[T]) validateSchema(opts []ValidationOption) (ValidationResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	data := b.cachedXML
	if data == "" {
		var err error
		data, err = b.doc.render(true)
		if err != nil {
			return ValidationResult{}, err
		}
	}
	result, err := ValidateXML(data, b.doc.settings.format, validationOptions(b.doc.settings.limits, opts)...)
	if err == nil && result.Valid {
		b.cachedXML = data
	}
	return result, err
}
