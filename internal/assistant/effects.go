package assistant

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/KostyaTarasov/task-expenses/internal/domain"
)

type EffectStore interface {
	PreviousEffects(context.Context, int64, string) ([]string, error)
	ExecuteEffect(context.Context, int64, string, int, string, func(context.Context) string, func(error) string) (string, error)
}
type effectTurn struct {
	slot    int
	blocked bool
}
type effectTurnKey struct{}

func (a *Agent) WithEffects(store EffectStore) *Agent { a.effects = store; return a }
func (a *Agent) persistentEffect(ctx context.Context, userID int64, fingerprint string, run func(context.Context) string) string {
	update := domain.UpdateKey(ctx)
	turn, _ := ctx.Value(effectTurnKey{}).(*effectTurn)
	if a.effects == nil || update == "" || turn == nil {
		return run(ctx)
	}
	if turn.blocked {
		return toolError(fmt.Errorf("обработка остановлена: проверь сохранённые записи перед повтором"))
	}
	slot := turn.slot
	turn.slot++
	hash := sha256.Sum256([]byte(fingerprint))
	result, err := a.effects.ExecuteEffect(ctx, userID, update, slot, hex.EncodeToString(hash[:]), run, func(deliveryErr error) string {
		if deliveryErr == nil {
			return encoded(map[string]any{"saved": true, "warning": "Действие сохранено; доставка уведомления пока не подтверждена", "action": "Не повторяй запись. Сообщи пользователю, что статус уведомления второй стороне пока неизвестен."})
		}
		return toolError(fmt.Errorf("%w: %w", domain.ErrSavedButUndelivered, deliveryErr))
	})
	if err != nil {
		turn.blocked = true
		if result != "" {
			return result
		}
		return toolError(err)
	}
	return result
}

func (a *Agent) previousUpdate(ctx context.Context, userID int64) (string, error) {
	if a.effects == nil || domain.UpdateKey(ctx) == "" {
		return "", nil
	}
	results, err := a.effects.PreviousEffects(ctx, userID, domain.UpdateKey(ctx))
	if err != nil {
		return "", err
	}
	if len(results) == 0 {
		return "", nil
	}
	var lines []string
	for _, result := range results {
		object := resultObject(result)
		if object == nil || object["needs_confirmation"] == true || object["needs_currency"] == true {
			continue
		}
		if object["transfer"] != nil && object["deleted"] != true {
			var transfer recordedTransfer
			if json.Unmarshal([]byte(result), &transfer) == nil && transfer.Transfer.ID > 0 {
				lines = append(lines, transferResultText(transfer))
			}
			continue
		}
		if object["transfer_duplicate"] == true {
			continue
		}
		records := recordsIn(object)
		if len(records) == 0 {
			records = []map[string]any{object}
		}
		for _, record := range records {
			line := describeWrite("Ранее выполнено", record)
			runes := []rune(line)
			if len(runes) > 180 {
				line = string(runes[:180]) + "…"
			}
			lines = append(lines, line)
		}
	}
	reply := "Это сообщение уже обрабатывалось. Повторные записи не создавал."
	if len(lines) > 0 {
		reply += "\n" + strings.Join(lines[:min(len(lines), 8)], "\n")
	} else {
		reply += " Сохранение по нему не подтверждено."
	}
	reply += "\nПроверь записи. Если запрос был выполнен не полностью, пришли только оставшуюся часть новым сообщением."
	return withoutIDs(fixAmounts(humanize(reply))), nil
}
