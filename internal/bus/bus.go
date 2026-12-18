package bus

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"example.com/logops/internal/model"
	"github.com/nats-io/nats.go"
)

type Bus struct {
	Conn *nats.Conn
	Log  *slog.Logger
}

func Connect(url, name string, log *slog.Logger) (*Bus, error) {
	// Retry startup for container ordering; reconnect automatically after startup.
	var nc *nats.Conn
	var err error
	for attempt := 1; attempt <= 20; attempt++ {
		nc, err = nats.Connect(url, nats.Name(name), nats.Timeout(time.Second),
			nats.MaxReconnects(-1), nats.ReconnectWait(time.Second),
			nats.DisconnectErrHandler(func(_ *nats.Conn, err error) {
				log.Warn("nats disconnected", "component", "nats", "error", err)
			}),
			nats.ReconnectHandler(func(_ *nats.Conn) {
				log.Info("nats reconnected", "component", "nats")
			}),
		)
		if err == nil {
			return &Bus{Conn: nc, Log: log}, nil
		}
		log.Warn("waiting for nats", "attempt", attempt, "error", err)
		time.Sleep(time.Second)
	}
	return nil, err
}

type Handler func(model.Envelope, *slog.Logger) (any, *model.Problem)

func (b *Bus) Serve(subject string, handler Handler) error {
	_, err := b.Conn.QueueSubscribe(subject, subject, func(msg *nats.Msg) {
		start := time.Now()
		var env model.Envelope
		if err := json.Unmarshal(msg.Data, &env); err != nil || !model.ValidTrace(env.TraceID) {
			b.send(msg, nil, model.Fail(400, "bad_envelope", "invalid message"), b.Log)
			return
		}
		log := b.Log.With("trace_id", env.TraceID, "subject", subject)
		log.Info("rpc received")
		var result any
		var problem *model.Problem
		func() {
			defer func() {
				if recover() != nil {
					problem = model.Fail(500, "internal_error", "internal server error")
					log.Error("handler panic")
				}
			}()
			result, problem = handler(env, log)
		}()
		b.send(msg, result, problem, log)
		attrs := []any{"duration_ms", time.Since(start).Milliseconds()}
		if problem != nil {
			attrs = append(attrs, "error_code", problem.Code, "status", problem.Status)
			if problem.Status >= 500 {
				log.Error("rpc failed", attrs...)
			} else {
				log.Warn("rpc rejected", attrs...)
			}
		} else {
			log.Info("rpc completed", attrs...)
		}
	})
	return err
}

func (b *Bus) send(msg *nats.Msg, data any, problem *model.Problem, log *slog.Logger) {
	reply := model.Reply{Error: problem}
	if problem == nil {
		raw, err := json.Marshal(data)
		if err != nil {
			reply.Error = model.Fail(500, "encoding_error", "internal server error")
		} else {
			reply.Data = raw
		}
	}
	payload, _ := json.Marshal(reply)
	if err := msg.Respond(payload); err != nil {
		log.Error("rpc response failed", "error", err)
	}
}

func envelope(trace, user string, input any) ([]byte, error) {
	data, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	return json.Marshal(model.Envelope{TraceID: trace, UserID: user, Data: data})
}

func (b *Bus) Call(ctx context.Context, subject, trace, user string, input, output any) *model.Problem {
	log := b.Log.With("trace_id", trace, "subject", subject)
	start := time.Now()
	payload, err := envelope(trace, user, input)
	if err != nil {
		return model.Fail(500, "encoding_error", "internal server error")
	}
	log.Info("rpc requested")
	response, err := b.Conn.RequestWithContext(ctx, subject, payload)
	if err != nil {
		log.Error("rpc unavailable", "error", err, "duration_ms", time.Since(start).Milliseconds())
		if errors.Is(err, nats.ErrTimeout) || errors.Is(err, context.DeadlineExceeded) {
			return model.Fail(504, "upstream_timeout", "upstream request timed out")
		}
		return model.Fail(503, "upstream_unavailable", "upstream service unavailable")
	}
	var reply model.Reply
	if err := json.Unmarshal(response.Data, &reply); err != nil {
		log.Error("invalid rpc response")
		return model.Fail(502, "bad_response", "invalid upstream response")
	}
	if reply.Error != nil {
		return reply.Error
	}
	if output != nil {
		if err := json.Unmarshal(reply.Data, output); err != nil {
			log.Error("invalid rpc data")
			return model.Fail(502, "bad_response", "invalid upstream data")
		}
	}
	log.Info("rpc response received", "duration_ms", time.Since(start).Milliseconds())
	return nil
}

func (b *Bus) Publish(subject, trace, user string, input any) error {
	data, err := envelope(trace, user, input)
	if err != nil {
		return err
	}
	if err = b.Conn.Publish(subject, data); err == nil {
		err = b.Conn.FlushTimeout(time.Second)
	}
	return err
}

func Decode(env model.Envelope, output any) *model.Problem {
	if err := json.Unmarshal(env.Data, output); err != nil {
		return model.Fail(400, "invalid_payload", "invalid message payload")
	}
	return nil
}
