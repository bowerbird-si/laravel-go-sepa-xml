# Getting started

Install `laravel-go-sepa-xml`, generate your first ISO 20022 `pain.001` SEPA credit transfer XML file, and optionally register the Laravel for Go package.

## Prerequisites

- Go 1.27 or newer
- For Laravel integration: `go.laravel.com` v0.4.0

## Install

```shellscript
go get github.com/bowerbird-si/laravel-go-sepa-xml
```

## Generate a credit transfer file

The root package `sepaxml` needs no framework and no third-party dependencies. Amounts are always exact `int64` minor units (cents), so `1250` represents `12.50`.

```go
package main

import (
	"fmt"
	"log"

	"github.com/bowerbird-si/laravel-go-sepa-xml"
)

func main() {
	dueDate, err := sepaxml.ParseDate("2026-06-20")
	if err != nil {
		log.Fatal(err)
	}

	builder := sepaxml.NewCreditTransferBuilder(sepaxml.GroupHeader{
		MessageID:           "MSG-1",
		InitiatingPartyName: "Example Corp",
	})

	err = builder.AddPayment("expenses", sepaxml.CreditTransferPayment{
		PaymentInfo: sepaxml.PaymentInfo{
			ID:      "PMT-1",
			DueDate: dueDate,
			Origin: sepaxml.Party{
				Name: "Example Corp",
				IBAN: "BE00000000000000",
			},
		},
	})
	if err != nil {
		log.Fatal(err)
	}

	err = builder.AddTransaction("expenses", sepaxml.CreditTransferTransaction{
		Transaction: sepaxml.Transaction{
			Counterparty: sepaxml.Party{
				Name: "Example Supplier",
				IBAN: "BE00000000000001",
			},
			AmountCents: 1250,
		},
	})
	if err != nil {
		log.Fatal(err)
	}

	xmlOutput, err := builder.RenderXML()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(xmlOutput)
}
```

When `BIC` is `nil`, `sepaxml` emits `<Othr><Id>NOTPROVIDED</Id></Othr>` on `pain.001.001.09` (the default credit transfer format). Pass `sepaxml.String("TESTBEB0")` to supply an explicit BIC.

## Set up Laravel for Go

Register `laravelsepaxml.Package` in `laravel.Options` to share default formats, bank-profile flags, resource limits, and initiating party metadata across handlers:

```go
app, err := laravel.New(laravel.Options{
	Packages: []laravel.Package{
		laravelsepaxml.New(laravelsepaxml.Config{
			CreditTransferFormat: sepaxml.Pain00100109(),
			DirectDebitFormat:    sepaxml.Pain00800109(),
			InitiatingPartyName:  "Example Corp",
		}),
	},
})
```

Inside a route handler, resolve the service with `laravelsepaxml.From(r)` and return rendered XML using `laravelsepaxml.DownloadResponse("payout.xml", xmlOutput)`.

## Next

- [Formats and validation](formats-and-validation.md) for all 23 supported `pain` versions and built-in validation.
- [Cookbook](cookbook.md) for direct debits, structured references, German DK profiles, and full Laravel routes.
- [Migrating from PHP](migrating-from-php.md) if you are porting code from `digitick/sepa-xml`.
