package sepaxml

import (
	"errors"
	"fmt"
)

var (
	// ErrInvalidFormat indicates a malformed message format (PHP: MessageFormat).
	ErrInvalidFormat = errors.New("invalid message format")
	// ErrUnsupportedFormat indicates a format outside the supported catalogue.
	ErrUnsupportedFormat = errors.New("unsupported message format")
	// ErrInvalidArgument indicates an invalid field or operation (PHP: InvalidArgumentException).
	ErrInvalidArgument = errors.New("invalid argument")
	// ErrInvalidAmount indicates an out-of-range amount.
	ErrInvalidAmount = errors.New("invalid amount")
	// ErrInvalidConfiguration indicates an incomplete file (PHP: InvalidTransferFileConfiguration).
	ErrInvalidConfiguration = errors.New("invalid transfer file configuration")
	// ErrSchemaIncompatible indicates a model incompatible with its message format.
	ErrSchemaIncompatible = errors.New("schema incompatible")
	// ErrAlreadyFinalized indicates an attempted mutation after successful builder finalization.
	ErrAlreadyFinalized = errors.New("builder already finalized")
	// ErrLimitExceeded indicates a configured resource limit was exceeded.
	ErrLimitExceeded = errors.New("limit exceeded")
	// ErrInvalidEncoding indicates malformed UTF-8.
	ErrInvalidEncoding = errors.New("invalid UTF-8 encoding")
	// ErrInvalidXMLCharacter indicates a character forbidden by XML 1.0.
	ErrInvalidXMLCharacter = errors.New("invalid XML character")
)

// Error describes a field and rule violation without displaying payment data.
type Error struct {
	cause                error
	field, reason        string
	payment, transaction int
}

func problem(cause error, field, reason string) *Error {
	return &Error{cause: cause, field: field, reason: reason, payment: -1, transaction: -1}
}

func (e *Error) at(payment, transaction int) *Error {
	copy := *e
	copy.payment, copy.transaction = payment, transaction
	return &copy
}

// Unwrap returns the sentinel category.
func (e *Error) Unwrap() error { return e.cause }

// Field returns the static name of the affected field.
func (e *Error) Field() string { return e.field }

// PaymentIndex returns the zero-based payment index or -1.
func (e *Error) PaymentIndex() int { return e.payment }

// TransactionIndex returns the zero-based transaction index or -1.
func (e *Error) TransactionIndex() int { return e.transaction }

// Reason returns the rule that was violated.
func (e *Error) Reason() string { return e.reason }

// Error describes the failed rule and location.
func (e *Error) Error() string {
	if e.cause == nil {
		return "SEPA XML error"
	}
	message := e.cause.Error()
	if e.payment >= 0 {
		message += fmt.Sprintf(" (payment %d", e.payment)
		if e.transaction >= 0 {
			message += fmt.Sprintf(", transaction %d", e.transaction)
		}
		message += ")"
	}
	if e.field != "" {
		message += ": " + e.field
	}
	if e.reason != "" {
		message += ": " + e.reason
	}
	return message
}

// ValidationError describes a schema rule violation at a static XML path.
type ValidationError struct {
	path, rule, message string
}

// Path returns the XML path of the violation.
func (e ValidationError) Path() string { return e.path }

// Rule returns the violated rule identifier.
func (e ValidationError) Rule() string { return e.rule }

// Message returns a description of the rule violation.
func (e ValidationError) Message() string { return e.message }

// Error returns the path and rule description.
func (e ValidationError) Error() string { return e.path + ": " + e.message }

// ValidationResult describes the verdict of built-in schema validation.
type ValidationResult struct {
	// Valid reports whether the XML passed validation.
	Valid bool
	// Errors lists detected violations without including field values.
	Errors []ValidationError
}
