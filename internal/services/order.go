package services

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"example.com/logops/internal/bus"
	"example.com/logops/internal/model"
)

type Orders struct {
	bus   *bus.Bus
	mu    sync.RWMutex
	items map[string]model.Order
}

func NewOrders(b *bus.Bus) *Orders {
	return &Orders{bus: b, items: make(map[string]model.Order)}
}

func (o *Orders) Register() error {
	if err := o.bus.Serve(model.OrderCreate, o.create); err != nil {
		return err
	}
	return o.bus.Serve(model.OrderGet, o.get)
}

func (o *Orders) create(env model.Envelope, log *slog.Logger) (any, *model.Problem) {
	if env.UserID == "" {
		return nil, model.Fail(401, "unauthenticated", "authentication required")
	}
	var req model.CreateOrder
	if problem := bus.Decode(env, &req); problem != nil {
		return nil, problem
	}
	if err := req.Validate(); err != nil {
		return nil, model.Fail(400, "invalid_order", err.Error())
	}

	order := model.Order{
		ID: "ord-" + model.NewID(), UserID: env.UserID,
		Product: req.Product, Quantity: req.Quantity,
		AmountCents: int64(req.Quantity) * 1000, Currency: "EUR", // demo price: €10/unit
		Status: "pending", CreatedAt: time.Now().UTC(),
	}
	log = log.With("order_id", order.ID, "user_id", order.UserID)
	o.mu.Lock()
	if len(o.items) >= 10000 {
		o.mu.Unlock()
		return nil, model.Fail(503, "order_limit", "order capacity exhausted")
	}
	o.items[order.ID] = order
	o.mu.Unlock()
	log.Info("order created", "amount_cents", order.AmountCents)

	var payment model.PaymentResponse
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	problem := o.bus.Call(ctx, model.PaymentProcess, env.TraceID, env.UserID,
		model.PaymentRequest{OrderID: order.ID, AmountCents: order.AmountCents, Mode: req.PaymentMode}, &payment)
	switch {
	case problem != nil:
		order.Status = "payment_unknown"
		log.Error("payment outcome unavailable", "error_code", problem.Code)
	case payment.Status == "approved":
		order.Status = "paid"
	case payment.Status == "declined":
		order.Status = "payment_failed"
	default:
		order.Status = "payment_unknown"
		log.Error("unexpected payment response")
	}
	o.mu.Lock()
	o.items[order.ID] = order
	o.mu.Unlock()
	log.Info("order status updated", "order_status", order.Status)

	event := model.OrderUpdated{OrderID: order.ID, Status: order.Status}
	if err := o.bus.Publish(model.OrderEvent, env.TraceID, env.UserID, event); err != nil {
		log.Error("order event publish failed", "error", err)
	} else {
		log.Info("order event published", "subject", model.OrderEvent)
	}
	return order, nil
}

func (o *Orders) get(env model.Envelope, log *slog.Logger) (any, *model.Problem) {
	if env.UserID == "" {
		return nil, model.Fail(401, "unauthenticated", "authentication required")
	}
	var req model.GetOrder
	if problem := bus.Decode(env, &req); problem != nil {
		return nil, problem
	}
	o.mu.RLock()
	order, ok := o.items[req.ID]
	o.mu.RUnlock()
	if !ok || order.UserID != env.UserID {
		return nil, model.Fail(404, "order_not_found", "order not found")
	}
	log.Info("order retrieved", "order_id", order.ID)
	return order, nil
}
