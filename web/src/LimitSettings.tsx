import { t } from './i18n.ts'
import { useEffect, useState } from 'react'
import { api } from './api'
import { capitalize } from './date'
import { LimitEditor } from './LimitEditor'
import type { CategoryLimitStatuses } from './types'

export function LimitSettings({ userID, currencies, onChanged }: { userID: string; currencies?: string[]; onChanged: () => void }) {
  const [data, setData] = useState<{ categories: string[]; statuses: CategoryLimitStatuses; defaultCurrency: string }>()
  const [category, setCategory] = useState('')
  const [loadError, setLoadError] = useState(false)
  const [saveError, setSaveError] = useState('')
  const [revision, setRevision] = useState(0)
  useEffect(() => {
    const controller = new AbortController()
    const inputCurrency = userID ? api.inputCurrency(userID).catch(() => ({ currency: '' })) : Promise.resolve({ currency: '' })
    Promise.all([api.categories(), api.limitStatuses(controller.signal), inputCurrency])
      .then(([categories, statuses, input]) => {
        if (!controller.signal.aborted) setData({ categories: categories.items, statuses, defaultCurrency: input.currency || 'RUB' })
      })
      .catch(() => { if (!controller.signal.aborted) setLoadError(true) })
    return () => controller.abort()
  }, [revision, userID])

  const refresh = () => {
    setData(undefined)
    setLoadError(false)
    setRevision(value => value + 1)
  }
  const save = async (amount: string, currency: string) => {
    setSaveError('')
    try {
      await api.setLimit(category, amount, currency)
      refresh()
      onChanged()
    } catch (cause) {
      setSaveError((cause as Error).message)
      throw cause
    }
  }
  const selected = data?.statuses.items.find(item => item.category === category)
  return <div className="limits-settings">
    {loadError && <p className="error" role="alert">
      {t('Не удалось загрузить лимиты.')} <button className="text" onClick={refresh}>{t('Повторить')}</button>
    </p>}
    {!data && !loadError && <p role="status">{t('Загрузка…')}</p>}
    {saveError && <p className="error" role="alert">{saveError}</p>}
    {data && <>
      <label>{data.statuses.items.length ? t('Категория') : t('Задай первый лимит на категорию трат')}
        <select value={category} onChange={event => { setCategory(event.target.value); setSaveError('') }}>
          <option value="">{t('Выбери категорию')}</option>
          {data.categories.map(item => <option key={item} value={item}>{capitalize(t(item))}</option>)}
        </select>
      </label>
      {category && <LimitEditor key={category} spent={selected?.spent ?? 0} spentRub={selected?.spent_rub ?? 0} limit={selected?.limit ?? 0} currency={selected?.currency ?? ''} defaultCurrency={data.defaultCurrency} currencies={currencies} userID={userID} canEdit autoOpen={data.statuses.items.length === 0} onSave={save} />}
    </>}
  </div>
}
