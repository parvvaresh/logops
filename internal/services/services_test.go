package services

import (
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"example.com/logops/internal/model"
)

func testEnvelope(t *testing.T, user string, value any) model.Envelope {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return model.Envelope{TraceID: "test-1", UserID: user, Data: data}
}

func TestAuthTokenExpiry(t *testing.T) {
	a := NewAuth("demo", "test-password")
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	_, p := a.login(testEnvelope(t, "", model.LoginRequest{Username: "demo", Password: "wrong"}), log)
	if p == nil || p.Status != 401 {
		t.Fatalf("expected 401: %v", p)
	}
	out, p := a.login(testEnvelope(t, "", model.LoginRequest{Username: "demo", Password: "test-password"}), log)
	if p != nil {
		t.Fatal(p)
	}
	token := out.(model.LoginResponse).AccessToken
	input := testEnvelope(t, "", model.ValidateRequest{Token: token})
	out, p = a.validate(input, log)
	if p != nil || out.(model.Identity).UserID != "demo-user" {
		t.Fatalf("token rejected: %v", p)
	}
	a.sessions[token] = session{UserID: "demo-user", Expires: time.Now().Add(-time.Minute)}
	_, p = a.validate(input, log)
	if p == nil || p.Status != 401 {
		t.Fatalf("expired token accepted: %v", p)
	}
}

func TestOrderOwner(t *testing.T) {
	o := &Orders{items: map[string]model.Order{"order-1": {ID: "order-1", UserID: "user-a"}}}
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	_, p := o.get(testEnvelope(t, "user-b", model.GetOrder{ID: "order-1"}), log)
	if p == nil || p.Status != 404 {
		t.Fatalf("other user could read order: %v", p)
	}
	_, p = o.get(testEnvelope(t, "user-a", model.GetOrder{ID: "order-1"}), log)
	if p != nil {
		t.Fatal(p)
	}
}
