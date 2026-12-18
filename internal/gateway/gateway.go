package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"example.com/logops/internal/bus"
	"example.com/logops/internal/model"
)

type Gateway struct {
	bus *bus.Bus
	log *slog.Logger
}

func New(b *bus.Bus) http.Handler {
	g := &Gateway{bus: b, log: b.Log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", g.health)
	mux.HandleFunc("GET /readyz", g.ready)
	mux.HandleFunc("POST /api/v1/auth/login", g.login)
	mux.HandleFunc("POST /api/v1/orders", g.createOrder)
	mux.HandleFunc("GET /api/v1/orders/{id}", g.getOrder)
	return g.logging(mux)
}

type traceKey struct{}

func trace(r *http.Request) string {
	s, _ := r.Context().Value(traceKey{}).(string)
	return s
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}

func (g *Gateway) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := r.Header.Get("X-Trace-ID")
		if !model.ValidTrace(id) {
			id = model.NewID()
		}
		r = r.WithContext(context.WithValue(r.Context(), traceKey{}, id))
		w.Header().Set("X-Trace-ID", id)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		sw := &statusWriter{ResponseWriter: w}
		defer func() {
			if recover() != nil {
				g.log.Error("http handler panic", "trace_id", id)
				if sw.status == 0 {
					g.problem(sw, r, model.Fail(500, "internal_error", "internal server error"))
				}
			}
			status := sw.status
			if status == 0 {
				status = 200
			}
			level := slog.LevelInfo
			if status >= 500 {
				level = slog.LevelError
			} else if status >= 400 {
				level = slog.LevelWarn
			}
			g.log.Log(r.Context(), level, "http request completed",
				"trace_id", id, "method", r.Method, "route", r.Pattern,
				"status", status, "duration_ms", time.Since(start).Milliseconds())
		}()
		next.ServeHTTP(sw, r)
	})
}

func respond(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func (g *Gateway) problem(w http.ResponseWriter, r *http.Request, p *model.Problem) {
	respond(w, p.Status, map[string]any{"error": p, "trace_id": trace(r)})
}

func decode(w http.ResponseWriter, r *http.Request, target any) *model.Problem {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	err := dec.Decode(target)
	if err == nil {
		if err = dec.Decode(new(any)); errors.Is(err, io.EOF) {
			return nil
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return model.Fail(413, "body_too_large", "request body exceeds 16 KiB")
	}
	return model.Fail(400, "invalid_json", "invalid JSON request body")
}

func (g *Gateway) call(r *http.Request, timeout time.Duration, subject, user string, input, output any) *model.Problem {
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	return g.bus.Call(ctx, subject, trace(r), user, input, output)
}

func (g *Gateway) login(w http.ResponseWriter, r *http.Request) {
	var input model.LoginRequest
	if p := decode(w, r, &input); p != nil {
		g.problem(w, r, p)
		return
	}
	var output model.LoginResponse
	if p := g.call(r, 2*time.Second, model.AuthLogin, "", input, &output); p != nil {
		g.problem(w, r, p)
		return
	}
	respond(w, http.StatusOK, output)
}

func (g *Gateway) authenticate(r *http.Request) (string, *model.Problem) {
	parts := strings.Fields(r.Header.Get("Authorization"))
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || len(parts[1]) != 64 {
		return "", model.Fail(401, "authentication_required", "valid bearer token required")
	}
	var identity model.Identity
	p := g.call(r, 2*time.Second, model.AuthValidate, "", model.ValidateRequest{Token: parts[1]}, &identity)
	return identity.UserID, p
}

func (g *Gateway) createOrder(w http.ResponseWriter, r *http.Request) {
	user, p := g.authenticate(r)
	if p != nil {
		g.problem(w, r, p)
		return
	}
	var input model.CreateOrder
	if p := decode(w, r, &input); p != nil {
		g.problem(w, r, p)
		return
	}
	if err := input.Validate(); err != nil {
		g.problem(w, r, model.Fail(400, "invalid_order", err.Error()))
		return
	}
	var output model.Order
	if p := g.call(r, 4*time.Second, model.OrderCreate, user, input, &output); p != nil {
		g.problem(w, r, p)
		return
	}
	w.Header().Set("Location", "/api/v1/orders/"+output.ID)
	respond(w, http.StatusCreated, output)
}

func (g *Gateway) getOrder(w http.ResponseWriter, r *http.Request) {
	user, p := g.authenticate(r)
	if p != nil {
		g.problem(w, r, p)
		return
	}
	var output model.Order
	if p := g.call(r, 2*time.Second, model.OrderGet, user, model.GetOrder{ID: r.PathValue("id")}, &output); p != nil {
		g.problem(w, r, p)
		return
	}
	respond(w, http.StatusOK, output)
}

func (g *Gateway) health(w http.ResponseWriter, _ *http.Request) {
	respond(w, 200, map[string]string{"status": "ok"})
}

func (g *Gateway) ready(w http.ResponseWriter, r *http.Request) {
	if !g.bus.Conn.IsConnected() {
		g.problem(w, r, model.Fail(503, "nats_disconnected", "message broker unavailable"))
		return
	}
	// Probe each independently registered service, not just the TCP connection.
	for _, service := range []string{"auth-service", "order-service", "payment-service", "notification-service"} {
		var result map[string]string
		if p := g.call(r, 500*time.Millisecond, "logops.ready."+service, "", nil, &result); p != nil {
			g.problem(w, r, model.Fail(503, "service_not_ready", service+" unavailable"))
			return
		}
	}
	respond(w, 200, map[string]string{"status": "ready"})
}
