package services

import (
	"log/slog"
	"time"

	"example.com/logops/internal/bus"
	"example.com/logops/internal/model"
)

func RegisterPayment(b *bus.Bus) error {
	return b.Serve(model.PaymentProcess, processPayment)
}

func processPayment(env model.Envelope, log *slog.Logger) (any, *model.Problem) {
	var req model.PaymentRequest
	if problem := bus.Decode(env, &req); problem != nil {
		return nil, problem
	}
	if req.OrderID == "" || req.AmountCents <= 0 {
		return nil, model.Fail(400, "invalid_payment", "invalid payment request")
	}
	log = log.With("order_id", req.OrderID, "amount_cents", req.AmountCents)
	switch req.Mode {
	case "success":
		log.Info("payment approved")
		return model.PaymentResponse{Status: "approved"}, nil
	case "decline":
		log.Error("payment declined", "error_code", "payment_declined")
		return model.PaymentResponse{Status: "declined"}, nil
	case "timeout":
		log.Warn("simulating payment timeout")
		time.Sleep(2500 * time.Millisecond)
		log.Error("payment provider timeout", "error_code", "provider_timeout")
		return nil, model.Fail(504, "provider_timeout", "simulated payment timeout")
	default:
		return nil, model.Fail(400, "invalid_payment_mode", "unsupported payment mode")
	}
}
