package sepaxml

import "time"

type settings struct {
	format                                         MessageFormat
	schemaLocation, omitGroupSum, omitMissingAgent bool
	sanitizer                                      Sanitizer
	limits                                         Limits
	clock                                          func() time.Time
}

// Option configures a file or builder at construction.
type Option func(*settings)

// WithFormat selects the ISO 20022 message format (PHP: MessageFormat).
func WithFormat(format MessageFormat) Option {
	return func(s *settings) { s.format = format }
}

// WithSchemaLocation controls the xsi:schemaLocation attribute.
func WithSchemaLocation(include bool) Option {
	return func(s *settings) { s.schemaLocation = include }
}

// WithOmitGroupHeaderControlSum controls suppression of the group control sum.
func WithOmitGroupHeaderControlSum(omit bool) Option {
	return func(s *settings) { s.omitGroupSum = omit }
}

// WithOmitAgentIfBICMissing opts into the bank profile that omits agents with absent BICs.
func WithOmitAgentIfBICMissing(omit bool) Option {
	return func(s *settings) { s.omitMissingAgent = omit }
}

// WithSanitizer selects a text sanitizer (PHP: StringHelper sanitization).
func WithSanitizer(sanitizer Sanitizer) Option {
	return func(s *settings) { s.sanitizer = sanitizer }
}

// WithLimits applies resource limits to a file or builder.
func WithLimits(limits Limits) Option {
	return func(s *settings) { s.limits = limits }
}

// WithClock supplies a clock for defaults. A nil clock restores time.Now.
func WithClock(clock func() time.Time) Option {
	return func(s *settings) { s.clock = clock }
}

func configure(format MessageFormat, opts []Option) settings {
	s := settings{format: format, schemaLocation: true, clock: time.Now}
	for _, option := range opts {
		if option != nil {
			option(&s)
		}
	}
	if s.clock == nil {
		s.clock = time.Now
	}
	return s
}

// String returns a pointer to v, for example String("") for an explicitly empty field.
func String(v string) *string { return &v }

// Bool returns a pointer to v, for example Bool(false) to emit false batch booking.
func Bool(v bool) *bool { return &v }
