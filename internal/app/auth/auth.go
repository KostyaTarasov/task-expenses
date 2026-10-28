package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	loginTokenTTL         = 5 * time.Minute
	sessionTTL            = 30 * 24 * time.Hour
	sessionExtendInterval = 24 * time.Hour
)

type Repository interface {
	SaveToken(context.Context, string, int64, string, time.Time) error
	ConsumeToken(context.Context, string, string) (int64, error)
	TokenUser(context.Context, string, string) (int64, time.Time, error)
	ExtendToken(context.Context, string, time.Time) error
	DeleteToken(context.Context, string) error
}

type Service struct {
	repo   Repository
	admins map[int64]struct{}
	now    func() time.Time
}

func New(repo Repository, admins map[int64]struct{}) *Service {
	return &Service{repo: repo, admins: admins, now: time.Now}
}

func (a *Service) SessionTTL() time.Duration { return sessionTTL }

func (a *Service) IssueLogin(ctx context.Context, userID int64) (string, error) {
	if userID <= 0 {
		return "", fmt.Errorf("%w: требуется ID пользователя", domain.ErrValidation)
	}
	return a.issue(ctx, userID, "login", loginTokenTTL)
}

func (a *Service) Login(ctx context.Context, token string) (string, domain.Viewer, error) {
	if strings.TrimSpace(token) == "" {
		return "", domain.Viewer{}, domain.ErrUnauthorized
	}
	userID, err := a.repo.ConsumeToken(ctx, hashToken(token), "login")
	if err != nil {
		return "", domain.Viewer{}, err
	}
	session, err := a.issue(ctx, userID, "session", sessionTTL)
	if err != nil {
		return "", domain.Viewer{}, err
	}
	return session, a.viewer(userID), nil
}

func (a *Service) Session(ctx context.Context, token string) (domain.Viewer, bool, error) {
	if strings.TrimSpace(token) == "" {
		return domain.Viewer{}, false, domain.ErrUnauthorized
	}
	hash := hashToken(token)
	userID, expires, err := a.repo.TokenUser(ctx, hash, "session")
	if err != nil {
		return domain.Viewer{}, false, err
	}
	extended := false
	if expires.Sub(a.now()) < sessionTTL-sessionExtendInterval {
		if err := a.repo.ExtendToken(ctx, hash, a.now().Add(sessionTTL)); err != nil {
			return domain.Viewer{}, false, err
		}
		extended = true
	}
	return a.viewer(userID), extended, nil
}

func (a *Service) Logout(ctx context.Context, token string) error {
	if strings.TrimSpace(token) == "" {
		return nil
	}
	return a.repo.DeleteToken(ctx, hashToken(token))
}

func (a *Service) viewer(userID int64) domain.Viewer {
	return domain.Viewer{UserID: userID, Admin: a.IsAdmin(userID)}
}

func (a *Service) IsAdmin(userID int64) bool {
	if a == nil || userID <= 0 {
		return false
	}
	_, admin := a.admins[userID]
	return admin
}

func (a *Service) issue(ctx context.Context, userID int64, kind string, ttl time.Duration) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	if err := a.repo.SaveToken(ctx, hashToken(token), userID, kind, a.now().Add(ttl)); err != nil {
		return "", err
	}
	return token, nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (a *Service) LoginUser(ctx context.Context, token string) (domain.Viewer, error) {
	id, _, err := a.repo.TokenUser(ctx, hashToken(token), "login")
	if err != nil {
		return domain.Viewer{}, err
	}
	return a.viewer(id), nil
}

func (a *Service) PrepareLogin(ctx context.Context, token string) (string, domain.Viewer, error) {
	id, err := a.repo.ConsumeToken(ctx, hashToken(token), "login")
	if err != nil {
		return "", domain.Viewer{}, err
	}
	ticket, err := a.issue(ctx, id, "login_confirmation", loginTokenTTL)
	return ticket, a.viewer(id), err
}

func (a *Service) ConfirmLogin(ctx context.Context, ticket string) (string, domain.Viewer, error) {
	id, err := a.repo.ConsumeToken(ctx, hashToken(ticket), "login_confirmation")
	if err != nil {
		return "", domain.Viewer{}, err
	}
	session, err := a.issue(ctx, id, "session", sessionTTL)
	return session, a.viewer(id), err
}
