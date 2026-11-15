export function OperationCurrencySelect({ currency, currencies, onChange }: { currency: string; currencies: string[]; onChange: (value: string) => void }) {
  if (currencies.length === 1) return <span className="hint">{currency}</span>
  return <select className="chip-select ops-currency" aria-label="Валюта отображения" title="Валюта отображения" value={currency} onChange={event => onChange(event.target.value)}>{currencies.map(code => <option key={code} value={code}>{code}</option>)}</select>
}
