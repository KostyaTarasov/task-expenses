import { t } from './i18n.ts'
export function OperationCurrencySelect({ currency, currencies, onChange }: { currency: string; currencies: string[]; onChange: (value: string) => void }) {
  if (currencies.length <= 1) return null
  return <div className="ops-display-field">
    <span className="ops-control-caption" aria-hidden="true">{t('Валюта')}</span>
    <span className="ops-currency-field">
      <select className="ops-currency" aria-label={t('Валюта отображения')} title={t('Валюта отображения')} value={currency} onChange={event => onChange(event.target.value)}>
        {currencies.map(code => <option key={code} value={code}>{code}</option>)}
      </select>
      <span className="ops-filter-caret" aria-hidden="true" />
    </span>
  </div>
}
