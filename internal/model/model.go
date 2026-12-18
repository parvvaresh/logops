package model

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const (
	AuthLogin      = "logops.auth.login"
	AuthValidate   = "logops.auth.validate"
	OrderCreate    = "logops.order.create"
	OrderGet       = "logops.order.get"
	PaymentProcess = "logops.payment.process"
	OrderEvent     = "logops.events.order.updated"
)

type Envelope struct {
	TraceID string          `json:"trace_id"`
	UserID  string          `json:"user_id,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type Problem struct {
	Status  int    `json:"status"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (p *Problem) Error() string { return p.Code + ": " + p.Message }

func Fail(status int, code, message string) *Problem {
	return &Problem{Status: status, Code: code, Message: message}
}

type Reply struct {
	Data  json.RawMessage `json:"data,omitempty"`
	Error *Problem        `json:"error,omitempty"`
}

type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type LoginResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}

type ValidateRequest struct {
	Token string `json:"token"`
}

type Identity struct {
	UserID string `json:"user_id"`
}

type CreateOrder struct {
	Product     string `json:"product"`
	Quantity    int    `json:"quantity"`
	PaymentMode string `json:"payment_mode"`
}

func (r *CreateOrder) Validate() error {
	r.Product = strings.TrimSpace(r.Product)
	if r.Product == "" || len(r.Product) > 100 {
		return errors.New("product must contain 1 to 100 bytes")
	}
	if r.Quantity < 1 || r.Quantity > 100 {
		return errors.New("quantity must be between 1 and 100")
	}
	if r.PaymentMode == "" {
		r.PaymentMode = "success"
	}
	switch r.PaymentMode {
	case "success", "decline", "timeout":
		return nil
	default:
		return errors.New("payment_mode must be success, decline or timeout")
	}
}

type Order struct {
	ID          string    `json:"id"`
	UserID      string    `json:"user_id"`
	Product     string    `json:"product"`
	Quantity    int       `json:"quantity"`
	AmountCents int64     `json:"amount_cents"`
	Currency    string    `json:"currency"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
}

type GetOrder struct {
	ID string `json:"id"`
}

type PaymentRequest struct {
	OrderID     string `json:"order_id"`
	AmountCents int64  `json:"amount_cents"`
	Mode        string `json:"mode"`
}

type PaymentResponse struct {
	Status string `json:"status"`
}

type OrderUpdated struct {
	OrderID string `json:"order_id"`
	Status  string `json:"status"`
}

func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("cryptographic random generator unavailable")
	}
	return hex.EncodeToString(b[:])
}

func NewToken() (string, error) {
	var b [32]byte
	_, err := rand.Read(b[:])
	return hex.EncodeToString(b[:]), err
}

// Only accept short safe IDs for logging; do not allow arbitrary user data.
func ValidTrace(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' ||
			c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
