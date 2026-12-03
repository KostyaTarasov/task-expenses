package budget

import (
	"context"
	"fmt"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type LanguageStore interface {
	Language(context.Context, int64) (string, error)
	SetLanguage(context.Context, int64, string) error
}

func (s *Service) WithLanguage(store LanguageStore) *Service {
	s.language = store
	return s
}

func (s *Service) Language(ctx context.Context, userID int64) (string, error) {
	if userID <= 0 {
		return "", fmt.Errorf("%w: некорректный ID пользователя", domain.ErrValidation)
	}
	if s.language == nil {
		return domain.DefaultLanguage(), nil
	}
	lang, err := s.language.Language(ctx, userID)
	if err != nil {
		return "", fmt.Errorf("прочитать язык пользователя: %w", err)
	}
	if lang == "" {
		return domain.DefaultLanguage(), nil
	}
	return lang, nil
}

func (s *Service) SetLanguage(ctx context.Context, userID int64, lang string) (string, error) {
	if userID <= 0 {
		return "", fmt.Errorf("%w: некорректный ID пользователя", domain.ErrValidation)
	}
	if s.language == nil {
		return "", fmt.Errorf("%w: выбор языка недоступен", domain.ErrValidation)
	}
	lang = strings.TrimSpace(lang)
	if !domain.ValidLanguage(lang) {
		return "", fmt.Errorf("%w: поддерживаются языки ru и en", domain.ErrValidation)
	}
	err := s.language.SetLanguage(ctx, userID, lang)
	if err != nil {
		return "", fmt.Errorf("сохранить язык пользователя: %w", err)
	}
	return lang, nil
}
