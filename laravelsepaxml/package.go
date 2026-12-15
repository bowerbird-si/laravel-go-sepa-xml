// Package laravelsepaxml integrates SEPA XML payment file generation with Laravel for Go.
package laravelsepaxml

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	sepaxml "github.com/bowerbird-si/laravel-go-sepa-xml"
	laravel "go.laravel.com"
	"go.laravel.com/web"
)

// Config defines application-wide defaults for SEPA XML generation in Laravel for Go.
type Config struct {
	// CreditTransferFormat overrides the default pain.001 format (defaults to pain.001.001.09).
	CreditTransferFormat sepaxml.MessageFormat
	// DirectDebitFormat overrides the default pain.008 format (defaults to pain.008.001.09).
	DirectDebitFormat sepaxml.MessageFormat
	// OmitSchemaLocation omits xsi:schemaLocation on the root Document element.
	OmitSchemaLocation bool
	// OmitGroupHeaderControlSum suppresses GrpHdr/CtrlSum for bank profiles such as German DK.
	OmitGroupHeaderControlSum bool
	// OmitAgentIfBICMissing omits DbtrAgt/CdtrAgt when BIC is nil.
	OmitAgentIfBICMissing bool
	// Sanitizer configures text sanitisation (zero value uses sepaxml.DefaultSanitizer).
	Sanitizer sepaxml.Sanitizer
	// Limits overrides resource caps (zero fields use sepaxml.DefaultLimits).
	Limits sepaxml.Limits
	// Clock supplies the clock for default timestamps and due dates (nil uses time.Now).
	Clock func() time.Time
	// InitiatingPartyName sets the default GrpHdr/InitgPty/Nm when omitted on a header.
	InitiatingPartyName string
	// InitiatingPartyID sets the default GrpHdr/InitgPty/Id/OrgId/Othr/Id when omitted.
	InitiatingPartyID string
	// InitiatingPartyScheme sets the default credit transfer organization scheme code when omitted.
	InitiatingPartyScheme string
	// Issuer sets the default organization identifier issuer when omitted.
	Issuer string
}

// Package installs the SEPA XML service into a Laravel for Go application.
// Its zero value uses sepaxml defaults (pain.001.001.09, pain.008.001.09, DefaultLimits).
type Package struct {
	config Config
}

// New returns a Laravel package configured with cfg.
func New(cfg Config) Package {
	return Package{config: cfg}
}

// Register validates the configuration and registers *Service with the Laravel application.
func (p Package) Register(app *laravel.Registrar) error {
	if app == nil {
		return errors.New("laravelsepaxml: registrar is nil")
	}
	cfg, err := normalizeConfig(p.config)
	if err != nil {
		return err
	}
	app.Services(&Service{config: cfg})
	return nil
}

func normalizeConfig(cfg Config) (Config, error) {
	if cfg.CreditTransferFormat == (sepaxml.MessageFormat{}) {
		cfg.CreditTransferFormat = sepaxml.DefaultCreditTransferFormat()
	} else if !cfg.CreditTransferFormat.IsSupported() || !cfg.CreditTransferFormat.IsCreditTransfer() {
		return Config{}, sepaxml.ErrUnsupportedFormat
	}
	if cfg.DirectDebitFormat == (sepaxml.MessageFormat{}) {
		cfg.DirectDebitFormat = sepaxml.DefaultDirectDebitFormat()
	} else if !cfg.DirectDebitFormat.IsSupported() || !cfg.DirectDebitFormat.IsDirectDebit() {
		return Config{}, sepaxml.ErrUnsupportedFormat
	}
	if cfg.Limits.MaxPaymentBlocks < 0 || cfg.Limits.MaxTransactions < 0 ||
		cfg.Limits.MaxXMLBytes < 0 || cfg.Limits.MaxStringBytes < 0 {
		return Config{}, sepaxml.ErrInvalidArgument
	}
	maxStr := cfg.Limits.MaxStringBytes
	if maxStr == 0 {
		maxStr = sepaxml.DefaultLimits().MaxStringBytes
	}
	for _, s := range []string{cfg.InitiatingPartyName, cfg.InitiatingPartyID, cfg.InitiatingPartyScheme, cfg.Issuer} {
		if len(s) > maxStr {
			return Config{}, sepaxml.ErrLimitExceeded
		}
		if !utf8.ValidString(s) {
			return Config{}, sepaxml.ErrInvalidEncoding
		}
	}
	for _, s := range []string{cfg.InitiatingPartyID, cfg.Issuer} {
		for _, r := range s {
			if !isXMLRune(r) {
				return Config{}, sepaxml.ErrInvalidXMLCharacter
			}
		}
	}
	return cfg, nil
}

func isXMLRune(r rune) bool {
	return r == '\t' || r == '\n' || r == '\r' || (r >= 0x20 && r <= 0xd7ff) ||
		(r >= 0xe000 && r <= 0xfffd) || (r >= 0x10000 && r <= 0x10ffff)
}

// Service creates pre-configured SEPA XML builders and files using the application's Config.
type Service struct {
	config Config
}

// From resolves the application's SEPA XML service from a Laravel request or app context.
func From(ctx context.Context) *Service {
	return laravel.ServicesOf[*Service](ctx)
}

// Config returns a copy of the service's effective configuration.
func (s *Service) Config() Config {
	return s.config
}

// CreditTransfer creates a CreditTransferBuilder with messageID and the configured initiating party defaults.
func (s *Service) CreditTransfer(messageID string, opts ...sepaxml.Option) *sepaxml.CreditTransferBuilder {
	return s.CreditTransferWithHeader(sepaxml.GroupHeader{MessageID: messageID}, opts...)
}

// CreditTransferWithHeader creates a CreditTransferBuilder, filling blank header fields from Config.
func (s *Service) CreditTransferWithHeader(header sepaxml.GroupHeader, opts ...sepaxml.Option) *sepaxml.CreditTransferBuilder {
	return sepaxml.NewCreditTransferBuilder(s.applyHeaderDefaults(header), s.options(s.config.CreditTransferFormat, opts)...)
}

// DirectDebit creates a DirectDebitBuilder with messageID and the configured initiating party defaults.
func (s *Service) DirectDebit(messageID string, opts ...sepaxml.Option) *sepaxml.DirectDebitBuilder {
	return s.DirectDebitWithHeader(sepaxml.GroupHeader{MessageID: messageID}, opts...)
}

// DirectDebitWithHeader creates a DirectDebitBuilder, filling blank header fields from Config.
func (s *Service) DirectDebitWithHeader(header sepaxml.GroupHeader, opts ...sepaxml.Option) *sepaxml.DirectDebitBuilder {
	return sepaxml.NewDirectDebitBuilder(s.applyHeaderDefaults(header), s.options(s.config.DirectDebitFormat, opts)...)
}

// CreditTransferFile creates a direct CreditTransferFile using configured defaults.
func (s *Service) CreditTransferFile(header sepaxml.GroupHeader, opts ...sepaxml.Option) *sepaxml.CreditTransferFile {
	return sepaxml.NewCreditTransferFile(s.applyHeaderDefaults(header), s.options(s.config.CreditTransferFormat, opts)...)
}

// DirectDebitFile creates a direct DirectDebitFile using configured defaults.
func (s *Service) DirectDebitFile(header sepaxml.GroupHeader, opts ...sepaxml.Option) *sepaxml.DirectDebitFile {
	return sepaxml.NewDirectDebitFile(s.applyHeaderDefaults(header), s.options(s.config.DirectDebitFormat, opts)...)
}

func (s *Service) applyHeaderDefaults(h sepaxml.GroupHeader) sepaxml.GroupHeader {
	if h.InitiatingPartyName == "" {
		h.InitiatingPartyName = s.config.InitiatingPartyName
	}
	if h.InitiatingPartyID == "" {
		h.InitiatingPartyID = s.config.InitiatingPartyID
	}
	if h.InitiatingPartyScheme == "" {
		h.InitiatingPartyScheme = s.config.InitiatingPartyScheme
	}
	if h.Issuer == "" {
		h.Issuer = s.config.Issuer
	}
	return h
}

func (s *Service) options(format sepaxml.MessageFormat, extra []sepaxml.Option) []sepaxml.Option {
	base := []sepaxml.Option{
		sepaxml.WithFormat(format),
		sepaxml.WithSchemaLocation(!s.config.OmitSchemaLocation),
		sepaxml.WithOmitGroupHeaderControlSum(s.config.OmitGroupHeaderControlSum),
		sepaxml.WithOmitAgentIfBICMissing(s.config.OmitAgentIfBICMissing),
		sepaxml.WithSanitizer(s.config.Sanitizer),
		sepaxml.WithLimits(s.config.Limits),
		sepaxml.WithClock(s.config.Clock),
	}
	return append(base, extra...)
}

// DownloadResponse builds an HTTP 200 XML download response for a rendered SEPA XML document.
// It rejects unsafe filenames (control characters, quotes, path separators, or traversal segments)
// and sets nosniff and private no-store cache headers appropriate for payment files.
func DownloadResponse(filename, xmlBody string) (*web.Response, error) {
	if !validDownloadFilename(filename) {
		return nil, sepaxml.ErrInvalidArgument
	}
	if xmlBody == "" {
		return nil, sepaxml.ErrInvalidArgument
	}
	if !utf8.ValidString(xmlBody) {
		return nil, sepaxml.ErrInvalidEncoding
	}
	header := make(http.Header)
	header.Set("Content-Type", "application/xml; charset=utf-8")
	header.Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Cache-Control", "private, no-store")
	return &web.Response{
		Status: http.StatusOK,
		Header: header,
		Body:   []byte(xmlBody),
	}, nil
}

func validDownloadFilename(name string) bool {
	if name == "" || len(name) > 255 || name == "." || name == ".." || strings.Contains(name, "..") {
		return false
	}
	for i := 0; i < len(name); i++ {
		b := name[i]
		// Restrict strictly to safe ASCII filename bytes (no control chars, quotes, path separators, or semicolons).
		if b <= 0x20 || b >= 0x7f || b == '/' || b == '\\' || b == '"' || b == '\'' || b == ';' {
			return false
		}
	}
	return true
}
