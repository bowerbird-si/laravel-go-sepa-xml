package sepaxml_test

import (
	"fmt"
	"strings"

	"github.com/bowerbird-si/laravel-go-sepa-xml"
)

func Example() {
	builder := sepaxml.NewCreditTransferBuilder(sepaxml.GroupHeader{
		MessageID: "MSG-1", InitiatingPartyName: "Example Corp",
	})
	dueDate, err := sepaxml.ParseDate("2026-06-20")
	if err != nil {
		fmt.Println(err)
		return
	}
	err = builder.AddPayment("expenses", sepaxml.CreditTransferPayment{
		PaymentInfo: sepaxml.PaymentInfo{
			ID: "PMT-1", DueDate: dueDate,
			Origin: sepaxml.Party{Name: "Example Corp", IBAN: "BE00000000000000"},
		},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	err = builder.AddTransaction("expenses", sepaxml.CreditTransferTransaction{
		Transaction: sepaxml.Transaction{
			Counterparty: sepaxml.Party{Name: "Example Supplier", IBAN: "BE00000000000001"},
			AmountCents:  1250,
		},
	})
	if err != nil {
		fmt.Println(err)
		return
	}
	document, err := builder.RenderXML()
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(strings.Contains(document, `<InstdAmt Ccy="EUR">12.50</InstdAmt>`))
	// Output: true
}

func ExampleParseMessageFormat() {
	format, err := sepaxml.ParseMessageFormat("PAIN.008.001.09")
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(format.CanonicalName(), format.IsDirectDebit())
	// Output: pain.008.001.09 true
}
