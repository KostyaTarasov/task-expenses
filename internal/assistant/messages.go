package assistant

const (
	replyDone       = "Готово."
	replyOverloaded = "Готово, но ИИ сейчас перегружен и не смог ответить подробнее."
	replyNotSaved   = "Не получилось сохранить. Напишите, пожалуйста, ещё раз немного иначе."
	replyEmpty      = "Не удалось подготовить ответ. Попробуйте ещё раз."
	replyTooComplex = "Не удалось завершить запрос. Попробуйте сформулировать его проще."
)

var internalNames = map[string]string{
	"add_expense":           "запись расхода",
	"add_income":            "запись дохода",
	"list_expenses":         "список расходов",
	"list_incomes":          "список доходов",
	"update_expense":        "изменение расхода",
	"update_income":         "изменение дохода",
	"delete_expense":        "удаление расхода",
	"delete_income":         "удаление дохода",
	"get_balance":           "бюджет",
	"add_holding":           "запись покупки",
	"get_portfolio":         "портфель",
	"get_net_worth":         "капитал",
	"set_opening_balance":   "стартовые накопления",
	"update_holding":        "изменение покупки",
	"delete_holding":        "удаление покупки",
	"add_deposit":           "запись вклада",
	"list_deposits":         "список вкладов",
	"update_deposit":        "изменение вклада",
	"delete_deposit":        "удаление вклада",
	"cost_currency":         "валюта",
	"current_value":         "текущая стоимость",
	"purchase_date_unknown": "неизвестная дата покупки",
	"opened_date_unknown":   "неизвестная дата открытия",
	"before_start":          "до начала учёта",
	"confirm_duplicate":     "подтверждение",
	"free_cash":             "свободные деньги",
	"opening_cash":          "стартовые накопления",
	"invested_in_assets":    "вложено в активы",
	"invested_in_deposits":  "вложено во вклады",
	"deposit_paid_out":      "выплаченные проценты",
	"asset_type":            "тип актива",
	"bought_at":             "дата покупки",
	"opened_at":             "дата открытия",
	"spent_at":              "дата траты",
	"received_at":           "дата дохода",
	"term_months":           "срок",
	"rate_bp":               "ставка",
	"user_id":               "пользователь",
}

var writeTools = map[string]string{
	"add_expense":         "записан расход",
	"add_income":          "записан доход",
	"update_expense":      "изменён расход",
	"update_income":       "изменён доход",
	"delete_expense":      "удалён расход",
	"delete_income":       "удалён доход",
	"add_holding":         "записана покупка",
	"update_holding":      "изменена покупка",
	"delete_holding":      "удалена покупка",
	"add_deposit":         "открыт вклад",
	"delete_deposit":      "удалён вклад",
	"update_deposit":      "изменён вклад",
	"set_opening_balance": "записаны стартовые накопления",
}
