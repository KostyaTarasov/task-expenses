package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	webAppDataTTL         = time.Hour
	webAppClockSkew       = time.Minute
	sessionTTL            = 30 * 24 * time.Hour
	sessionExtendInterval = 24 * time.Hour
)

type Repository interface {
	SaveToken(context.Context, string, int64, string, time.Time) error
	TokenUser(context.Context, string, string) (int64, time.Time, error)
	ExtendToken(context.Context, string, time.Time) error
	DeleteToken(context.Context, string) error
}

type Service struct {
	repo     Repository
	admins   map[int64]struct{}
	now      func() time.Time
	botToken string
}

func New(repo Repository, admins map[int64]struct{}) *Service {
	return &Service{repo: repo, admins: admins, now: time.Now}
}

func (a *Service) WithBotToken(token string) *Service {
	a.botToken = token
	return a
}

func (a *Service) WebAppLogin(ctx context.Context, initData string) (string, domain.Viewer, error) {
	userID, err := a.webAppUser(initData)
	if err != nil {
		return "", domain.Viewer{}, err
	}
	session, err := a.issueSession(ctx, userID)
	if err != nil {
		return "", domain.Viewer{}, err
	}
	return session, a.viewer(userID), nil
}

func (a *Service) webAppUser(initData string) (int64, error) {
	values, err := url.ParseQuery(initData)
	if a.botToken == "" || err != nil {
		return 0, domain.ErrUnauthorized
	}
	hash := values.Get("hash")
	values.Del("hash")
	lines := make([]string, 0, len(values))
	for key, list := range values {
		if len(list) != 1 {
			return 0, domain.ErrUnauthorized
		}
		lines = append(lines, key+"="+list[0])
	}
	sort.Strings(lines)
	secret := hmac.New(sha256.New, []byte("WebAppData"))
	secret.Write([]byte(a.botToken))
	mac := hmac.New(sha256.New, secret.Sum(nil))
	mac.Write([]byte(strings.Join(lines, "\n")))
	expected := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(hash), []byte(expected)) {
		return 0, domain.ErrUnauthorized
	}
	authDate, err := strconv.ParseInt(values.Get("auth_date"), 10, 64)
	age := a.now().Sub(time.Unix(authDate, 0))
	if err != nil || age > webAppDataTTL || age < -webAppClockSkew {
		return 0, domain.ErrUnauthorized
	}
	var user struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(values.Get("user")), &user); err != nil || user.ID <= 0 {
		return 0, domain.ErrUnauthorized
	}
	return user.ID, nil
}

func (a *Service) Session(ctx context.Context, token string) (domain.Viewer, error) {
	if strings.TrimSpace(token) == "" {
		return domain.Viewer{}, domain.ErrUnauthorized
	}
	hash := hashWebAppSession(token)
	userID, expires, err := a.repo.TokenUser(ctx, hash, "session")
	if err != nil {
		return domain.Viewer{}, err
	}
	if expires.Sub(a.now()) < sessionTTL-sessionExtendInterval {
		if err := a.repo.ExtendToken(ctx, hash, a.now().Add(sessionTTL)); err != nil {
			return domain.Viewer{}, err
		}
	}
	return a.viewer(userID), nil
}

func (a *Service) Logout(ctx context.Context, token string) error {
	if strings.TrimSpace(token) == "" {
		return nil
	}
	return a.repo.DeleteToken(ctx, hashWebAppSession(token))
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

func (a *Service) issueSession(ctx context.Context, userID int64) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	if err := a.repo.SaveToken(ctx, hashWebAppSession(token), userID, "session", a.now().Add(sessionTTL)); err != nil {
		return "", err
	}
	return token, nil
}

func hashWebAppSession(token string) string {
	sum := sha256.Sum256([]byte("webapp:" + token))
	return hex.EncodeToString(sum[:])
}
