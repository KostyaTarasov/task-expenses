package widget

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const (
	MinTelegramVersion = "9.6"
	MinRichVersion     = "10.3"
	apiBlockCooldown   = 6 * time.Hour
)

var (
	versionPattern  = regexp.MustCompile(`^\d{1,4}(\.\d{1,4}){0,3}$`)
	platformPattern = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
	richPlatforms   = map[string]bool{"ios": true, "android": true, "android_x": true, "tdesktop": true}
)

type Repository interface {
	GlobalWidgetMode(context.Context) (domain.WidgetMode, error)
	SetGlobalWidgetMode(context.Context, domain.WidgetMode) error
	WidgetSettings(context.Context, int64) (domain.WidgetSettings, error)
	SaveTelegramClient(context.Context, int64, string, string, time.Time) error
	SetWidgetMode(context.Context, int64, domain.WidgetMode) error
	RecordWidgetSent(context.Context, int64, int, time.Time) error
	ConfirmWidgetSeen(context.Context, int64, int) error
	RecordWidgetIncoming(context.Context, int64, int, time.Time) (bool, error)
	RecordWidgetEvent(context.Context, domain.WidgetEvent, time.Time) error
	SaveDashboardMessage(context.Context, int64, int, bool) error
}

type Service struct {
	repo            Repository
	switchedOff     bool
	now             func() time.Time
	mu              sync.Mutex
	apiBlockedUntil time.Time
	apiBlockReason  string
}

func New(repo Repository) *Service { return &Service{repo: repo, now: time.Now} }

func (s *Service) WithSwitchedOff(off bool) *Service {
	s.switchedOff = off
	return s
}

func (s *Service) PauseAPI(reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.apiBlockedUntil = s.now().Add(apiBlockCooldown)
	s.apiBlockReason = strings.TrimSpace(reason)
}

func (s *Service) ClearAPIPause() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.apiBlockedUntil = time.Time{}
	s.apiBlockReason = ""
}

func (s *Service) apiBlock() (time.Time, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.apiBlockedUntil.IsZero() || !s.now().Before(s.apiBlockedUntil) {
		return time.Time{}, ""
	}
	return s.apiBlockedUntil, s.apiBlockReason
}

func (s *Service) RecordClient(ctx context.Context, userID int64, version, platform string) error {
	if userID <= 0 || !versionPattern.MatchString(version) || !platformPattern.MatchString(platform) {
		return fmt.Errorf("%w: неверная версия или платформа Telegram", domain.ErrValidation)
	}
	return s.repo.SaveTelegramClient(ctx, userID, version, platform, s.now())
}

func (s *Service) Settings(ctx context.Context, userID int64) (domain.WidgetSettings, error) {
	globalMode, err := s.repo.GlobalWidgetMode(ctx)
	if err != nil {
		return domain.WidgetSettings{}, err
	}
	if globalMode == "" {
		globalMode = domain.WidgetModeOff
	}
	settings, err := s.repo.WidgetSettings(ctx, userID)
	if err != nil {
		return domain.WidgetSettings{}, err
	}
	blockedUntil, blockReason := s.apiBlock()
	settings.GlobalMode = globalMode
	settings.SwitchedOff = s.switchedOff
	settings.APIBlockedUntil = blockedUntil
	settings.APIBlockReason = blockReason
	userEnabled := settings.Mode == domain.WidgetModeOn ||
		settings.Mode == domain.WidgetModeAuto && !settings.UnseenFallback && versionAtLeast(settings.TelegramVersion, MinTelegramVersion)
	globalAllows := globalMode == domain.WidgetModeOn || globalMode == domain.WidgetModeAuto && userEnabled
	settings.Enabled = !s.switchedOff && blockedUntil.IsZero() && globalAllows
	return settings, nil
}

func (s *Service) SupportsRichMessages(ctx context.Context, userID int64) bool {
	settings, err := s.repo.WidgetSettings(ctx, userID)
	if err != nil || !richPlatforms[settings.TelegramPlatform] {
		return false
	}
	return versionAtLeast(settings.TelegramVersion, MinRichVersion)
}

func validWidgetMode(mode domain.WidgetMode) bool {
	return mode == domain.WidgetModeAuto || mode == domain.WidgetModeOn || mode == domain.WidgetModeOff
}

func (s *Service) SetGlobalMode(ctx context.Context, mode domain.WidgetMode) error {
	if !validWidgetMode(mode) {
		return fmt.Errorf("%w: неизвестный режим карточек", domain.ErrValidation)
	}
	if err := s.repo.SetGlobalWidgetMode(ctx, mode); err != nil {
		return err
	}
	if mode != domain.WidgetModeOff {
		s.ClearAPIPause()
	}
	return nil
}

func (s *Service) SetMode(ctx context.Context, userID int64, mode domain.WidgetMode) error {
	if userID <= 0 || !validWidgetMode(mode) {
		return fmt.Errorf("%w: неизвестный режим карточек", domain.ErrValidation)
	}
	if err := s.repo.SetWidgetMode(ctx, userID, mode); err != nil {
		return err
	}
	if mode == domain.WidgetModeOn {
		s.ClearAPIPause()
	}
	return nil
}

func (s *Service) RecordSent(ctx context.Context, userID int64, messageID int) error {
	if userID <= 0 || messageID <= 0 {
		return fmt.Errorf("%w: неверный идентификатор пользователя", domain.ErrValidation)
	}
	return s.repo.RecordWidgetSent(ctx, userID, messageID, s.now())
}

func (s *Service) ConfirmSeen(ctx context.Context, userID int64, messageID int) error {
	if userID <= 0 || messageID <= 0 {
		return fmt.Errorf("%w: неверный идентификатор пользователя", domain.ErrValidation)
	}
	return s.repo.ConfirmWidgetSeen(ctx, userID, messageID)
}

func (s *Service) OnUserMessage(ctx context.Context, userID int64, messageID int) (bool, error) {
	if userID <= 0 || messageID <= 0 || s.switchedOff {
		return false, nil
	}
	return s.repo.RecordWidgetIncoming(ctx, userID, messageID, s.now().Add(-10*time.Minute))
}

func (s *Service) RecordEvent(ctx context.Context, event domain.WidgetEvent) error {
	return s.repo.RecordWidgetEvent(ctx, event, s.now().UTC())
}

func (s *Service) SaveDashboard(ctx context.Context, userID int64, messageID int, isWidget bool) error {
	if userID <= 0 || messageID < 0 {
		return fmt.Errorf("%w: неверные параметры закреплённой панели", domain.ErrValidation)
	}
	return s.repo.SaveDashboardMessage(ctx, userID, messageID, isWidget)
}

func versionAtLeast(version, min string) bool {
	have, need := strings.Split(version, "."), strings.Split(min, ".")
	for i := range max(len(have), len(need)) {
		if a, b := versionPart(have, i), versionPart(need, i); a != b {
			return a > b
		}
	}
	return true
}

func versionPart(parts []string, i int) int {
	if i >= len(parts) {
		return 0
	}
	n, err := strconv.Atoi(parts[i])
	if err != nil {
		return -1
	}
	return n
}
