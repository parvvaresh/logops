package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/logops/internal/bus"
	"example.com/logops/internal/gateway"
	"example.com/logops/internal/model"
	"example.com/logops/internal/platform"
	"example.com/logops/internal/services"
)

func env(key, fallback string) string {
	if s := os.Getenv(key); s != "" {
		return s
	}
	return fallback
}

func main() {
	name := env("SERVICE", "api-gateway")
	log := platform.Logger(os.Stdout, name, env("LOG_LEVEL", "INFO"))
	if err := run(name, log); err != nil {
		log.Error("service stopped with error", "error", err)
		os.Exit(1)
	}
}

func run(name string, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	b, err := bus.Connect(env("NATS_URL", "nats://127.0.0.1:4222"), name, log)
	if err != nil {
		return err
	}
	defer b.Conn.Close()

	if name == "api-gateway" {
		return serveHTTP(ctx, b, env("HTTP_ADDR", ":8080"))
	}
	switch name {
	case "auth-service":
		username := env("DEMO_USERNAME", "demo")
		password := os.Getenv("DEMO_PASSWORD")
		if password == "" {
			return errors.New("DEMO_PASSWORD must be set")
		}
		err = services.NewAuth(username, password).Register(b)
	case "order-service":
		err = services.NewOrders(b).Register()
	case "payment-service":
		err = services.RegisterPayment(b)
	case "notification-service":
		err = services.RegisterNotification(b)
	default:
		return fmt.Errorf("unknown SERVICE: %s", name)
	}
	if err != nil {
		return err
	}
	if err = b.Serve("logops.ready."+name, func(_ model.Envelope, _ *slog.Logger) (any, *model.Problem) {
		return map[string]string{"status": "ready"}, nil
	}); err != nil {
		return err
	}
	if err = b.Conn.FlushTimeout(3 * time.Second); err != nil {
		return err
	}
	log.Info("service ready")
	<-ctx.Done()
	log.Info("service shutting down")
	if err = b.Conn.Drain(); err != nil {
		return err
	}
	// Drain runs asynchronously, so wait before deferred Close.
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for !b.Conn.IsClosed() {
		select {
		case <-deadline.C:
			return nil
		case <-ticker.C:
		}
	}
	return nil
}

func serveHTTP(ctx context.Context, b *bus.Bus, address string) error {
	srv := &http.Server{
		Addr: address, Handler: gateway.New(b),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second,
	}
	errs := make(chan error, 1)
	go func() {
		b.Log.Info("http gateway starting", "address", address)
		errs <- srv.ListenAndServe()
	}()
	select {
	case err := <-errs:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		b.Log.Info("http gateway shutting down")
		return srv.Shutdown(shutdown)
	}
}
