package services

import (
	"encoding/json"

	"github.com/nats-io/nats.go"

	"example.com/logops/internal/bus"
	"example.com/logops/internal/model"
)

func RegisterNotification(b *bus.Bus) error {
	_, err := b.Conn.QueueSubscribe(model.OrderEvent, "notification-workers", func(msg *nats.Msg) {
		var env model.Envelope
		if err := json.Unmarshal(msg.Data, &env); err != nil || !model.ValidTrace(env.TraceID) {
			b.Log.Warn("invalid order event")
			return
		}
		log := b.Log.With("trace_id", env.TraceID, "subject", model.OrderEvent)
		var event model.OrderUpdated
		if err := json.Unmarshal(env.Data, &event); err != nil || event.OrderID == "" {
			log.Error("malformed order event")
			return
		}
		log = log.With("order_id", event.OrderID, "order_status", event.Status)
		log.Info("order event received")
		// Teaching stub: demonstrate event handling without sending emails/SMS.
		if event.Status == "paid" {
			log.Info("simulated order confirmation notification")
		} else {
			log.Warn("simulated payment issue notification")
		}
	})
	return err
}
