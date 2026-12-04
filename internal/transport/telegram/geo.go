package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

var (
	geoHTTPClient     = &http.Client{Timeout: 8 * time.Second}
	geoReverseBaseURL = "https://nominatim.openstreetmap.org/reverse"
)

func (h *Handler) handleLocation(ctx context.Context, b *bot.Bot, m *models.Message) {
	if m.Location == nil || m.From == nil {
		return
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if h.service != nil {
		if err := h.service.UpsertUser(reqCtx, m.From.ID, fullName(m.From.FirstName, m.From.LastName)); err != nil {
			h.logger.Warn("не удалось сохранить пользователя перед определением геопозиции", "user_id", m.From.ID, "error", err)
		}
	}
	lang := h.language(reqCtx, m.From.ID)
	country, err := detectCountryCode(reqCtx, m.Location.Latitude, m.Location.Longitude)
	if err != nil {
		h.logger.Warn("не удалось определить страну по геопозиции", "user_id", m.From.ID, "error", err)
		h.send(reqCtx, b, m.Chat.ID, langText(textGeoDetectFailed, textGeoDetectFailedEN, lang))
		return
	}
	newLang := domain.LanguageRussian
	if strings.EqualFold(country, "US") {
		newLang = domain.LanguageEnglish
	}
	h.setLanguage(reqCtx, m.From.ID, newLang)
	if h.service != nil {
		setting, err := h.service.InputCurrency(reqCtx, m.From.ID)
		if err == nil && (setting.Code == "" || setting.Pending) {
			code := "RUB"
			if newLang == domain.LanguageEnglish {
				code = "USD"
			}
			if _, err := h.service.SetInputCurrency(reqCtx, m.From.ID, code, true); err != nil {
				h.logger.Warn("не удалось установить валюту по умолчанию", "user_id", m.From.ID, "currency", code, "error", err)
			}
		}
	}
	h.send(reqCtx, b, m.Chat.ID, langText(textGeoDetectedRU, textGeoDetectedEN, newLang))
}

func detectCountryCode(ctx context.Context, lat, lon float64) (string, error) {
	url := fmt.Sprintf("%s?format=jsonv2&lat=%f&lon=%f&zoom=3&addressdetails=1", geoReverseBaseURL, lat, lon)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "task-expenses-bot/1.0")
	req.Header.Set("Accept-Language", "en")
	resp, err := geoHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("nominatim status %d", resp.StatusCode)
	}
	var payload struct {
		Address struct {
			CountryCode string `json:"country_code"`
		} `json:"address"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", err
	}
	code := strings.ToUpper(strings.TrimSpace(payload.Address.CountryCode))
	if code == "" {
		return "", fmt.Errorf("empty country code")
	}
	return code, nil
}
