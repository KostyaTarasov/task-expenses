package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	TelegramToken       string
	TelegramBotUsername string
	AdminIDs            map[int64]struct{}
	PanelURL            string
	LLMBaseURL          string
	LLMAPIKey           string
	LLMModel            string
	LLMFallbackBaseURL  string
	LLMFallbackAPIKey   string
	LLMFallbackModels   string
	LLMStatementModels  string
	LLMSpeechModel      string
	LLMVisionModel      string
	LLMTimeout          time.Duration
	LLMConcurrency      int
	LLMMaxOutputTokens  int
	Temperature         float64
	DatabaseURL         string
	HTTPAddr            string
	Location            *time.Location
	Currency            string
	SeedDemo            bool
	WidgetsDisabled     bool
	PriceTTL            time.Duration
	CryptoWarmInterval  time.Duration
	CoinMarketCapAPIKey string
	// AdminToken открывает служебные /api/admin/sql и /api/admin/logs, AdminDatabaseURL — подключение
	// роли agent_rw для SQL, LogDir — папка, куда бот и API дублируют логи.
	AdminToken       string
	AdminDatabaseURL string
	LogDir           string
}

func Load() (Config, error) {
	timeout, err := time.ParseDuration(value("LLM_TIMEOUT", "30s"))
	if err != nil || timeout <= 0 {
		return Config{}, fmt.Errorf("LLM_TIMEOUT должен быть положительной длительностью")
	}
	concurrency, err := strconv.Atoi(value("LLM_CONCURRENCY", "6"))
	if err != nil || concurrency < 1 || concurrency > maxLLMConcurrency {
		return Config{}, fmt.Errorf("LLM_CONCURRENCY должен быть целым числом от 1 до %d", maxLLMConcurrency)
	}
	outputTokens, err := strconv.Atoi(value("LLM_MAX_OUTPUT_TOKENS", "8192"))
	if err != nil || outputTokens < 512 || outputTokens > 32768 {
		return Config{}, fmt.Errorf("LLM_MAX_OUTPUT_TOKENS должен быть от 512 до 32768")
	}
	temperature, err := strconv.ParseFloat(value("LLM_TEMPERATURE", "0.6"), 64)
	if err != nil {
		return Config{}, fmt.Errorf("не удалось разобрать LLM_TEMPERATURE: %w", err)
	}
	location, err := time.LoadLocation(value("TZ", "Europe/Moscow"))
	if err != nil {
		return Config{}, fmt.Errorf("не удалось загрузить часовой пояс TZ: %w", err)
	}
	admins, err := parseIDs(os.Getenv("ADMIN_TELEGRAM_IDS"))
	if err != nil {
		return Config{}, fmt.Errorf("ADMIN_TELEGRAM_IDS: %w", err)
	}
	botUsername := strings.TrimPrefix(strings.TrimSpace(os.Getenv("TELEGRAM_BOT_USERNAME")), "@")
	if botUsername != "" && !validTelegramBotUsername(botUsername) {
		return Config{}, fmt.Errorf("TELEGRAM_BOT_USERNAME должен быть username бота без @")
	}
	seed, err := strconv.ParseBool(value("SEED_DEMO", "false"))
	if err != nil {
		return Config{}, fmt.Errorf("не удалось разобрать SEED_DEMO: %w", err)
	}
	widgetsDisabled, err := strconv.ParseBool(value("WIDGETS_DISABLED", "false"))
	if err != nil {
		return Config{}, fmt.Errorf("не удалось разобрать WIDGETS_DISABLED: %w", err)
	}
	priceTTL, err := time.ParseDuration(value("PRICE_TTL", "10m"))
	if err != nil || priceTTL <= 0 {
		return Config{}, fmt.Errorf("PRICE_TTL должен быть положительной длительностью")
	}
	cryptoWarmInterval, err := time.ParseDuration(value("CRYPTO_WARM_INTERVAL", "0s"))
	if err != nil || cryptoWarmInterval < 0 || (cryptoWarmInterval > 0 && cryptoWarmInterval < 5*time.Minute) {
		return Config{}, fmt.Errorf("CRYPTO_WARM_INTERVAL должен быть 0s или не меньше 5m")
	}
	adminToken := strings.TrimSpace(os.Getenv("ADMIN_TOKEN"))
	if adminToken != "" && len(adminToken) < minAdminToken {
		return Config{}, fmt.Errorf("ADMIN_TOKEN должен быть не короче %d символов, например: openssl rand -hex 32", minAdminToken)
	}
	return Config{
		CoinMarketCapAPIKey: strings.TrimSpace(os.Getenv("COINMARKETCAP_API_KEY")),
		AdminToken:          adminToken, AdminDatabaseURL: os.Getenv("ADMIN_DATABASE_URL"), LogDir: os.Getenv("LOG_DIR"),
		TelegramToken: os.Getenv("TELEGRAM_BOT_TOKEN"), TelegramBotUsername: botUsername, AdminIDs: admins,
		PanelURL:   strings.TrimRight(strings.TrimSpace(os.Getenv("PANEL_URL")), "/"),
		LLMBaseURL: strings.TrimRight(value("LLM_BASE_URL", "https://api.openai.com/v1"), "/"),
		LLMAPIKey:  os.Getenv("LLM_API_KEY"), LLMModel: value("LLM_MODEL", "gpt-4o-mini"),
		LLMFallbackBaseURL: strings.TrimRight(os.Getenv("LLM_FALLBACK_BASE_URL"), "/"), LLMFallbackAPIKey: os.Getenv("LLM_FALLBACK_API_KEY"),
		LLMFallbackModels:  os.Getenv("LLM_FALLBACK_MODELS"),
		LLMStatementModels: strings.TrimSpace(os.Getenv("LLM_STATEMENT_MODELS")),
		LLMSpeechModel:     strings.TrimSpace(os.Getenv("LLM_SPEECH_MODEL")), LLMVisionModel: strings.TrimSpace(os.Getenv("LLM_VISION_MODEL")),
		LLMMaxOutputTokens: outputTokens, LLMTimeout: timeout, LLMConcurrency: concurrency, Temperature: temperature, DatabaseURL: os.Getenv("DATABASE_URL"),
		HTTPAddr: value("HTTP_ADDR", ":8080"), Location: location,
		Currency: value("CURRENCY", "RUB"), SeedDemo: seed, WidgetsDisabled: widgetsDisabled, PriceTTL: priceTTL, CryptoWarmInterval: cryptoWarmInterval,
	}, nil
}

const maxLLMConcurrency = 16

// minAdminToken — как httpapi.MinAdminToken: короче токен можно подобрать.
const minAdminToken = 32

func validTelegramBotUsername(username string) bool {
	if len(username) < 5 || len(username) > 32 {
		return false
	}
	for _, char := range username {
		if char != '_' && (char < 'a' || char > 'z') && (char < 'A' || char > 'Z') && (char < '0' || char > '9') {
			return false
		}
	}
	return true
}

func (c Config) FallbackEndpoint() (string, string) {
	if c.LLMFallbackBaseURL == "" {
		return c.LLMBaseURL, c.LLMAPIKey
	}
	return c.LLMFallbackBaseURL, c.LLMFallbackAPIKey
}

func (c Config) ValidateDatabase() error {
	if c.DatabaseURL == "" {
		return fmt.Errorf("необходимо задать DATABASE_URL")
	}
	return nil
}

func (c Config) ValidateBot() error {
	if err := c.ValidateDatabase(); err != nil {
		return err
	}
	if c.TelegramToken == "" {
		return fmt.Errorf("необходимо задать TELEGRAM_BOT_TOKEN")
	}
	return nil
}

func value(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func parseIDs(raw string) (map[int64]struct{}, error) {
	ids := make(map[int64]struct{})
	if strings.TrimSpace(raw) == "" {
		return ids, nil
	}
	for _, part := range strings.Split(raw, ",") {
		id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("некорректный ID %q", part)
		}
		ids[id] = struct{}{}
	}
	return ids, nil
}
