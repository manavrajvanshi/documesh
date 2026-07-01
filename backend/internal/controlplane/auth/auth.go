// Package auth handles user registration, login, JWT issuance, and token refresh.
// All operations target the control-plane DB only (via *controlplane.ControlStore).
package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/zamp/document-processor/internal/controlplane"
	"github.com/zamp/document-processor/internal/controlplane/audit"
	httputil "github.com/zamp/document-processor/internal/platform/http"
)

const (
	accessTokenDuration  = 15 * time.Minute
	refreshTokenDuration = 7 * 24 * time.Hour
	bcryptCost           = 12
)

// Service handles all authentication logic against the control-plane DB.
type Service struct {
	store     *controlplane.ControlStore
	jwtSecret []byte
	audit     *audit.Logger
}

// NewService creates an auth.Service.
func NewService(store *controlplane.ControlStore, jwtSecret string, auditLogger *audit.Logger) *Service {
	return &Service{store: store, jwtSecret: []byte(jwtSecret), audit: auditLogger}
}

// ── Domain types ─────────────────────────────────────────────────────────────

// User is the control-plane representation of a registered user.
type User struct {
	ID           uuid.UUID
	Email        string
	PasswordHash string
	Plan         string // "free" | "premium"
	CreatedAt    time.Time
}

// Claims is embedded in JWTs.
type Claims struct {
	jwt.RegisteredClaims
	UserID uuid.UUID `json:"uid"`
	Plan   string    `json:"plan"`
}

// TokenPair is the response returned on successful login or refresh.
type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"` // seconds
}

// ── Handlers ─────────────────────────────────────────────────────────────────

type registerRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// Register handles POST /api/v1/auth/register.
func (s *Service) Register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := decodeJSON(r, &req); err != nil {
		httputil.WriteBadRequest(w, "invalid request body")
		return
	}

	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if req.Email == "" || len(req.Password) < 8 {
		httputil.WriteBadRequest(w, "email and password (min 8 chars) required")
		return
	}

	user, err := s.createUser(r.Context(), req.Email, req.Password)
	if err != nil {
		if errors.Is(err, ErrEmailTaken) {
			httputil.WriteMappedError(w, err)
			return
		}
		slog.ErrorContext(r.Context(), "auth: register user", "error", err)
		httputil.WriteInternalError(w)
		return
	}

	pair, err := s.issueTokenPair(user)
	if err != nil {
		slog.ErrorContext(r.Context(), "auth: issue tokens", "error", err)
		httputil.WriteInternalError(w)
		return
	}

	httputil.WriteJSON(w, http.StatusCreated, pair)
}

// Login handles POST /api/v1/auth/login.
func (s *Service) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decodeJSON(r, &req); err != nil {
		httputil.WriteBadRequest(w, "invalid request body")
		return
	}

	user, err := s.getUserByEmail(r.Context(), strings.ToLower(req.Email))
	if err != nil {
		// Constant-time response to prevent user enumeration.
		_ = bcrypt.CompareHashAndPassword([]byte("$2a$12$placeholder"), []byte(req.Password))
		s.logLoginFailed(r, uuid.Nil, "unknown_email")
		httputil.WriteMappedError(w, ErrInvalidCredentials)
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
		s.logLoginFailed(r, user.ID, "invalid_password")
		httputil.WriteMappedError(w, ErrInvalidCredentials)
		return
	}

	pair, err := s.issueTokenPair(user)
	if err != nil {
		httputil.WriteInternalError(w)
		return
	}

	if s.audit != nil {
		s.audit.Log(r.Context(), user.ID, audit.ActionAuthLoginSuccess, "user", user.ID.String(),
			httputil.RequestMeta(r, nil), r.RemoteAddr)
	}

	httputil.WriteJSON(w, http.StatusOK, pair)
}

// Refresh handles POST /api/v1/auth/refresh.
func (s *Service) Refresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := decodeJSON(r, &req); err != nil {
		httputil.WriteBadRequest(w, "invalid request body")
		return
	}

	userID, plan, err := s.validateRefreshToken(r.Context(), req.RefreshToken)
	if err != nil {
		httputil.WriteError(w, http.StatusUnauthorized, "INVALID_TOKEN", "invalid or expired refresh token")
		return
	}

	user := &User{ID: userID, Plan: plan}
	pair, err := s.issueTokenPair(user)
	if err != nil {
		httputil.WriteInternalError(w)
		return
	}

	httputil.WriteJSON(w, http.StatusOK, pair)
}

// OAuthStart handles GET /api/v1/auth/oauth/{provider}/start — stub.
func (s *Service) OAuthStart(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	httputil.WriteJSON(w, http.StatusOK, map[string]string{
		"message":  "OAuth not yet configured",
		"provider": provider,
		"todo":     "set OAUTH_CLIENT_ID and OAUTH_CLIENT_SECRET for this provider",
	})
}

// OAuthCallback handles GET /api/v1/auth/oauth/{provider}/callback — stub.
func (s *Service) OAuthCallback(w http.ResponseWriter, r *http.Request) {
	httputil.WriteJSON(w, http.StatusNotImplemented, map[string]string{
		"message": "OAuth callback not yet implemented",
	})
}

// ── Middleware ────────────────────────────────────────────────────────────────

// Middleware returns an http.Handler middleware that validates JWT access tokens
// and injects UserID into the request context.
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenStr := bearerToken(r)
		if tokenStr == "" {
			httputil.WriteUnauthorized(w)
			return
		}

		claims, err := s.parseAccessToken(tokenStr)
		if err != nil {
			httputil.WriteUnauthorized(w)
			return
		}

		ctx := httputil.WithUserID(r.Context(), claims.UserID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// ── Internal helpers ──────────────────────────────────────────────────────────

// ErrEmailTaken is returned when registering with an existing email.
var ErrEmailTaken = errors.New("email already registered")

// ErrInvalidCredentials is returned for failed login attempts.
var ErrInvalidCredentials = errors.New("invalid credentials")

func (s *Service) createUser(ctx context.Context, email, password string) (*User, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return nil, fmt.Errorf("bcrypt: %w", err)
	}

	var user User
	err = s.store.DB.QueryRowContext(ctx, `
		INSERT INTO users (email, password_hash, plan)
		VALUES ($1, $2, 'free')
		RETURNING id, email, password_hash, plan, created_at
	`, email, string(hash)).Scan(&user.ID, &user.Email, &user.PasswordHash, &user.Plan, &user.CreatedAt)

	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "unique") {
			return nil, ErrEmailTaken
		}
		return nil, fmt.Errorf("insert user: %w", err)
	}

	return &user, nil
}

func (s *Service) getUserByEmail(ctx context.Context, email string) (*User, error) {
	var u User
	err := s.store.DB.QueryRowContext(ctx, `
		SELECT id, email, password_hash, plan, created_at
		FROM users WHERE email = $1
	`, email).Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Plan, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("user not found")
	}
	return &u, err
}

func (s *Service) issueTokenPair(user *User) (*TokenPair, error) {
	now := time.Now()
	claims := Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   user.ID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(accessTokenDuration)),
		},
		UserID: user.ID,
		Plan:   user.Plan,
	}

	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	access, err := tok.SignedString(s.jwtSecret)
	if err != nil {
		return nil, fmt.Errorf("sign access token: %w", err)
	}

	refresh, err := s.newRefreshToken(user.ID)
	if err != nil {
		return nil, err
	}

	return &TokenPair{
		AccessToken:  access,
		RefreshToken: refresh,
		ExpiresIn:    int(accessTokenDuration.Seconds()),
	}, nil
}

func (s *Service) newRefreshToken(userID uuid.UUID) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("rand: %w", err)
	}
	return hex.EncodeToString(b) + "." + userID.String(), nil
}

func (s *Service) validateRefreshToken(_ context.Context, token string) (uuid.UUID, string, error) {
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return uuid.Nil, "", errors.New("malformed refresh token")
	}
	id, err := uuid.Parse(parts[1])
	if err != nil {
		return uuid.Nil, "", errors.New("invalid user id in refresh token")
	}
	// TODO: validate token against refresh_tokens table (Phase 1 stub: trust the UUID)
	return id, "free", nil
}

func (s *Service) parseAccessToken(tokenStr string) (*Claims, error) {
	var claims Claims
	_, err := jwt.ParseWithClaims(tokenStr, &claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return s.jwtSecret, nil
	})
	if err != nil {
		return nil, err
	}
	return &claims, nil
}

func (s *Service) logLoginFailed(r *http.Request, userID uuid.UUID, reason string) {
	slog.WarnContext(r.Context(), "auth: failed login attempt",
		"user_id", userID,
		"remote_addr", r.RemoteAddr,
		"reason", reason,
	)
	if s.audit != nil {
		s.audit.Log(r.Context(), userID, audit.ActionAuthLoginFailed, "user", userID.String(),
			httputil.RequestMeta(r, map[string]any{"reason": reason}), r.RemoteAddr)
	}
}

func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return ""
	}
	return strings.TrimPrefix(h, "Bearer ")
}
