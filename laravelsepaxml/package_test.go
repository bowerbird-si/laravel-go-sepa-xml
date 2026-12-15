package laravelsepaxml_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	sepaxml "github.com/bowerbird-si/laravel-go-sepa-xml"
	"github.com/bowerbird-si/laravel-go-sepa-xml/laravelsepaxml"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

func ExampleNew() {
	_ = laravel.Options{
		Packages: []laravel.Package{
			laravelsepaxml.New(laravelsepaxml.Config{
				CreditTransferFormat: sepaxml.Pain00100109(),
				DirectDebitFormat:    sepaxml.Pain00800109(),
				InitiatingPartyName:  "Example Corp",
			}),
		},
	}
}

func TestLaravelCreditTransferDownloadRoute(t *testing.T) {
	fixedClock := func() time.Time {
		return time.Date(2026, time.June, 15, 10, 30, 0, 0, time.UTC)
	}
	dueDate, err := sepaxml.ParseDate("2026-06-20")
	if err != nil {
		t.Fatal(err)
	}
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{
			laravelsepaxml.New(laravelsepaxml.Config{
				CreditTransferFormat:      sepaxml.Pain00100109(),
				InitiatingPartyName:       "Example Corp",
				OmitGroupHeaderControlSum: true,
				Clock:                     fixedClock,
			}),
		},
		Routes: laravel.Routes{
			API: func(route *routing.Router, _ *config.Config) {
				route.Post("/sepa/credit-transfer", func(r *web.Request) *web.Response {
					svc := laravelsepaxml.From(r)
					builder := svc.CreditTransfer("MSG-WEB-001")
					if err := builder.AddPayment("payout", sepaxml.CreditTransferPayment{
						PaymentInfo: sepaxml.PaymentInfo{
							ID:      "PMT-WEB-001",
							DueDate: dueDate,
							Origin: sepaxml.Party{
								Name: "Example Corp",
								IBAN: "BE00000000000000",
								BIC:  sepaxml.String("TESTBEB0XXX"),
							},
						},
					}); err != nil {
						return web.Fail(err)
					}
					if err := builder.AddTransaction("payout", sepaxml.CreditTransferTransaction{
						Transaction: sepaxml.Transaction{
							AmountCents: 1500,
							Counterparty: sepaxml.Party{
								Name: "Jane Van Placeholder",
								IBAN: "BE00000000000001",
								BIC:  sepaxml.String("TESTBEB0"),
							},
							RemittanceInformation: "Invoice 2026-100",
						},
					}); err != nil {
						return web.Fail(err)
					}
					xmlBody, err := builder.RenderXML()
					if err != nil {
						return web.Fail(err)
					}
					resp, err := laravelsepaxml.DownloadResponse("payout-2026-06.xml", xmlBody)
					if err != nil {
						return web.Fail(err)
					}
					return resp
				})
			},
		},
	})

	resp := client.Post("/api/sepa/credit-transfer", nil)
	resp.AssertOK()
	if got := resp.Header.Get("Content-Type"); got != "application/xml; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := resp.Header.Get("Content-Disposition"); got != `attachment; filename="payout-2026-06.xml"` {
		t.Fatalf("Content-Disposition = %q", got)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
	if got := resp.Header.Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
	body := resp.Body
	if !strings.Contains(body, "<MsgId>MSG-WEB-001</MsgId>") || !strings.Contains(body, "<Nm>Example Corp</Nm>") {
		t.Fatalf("unexpected XML body:\n%s", body)
	}
	if strings.Contains(body, "<GrpHdr>\n      <MsgId>MSG-WEB-001</MsgId>\n      <CreDtTm>2026-06-15T10:30:00+00:00</CreDtTm>\n      <NbOfTxs>1</NbOfTxs>\n      <CtrlSum>") {
		t.Fatalf("expected group header CtrlSum omitted:\n%s", body)
	}
	verdict, err := sepaxml.ValidateXML(body, sepaxml.Pain00100109())
	if err != nil || !verdict.Valid {
		t.Fatalf("rendered XML failed validation: err=%v errors=%v", err, verdict.Errors)
	}
}

func TestLaravelDirectDebitAndValidation(t *testing.T) {
	fixedClock := func() time.Time {
		return time.Date(2026, time.June, 15, 10, 30, 0, 0, time.UTC)
	}
	signDate, err := sepaxml.ParseDate("2026-01-15")
	if err != nil {
		t.Fatal(err)
	}
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{
			laravelsepaxml.New(laravelsepaxml.Config{
				InitiatingPartyName: "Example Corp",
				Clock:               fixedClock,
			}),
		},
		Routes: laravel.Routes{
			API: func(route *routing.Router, _ *config.Config) {
				route.Post("/sepa/direct-debit", func(r *web.Request) *web.Response {
					svc := laravelsepaxml.From(r)
					builder := svc.DirectDebit("MSG-SDD-WEB-1")
					if err := builder.AddPayment("collect", sepaxml.DirectDebitPayment{
						PaymentInfo: sepaxml.PaymentInfo{
							ID: "PMT-SDD-WEB-1",
							Origin: sepaxml.Party{
								Name: "Example Corp",
								IBAN: "BE00000000000000",
								BIC:  sepaxml.String("TESTBEB0XXX"),
							},
						},
						SequenceType: sepaxml.RCUR,
						CreditorID:   "BE00ZZZ0000000001",
					}); err != nil {
						return web.Fail(err)
					}
					if err := builder.AddTransaction("collect", sepaxml.DirectDebitTransaction{
						Transaction: sepaxml.Transaction{
							AmountCents: 2999,
							Counterparty: sepaxml.Party{
								Name: "Jane Van Placeholder",
								IBAN: "BE00000000000001",
								BIC:  sepaxml.String("TESTBEB0"),
							},
						},
						MandateID:       "MNDT-WEB-1",
						MandateSignDate: signDate,
					}); err != nil {
						return web.Fail(err)
					}
					xmlBody, err := builder.RenderXML()
					if err != nil {
						return web.Fail(err)
					}
					resp, err := laravelsepaxml.DownloadResponse("direct-debit.xml", xmlBody)
					if err != nil {
						return web.Fail(err)
					}
					return resp
				})
			},
		},
	})
	resp := client.Post("/api/sepa/direct-debit", nil)
	resp.AssertOK()
	body := resp.Body
	if !strings.Contains(body, "<ReqdColltnDt>2026-06-20</ReqdColltnDt>") {
		t.Fatalf("expected default +5 day collection date, got:\n%s", body)
	}
	verdict, err := sepaxml.ValidateXML(body, sepaxml.Pain00800109())
	if err != nil || !verdict.Valid {
		t.Fatalf("rendered SDD XML failed validation: err=%v errors=%v", err, verdict.Errors)
	}
}

func TestConfigAndDownloadValidation(t *testing.T) {
	if err := (laravelsepaxml.Package{}).Register(nil); err == nil {
		t.Fatal("expected error for nil registrar")
	}
	for _, bad := range []string{"", ".", "..", "../evil.xml", "a/b.xml", `a"b.xml`, "a\r\nb.xml", "a b.xml", strings.Repeat("a", 256)} {
		if _, err := laravelsepaxml.DownloadResponse(bad, "<Document/>"); !errors.Is(err, sepaxml.ErrInvalidArgument) {
			t.Fatalf("filename %q: got %v, want ErrInvalidArgument", bad, err)
		}
	}
	if _, err := laravelsepaxml.DownloadResponse("ok.xml", ""); !errors.Is(err, sepaxml.ErrInvalidArgument) {
		t.Fatalf("empty body: got %v, want ErrInvalidArgument", err)
	}
	if _, err := laravelsepaxml.DownloadResponse("ok.xml", "\xff"); !errors.Is(err, sepaxml.ErrInvalidEncoding) {
		t.Fatalf("invalid UTF-8 body: got %v, want ErrInvalidEncoding", err)
	}
	resp, err := laravelsepaxml.DownloadResponse("sepa_2026-06.xml", "<Document/>")
	if err != nil || resp.Status != http.StatusOK {
		t.Fatalf("valid download failed: resp=%v err=%v", resp, err)
	}
}

func TestConfigValidationAndDirectFiles(t *testing.T) {
	unsupported, err := sepaxml.ParseMessageFormat("pain.001.001.99")
	if err != nil {
		t.Fatal(err)
	}
	for _, cfg := range []laravelsepaxml.Config{
		{CreditTransferFormat: unsupported},
		{CreditTransferFormat: sepaxml.Pain00800109()},
		{DirectDebitFormat: unsupported},
		{DirectDebitFormat: sepaxml.Pain00100109()},
	} {
		if _, err := laravel.New(laravel.Options{Packages: []laravel.Package{laravelsepaxml.New(cfg)}}); !errors.Is(err, sepaxml.ErrUnsupportedFormat) {
			t.Fatalf("bad format config: got %v, want ErrUnsupportedFormat", err)
		}
	}
	if _, err := laravel.New(laravel.Options{Packages: []laravel.Package{laravelsepaxml.New(laravelsepaxml.Config{
		Limits: sepaxml.Limits{MaxPaymentBlocks: -1},
	})}}); !errors.Is(err, sepaxml.ErrInvalidArgument) {
		t.Fatalf("negative limit: got %v, want ErrInvalidArgument", err)
	}
	if _, err := laravel.New(laravel.Options{Packages: []laravel.Package{laravelsepaxml.New(laravelsepaxml.Config{
		InitiatingPartyName: "Bad\xffUTF8",
	})}}); !errors.Is(err, sepaxml.ErrInvalidEncoding) {
		t.Fatalf("invalid UTF-8 default name: got %v, want ErrInvalidEncoding", err)
	}
	if _, err := laravel.New(laravel.Options{Packages: []laravel.Package{laravelsepaxml.New(laravelsepaxml.Config{
		InitiatingPartyID: "ORG\x001",
	})}}); !errors.Is(err, sepaxml.ErrInvalidXMLCharacter) {
		t.Fatalf("control char default ID: got %v, want ErrInvalidXMLCharacter", err)
	}
	if _, err := laravel.New(laravel.Options{Packages: []laravel.Package{laravelsepaxml.New(laravelsepaxml.Config{
		Limits:              sepaxml.Limits{MaxStringBytes: 8},
		InitiatingPartyName: "Oversized Corp",
	})}}); !errors.Is(err, sepaxml.ErrLimitExceeded) {
		t.Fatalf("oversized default name: got %v, want ErrLimitExceeded", err)
	}

	app, err := laravel.New(laravel.Options{
		Packages: []laravel.Package{laravelsepaxml.New(laravelsepaxml.Config{
			InitiatingPartyName: "Example Corp",
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := laravelsepaxml.From(app.Context(context.Background()))
	if svc.Config().CreditTransferFormat != sepaxml.DefaultCreditTransferFormat() ||
		svc.Config().DirectDebitFormat != sepaxml.DefaultDirectDebitFormat() {
		t.Fatalf("unexpected default formats: %+v", svc.Config())
	}
	ctFile := svc.CreditTransferFile(sepaxml.GroupHeader{MessageID: "MSG-FILE-1"})
	if ctFile.Header().InitiatingPartyName != "Example Corp" {
		t.Fatalf("missing default initiating party name on CreditTransferFile: %+v", ctFile.Header())
	}
	ddFile := svc.DirectDebitFile(sepaxml.GroupHeader{MessageID: "MSG-FILE-2"})
	if ddFile.Header().InitiatingPartyName != "Example Corp" {
		t.Fatalf("missing default initiating party name on DirectDebitFile: %+v", ddFile.Header())
	}
}
