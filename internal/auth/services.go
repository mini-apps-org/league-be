package auth

import (
	"context"
	"crypto/subtle"
	"fmt"
	"log/slog"
	"time"

	"golang.org/x/oauth2"

	"github.com/nguyentanvinh/league-be/internal/common"
	"github.com/nguyentanvinh/league-be/internal/platform/config"
	"github.com/nguyentanvinh/league-be/internal/secret"
)

// loginTxTTL bounds how long a user may sit on Google's consent screen.
const loginTxTTL = 10 * time.Minute

// signUpRoleCode is the role every new user gets; seeded by db/migrations/000001-init.sql.
const signUpRoleCode = "PLAYER"

type Service interface {
	StartGoogleLogin(ctx context.Context) (LoginRedirect, error)
	CompleteLogin(ctx context.Context, input CallbackInput) (LoginResult, error)
	GetSessionUserID(ctx context.Context, sessionID string) (string, error)
	GetUser(ctx context.Context, id string) (*UserWithAccess, error)
	Logout(ctx context.Context, sessionID string) error
	StartSessionCleanup(ctx context.Context)
}

type service struct {
	config     *config.Config
	google     IdentityProvider
	repo       Repository
	sealer     *secret.Box
	sessionTTL time.Duration
	idleTTL    time.Duration
	logger     *slog.Logger
}

func NewService(config *config.Config, google IdentityProvider, repo Repository, sealer *secret.Box, logger *slog.Logger) Service {
	return &service{
		google:     google,
		repo:       repo,
		config:     config,
		sealer:     sealer,
		sessionTTL: config.Auth.SessionTTL,
		idleTTL:    config.Auth.SessionIdleTTL,
		logger:     logger.With(slog.String("component", "auth.service")),
	}
}

func (s *service) StartGoogleLogin(ctx context.Context) (LoginRedirect, error) {
	state, err := common.RandomToken()
	if err != nil {
		return LoginRedirect{}, err
	}
	nonce, err := common.RandomToken()
	if err != nil {
		return LoginRedirect{}, err
	}

	codeVerifier := oauth2.GenerateVerifier()

	oauthTx, err := sealLoginTx(s.sealer, LoginTransaction{
		State:        state,
		Nonce:        nonce,
		CodeVerifier: codeVerifier,
		ExpiresAt:    time.Now().Add(loginTxTTL),
	})
	if err != nil {
		return LoginRedirect{}, err
	}

	return LoginRedirect{
		AuthURL: s.google.AuthCodeURL(state, nonce, codeVerifier),
		OAuthTx: oauthTx,
	}, nil
}

// CompleteLogin refuses a forged or expired oauth_tx cookie, or a mismatched
// state, before Google is contacted. Replay is stopped by Google's codes being
// one-time, not by us.
func (s *service) CompleteLogin(ctx context.Context, input CallbackInput) (LoginResult, error) {
	if input.OAuthTx == "" {
		return LoginResult{}, fmt.Errorf("%w: no oauth_tx cookie", ErrLoginRejected)
	}

	tx, err := openLoginTx(s.sealer, input.OAuthTx)
	if err != nil {
		return LoginResult{}, err
	}

	if subtle.ConstantTimeCompare([]byte(input.State), []byte(tx.State)) != 1 {
		return LoginResult{}, fmt.Errorf("%w: state mismatch", ErrLoginRejected)
	}

	claims, err := s.google.Identify(ctx, input.Code, tx.CodeVerifier, tx.Nonce)
	if err != nil {
		return LoginResult{}, err
	}

	user, isNewUser, err := s.repo.UpsertGoogleIdentity(ctx, GoogleIdentityParams{
		Subject:       claims.Subject,
		Email:         claims.Email,
		EmailVerified: claims.EmailVerified,
		Name:          claims.Name,
		AvatarURL:     claims.Picture,
		HD:            claims.HD,
	}, signUpRoleCode)
	if err != nil {
		return LoginResult{}, err
	}

	// A fresh id every login defeats session fixation, where an attacker plants
	// a known session id before sign-in.
	sessionID, err := common.RandomToken()
	if err != nil {
		return LoginResult{}, err
	}

	if err := s.repo.ReplaceSession(ctx, Session{ID: sessionID, UserID: user.ID}); err != nil {
		return LoginResult{}, err
	}

	return LoginResult{SessionID: sessionID, IsNewUser: isNewUser, User: user}, nil
}

// GetSessionUserID skips loading the user: a user cannot be deleted while a session
// references it, so a live session always points at an existing user.
func (s *service) GetSessionUserID(ctx context.Context, sessionID string) (string, error) {
	now := time.Now()

	session, err := s.repo.GetSession(ctx, sessionID, now.Add(-s.sessionTTL), now.Add(-s.idleTTL))
	if err != nil {
		return "", err
	}

	// Extend the idle window on every read: the write is cheap, and skipping it
	// would let an active session expire mid-use.
	if err := s.repo.UpdateSessionLastSeenAt(ctx, sessionID); err != nil {
		return "", err
	}
	return session.UserID, nil
}

func (s *service) GetUser(ctx context.Context, id string) (*UserWithAccess, error) {
	return s.repo.GetUserByID(ctx, id)
}

func (s *service) Logout(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	return s.repo.DeleteSession(ctx, sessionID)
}

const cleanupInterval = 24 * time.Hour

func (s *service) StartSessionCleanup(ctx context.Context) {
	sweep := func() {
		now := time.Now()
		if deleted, err := s.repo.DeleteExpiredSessions(ctx, now.Add(-s.sessionTTL), now.Add(-s.idleTTL)); err != nil {
			s.logger.ErrorContext(ctx, "auth: session cleanup failed", "err", err)
		} else if deleted > 0 {
			s.logger.InfoContext(ctx, "auth: session cleanup swept", "deleted", deleted)
		}
	}

	go func() {
		sweep()

		ticker := time.NewTicker(cleanupInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				sweep()
			}
		}
	}()
}
