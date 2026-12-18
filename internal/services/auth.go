package services

import (
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"sync"
	"time"

	"example.com/logops/internal/bus"
	"example.com/logops/internal/model"
)

type session struct {
	UserID  string
	Expires time.Time
}

type Auth struct {
	username string
	password [32]byte
	mu       sync.Mutex
	sessions map[string]session
}

func NewAuth(username, password string) *Auth {
	return &Auth{
		username: username, password: sha256.Sum256([]byte(password)),
		sessions: make(map[string]session),
	}
}

func (a *Auth) Register(b *bus.Bus) error {
	if err := b.Serve(model.AuthLogin, a.login); err != nil {
		return err
	}
	return b.Serve(model.AuthValidate, a.validate)
}

func (a *Auth) login(env model.Envelope, log *slog.Logger) (any, *model.Problem) {
	var req model.LoginRequest
	if problem := bus.Decode(env, &req); problem != nil {
		return nil, problem
	}
	hash := sha256.Sum256([]byte(req.Password))
	if subtle.ConstantTimeCompare(hash[:], a.password[:]) != 1 || req.Username != a.username {
		log.Warn("login rejected")
		return nil, model.Fail(401, "invalid_credentials", "invalid username or password")
	}
	token, err := model.NewToken()
	if err != nil {
		return nil, model.Fail(500, "token_generation_failed", "could not create session")
	}
	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	for k, s := range a.sessions {
		if !s.Expires.After(now) {
			delete(a.sessions, k)
		}
	}
	if len(a.sessions) >= 10000 {
		return nil, model.Fail(503, "session_limit", "session capacity exhausted")
	}
	a.sessions[token] = session{UserID: "demo-user", Expires: now.Add(time.Hour)}
	log.Info("login succeeded", "user_id", "demo-user")
	return model.LoginResponse{AccessToken: token, TokenType: "Bearer", ExpiresIn: 3600}, nil
}

func (a *Auth) validate(env model.Envelope, log *slog.Logger) (any, *model.Problem) {
	var req model.ValidateRequest
	if problem := bus.Decode(env, &req); problem != nil {
		return nil, problem
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.sessions[req.Token]
	if !ok || !s.Expires.After(time.Now()) {
		delete(a.sessions, req.Token)
		log.Warn("invalid session")
		return nil, model.Fail(401, "invalid_token", "invalid or expired token")
	}
	return model.Identity{UserID: s.UserID}, nil
}
