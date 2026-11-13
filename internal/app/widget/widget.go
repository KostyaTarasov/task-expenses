package widget

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

const MinTelegramVersion = "10.4"

var (
	versionPattern  = regexp.MustCompile(`^\d{1,4}(\.\d{1,4}){0,3}$`)
	platformPattern = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
)

type Repository interface {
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
	repo        Repository
	switchedOff bool
	now         func() time.Time
}

func New(repo Repository) *Service { return &Service{repo: repo, now: time.Now} }

func (s *Service) WithSwitchedOff(off bool) *Service {
	s.switchedOff = off
	return s
}

func (s *Service) RecordClient(ctx context.Context, userID int64, version, platform string) error {
	if userID <= 0 || !versionPattern.MatchString(version) || !platformPattern.MatchString(platform) {
		return fmt.Errorf("%w: неверная версия или платформа Telegram", domain.ErrValidation)
	}
	return s.repo.SaveTelegramClient(ctx, userID, version, platform, s.now())
}

func (s *Service) Settings(ctx context.Context, userID int64) (domain.WidgetSettings, error) {
	settings, err := s.repo.WidgetSettings(ctx, userID)
	if err != nil {
		return domain.WidgetSettings{}, err
	}
	settings.SwitchedOff = s.switchedOff
	settings.Enabled = !s.switchedOff && (settings.Mode == domain.WidgetModeOn ||
		settings.Mode == domain.WidgetModeAuto && !settings.UnseenFallback && versionAtLeast(settings.TelegramVersion, MinTelegramVersion))
	return settings, nil
}

func (s *Service) SetMode(ctx context.Context, userID int64, mode domain.WidgetMode) error {
	if userID <= 0 || mode != domain.WidgetModeAuto && mode != domain.WidgetModeOn && mode != domain.WidgetModeOff {
		return fmt.Errorf("%w: неизвестный режим карточек", domain.ErrValidation)
	}
	return s.repo.SetWidgetMode(ctx, userID, mode)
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
