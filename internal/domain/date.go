package domain

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

const DateLayout = "2006-01-02"

type Date struct{ time.Time }

func (d Date) String() string { return d.Format(DateLayout) }

func (d Date) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.Format(DateLayout))
}

func (d *Date) UnmarshalJSON(raw []byte) error {
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return err
	}
	if len(text) > len(DateLayout) {
		text = text[:len(DateLayout)]
	}
	parsed, err := time.Parse(DateLayout, text)
	if err != nil {
		return fmt.Errorf("%w: дата должна быть в формате YYYY-MM-DD", ErrValidation)
	}
	d.Time = parsed
	return nil
}

func (d *Date) Scan(src any) error {
	switch value := src.(type) {
	case time.Time:
		d.Time = value
	case nil:
		d.Time = time.Time{}
	default:
		return fmt.Errorf("дата: неподдерживаемый тип %T", src)
	}
	return nil
}

func (d Date) Value() (driver.Value, error) { return d.Time, nil }
