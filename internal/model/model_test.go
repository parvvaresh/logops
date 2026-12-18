package model

import "testing"

func TestValidateOrder(t *testing.T) {
	for _, tt := range []struct {
		name string
		req  CreateOrder
		ok   bool
	}{
		{"default mode", CreateOrder{Product: "book", Quantity: 1}, true},
		{"decline", CreateOrder{Product: "book", Quantity: 2, PaymentMode: "decline"}, true},
		{"zero quantity", CreateOrder{Product: "book", Quantity: 0}, false},
		{"empty product", CreateOrder{Product: " ", Quantity: 1}, false},
		{"bad mode", CreateOrder{Product: "book", Quantity: 1, PaymentMode: "real_card"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.req.Validate() == nil; got != tt.ok {
				t.Fatalf("valid=%v want %v", got, tt.ok)
			}
		})
	}
}

func TestTrace(t *testing.T) {
	for _, input := range []string{"abc-123", "test_22"} {
		if !ValidTrace(input) {
			t.Fatalf("rejected %q", input)
		}
	}
	for _, input := range []string{"", "a\nb", "a b", "a/b"} {
		if ValidTrace(input) {
			t.Fatalf("accepted %q", input)
		}
	}
}
