package domain

const (
	// LanguageRussian — язык по умолчанию для всех пользователей, кроме явно выбравшего другой.
	LanguageRussian = "ru"
	// LanguageEnglish — английский интерфейс (например, для пользователей из Америки).
	LanguageEnglish = "en"
)

// ValidLanguage сообщает, что код языка поддерживается ботом.
func ValidLanguage(code string) bool { return code == LanguageRussian || code == LanguageEnglish }

// DefaultLanguage — язык, который используется, пока пользователь не выбрал другой.
func DefaultLanguage() string { return LanguageRussian }
