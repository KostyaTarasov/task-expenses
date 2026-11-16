import { useEffect, useState } from 'react'
import { api } from './api'
import { capitalize } from './date'
import { LimitEditor } from './LimitEditor'
import { ModalHeading } from './ModalHeading'
import type { CategoryLimitStatuses } from './types'
import { useModalFocus } from './useModalFocus'

export function LimitSettings({ userID, currencies, onClose, onChanged }: { userID: string; currencies?: string[]; onClose: () => void; onChanged: () => void }) {
  const dialog = useModalFocus(true, onClose)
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
  return <div className="overlay">
    <section className="modal" role="dialog" aria-modal="true" aria-label="Месячные лимиты" {...dialog}>
      <ModalHeading title="Месячные лимиты" onClose={onClose} />
      {loadError && <p className="error" role="alert">
        Не удалось загрузить лимиты. <button className="text" onClick={refresh}>Повторить</button>
      </p>}
      {!data && !loadError && <p role="status">Загрузка…</p>}
      {saveError && <p className="error" role="alert">{saveError}</p>}
      {data && <>
        <label>Категория
          <select value={category} onChange={event => { setCategory(event.target.value); setSaveError('') }}>
            <option value="">Выбери категорию</option>
            {data.categories.map(item => <option key={item} value={item}>{capitalize(item)}</option>)}
          </select>
        </label>
        {category && <LimitEditor key={category} spent={selected?.spent ?? 0} spentRub={selected?.spent_rub ?? 0} limit={selected?.limit ?? 0} currency={selected?.currency ?? ''} defaultCurrency={data.defaultCurrency} currencies={currencies} userID={userID} canEdit onSave={save} />}
      </>}
    </section>
  </div>
}
