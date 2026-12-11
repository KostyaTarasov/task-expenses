import { locale, t } from './i18n.ts'
import { OperationKey } from './operationKey'
import { useRequestGuard } from './useRequestGuard'
import { useModalFocus } from './useModalFocus'
import { ModalHeading } from './ModalHeading'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { SectionAddButton } from './SectionAddButton'
import { api } from './api'
import { OpeningBalances } from './OpeningBalances'
import { SavingsGoal } from './SavingsGoal'
import { appendTransferPage, type TransferPage } from './transferPages'
import { confirmAction } from './telegram'
import { accountCurrencyMatches, isDefaultAccount, isEligibleDefaultAccount } from './defaultAccount'
import { accountLabel, currencyCodes, formatMoney } from './format'
import type { AccountBalance, AccountList, InputCurrencyResponse, Transfer, User } from './types'

type Props = { users: User[]; today: string; userID: string; revision: number; screenActive: boolean; onRefresh: () => void; onLoaded: (accounts: AccountList | undefined) => void; onSummarySettled: () => void }


export function Accounts({ users, today, userID, revision, screenActive, onRefresh, onLoaded, onSummarySettled }: Props) {
  const [accounts, setAccounts] = useState<AccountList>()
  const [inputCurrency, setInputCurrency] = useState<InputCurrencyResponse>()
  const [inputCurrencyError, setInputCurrencyError] = useState('')
  const [transferState, setTransferState] = useState<TransferPage>()
  const [transferError, setTransferError] = useState('')
  const [moreLoading, setMoreLoading] = useState(false)
  const [moreError, setMoreError] = useState('')
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [modal, setModal] = useState<'account' | 'edit' | 'transfer' | null>(null)
  const [editing, setEditing] = useState<AccountBalance | null>(null)

  const loadKey = `${userID}:${revision}`
  const beginRequest = useRequestGuard(loadKey)
  const transfers = transferState?.key === loadKey ? transferState.items : []
  const transferCount = transferState?.key === loadKey ? transferState.total : 0
  const load = () => {
    const current = beginRequest()
    if (!current()) return
    setLoading(true)
    setError('')
    setInputCurrencyError('')
    setTransferError('')
    setMoreLoading(false)
    setMoreError('')
    const accountsRequest = api.accounts(userID)
      .then(accountResponse => {
        if (!current()) return
        setAccounts(accountResponse)
        onLoaded(accountResponse)
      })
      .catch((cause: Error) => {
        if (!current()) return
        setError(cause.message)
        onLoaded(undefined)
      })
      .finally(() => { if (current()) onSummarySettled() })
    const currencyRequest = userID
      ? api.inputCurrency(userID)
          .then(result => { if (current()) setInputCurrency(result) })
          .catch((cause: Error) => { if (current()) setInputCurrencyError(cause.message) })
      : Promise.resolve()
    const transfersRequest = api.transfers(userID)
      .then(transferResponse => {
        if (!current()) return
        setTransferState({ key: loadKey, items: transferResponse.items, total: transferResponse.total_count, nextOffset: transferResponse.items.length })
      })
      .catch((cause: Error) => { if (current()) setTransferError(cause.message) })
    Promise.allSettled([accountsRequest, currencyRequest, transfersRequest]).then(() => { if (current()) setLoading(false) })
  }

  useEffect(() => {
    setInputCurrency(undefined)
    if (screenActive) load()
  }, [screenActive, userID, revision, onSummarySettled])

  const reloadInputCurrency = () => {
    if (!userID) return
    const current = beginRequest()
    setInputCurrencyError('')
    api.inputCurrency(userID)
      .then(result => { if (current()) setInputCurrency(result) })
      .catch((cause: Error) => { if (current()) setInputCurrencyError(cause.message) })
  }

  const loadMore = () => {
    if (!transferState || transferState.key !== loadKey || moreLoading) return
    const offset = transferState.nextOffset
    const current = beginRequest()
    if (!current()) return
    setMoreLoading(true)
    setMoreError('')
    api.transfers(userID, offset)
      .then(response => {
        if (!current()) return
        setTransferState(previous => {
          if (!previous || previous.key !== loadKey) return previous
          return appendTransferPage(previous, response, offset)
        })
      })
      .catch((cause: Error) => { if (current()) setMoreError(cause.message) })
      .finally(() => { if (current()) setMoreLoading(false) })
  }

  const items = accounts?.items ?? []
  const active = items.filter(account => !account.archived || account.balance !== 0)
  const archived = items.filter(account => account.archived && account.balance === 0)

  const archive = (account: AccountBalance, value: boolean) => {
    api.updateAccount(account.id, { archived: value }).then(onRefresh).catch((cause: Error) => setError(cause.message))
  }

  const remove = async (account: AccountBalance) => {
    if (!await confirmAction(t('Удалить счёт «{name}»? Удалить можно только счёт без операций.', { name: account.name }))) return false
    try {
      await api.removeAccount(account.id)
      onRefresh()
      return true
    } catch (cause) {
      setError((cause as Error).message)
      return false
    }
  }

  const removeTransfer = async (transfer: Transfer) => {
    const hint = transfer.loss ? t(' Курсовая разница по нему тоже удалится.') : ''
    if (!await confirmAction(t('Удалить перевод {from} → {to} от {date}?', { from: transfer.from_name, to: transfer.to_name, date: transfer.made_at }) + hint)) return
    api.removeTransfer(transfer.id).then(onRefresh).catch((cause: Error) => setError(cause.message))
  }

  return (
    <>
      <p className="section-row">
        <SectionAddButton label={t('Добавить счёт')} caption={t('Счёт')} disabled={!users.length} onClick={() => { setEditing(null); setModal('account') }} />
        <button type="button" className="section-add section-add-labelled section-transfer" disabled={!users.length} onClick={() => setModal('transfer')}>
          <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
            <path d="M4 8h16m-4-4 4 4-4 4M20 16H4m4-4-4 4 4 4" />
          </svg>
          {t('Перевод / обмен')}
        </button>
      </p>
      {error && <p className="error">{error}</p>}
      {accounts?.warning && <p className="error">{accounts.warning}</p>}
      {notice && <p className="notice-ok">{notice}</p>}
      {loading && !accounts ? <p>{t('Загрузка…')}</p> : (
        <>
          <section className="cards account-cards">
            {active.map(account => {
              const isDefault = isDefaultAccount(account, inputCurrency, userID, active)
              return (
                <div className="card account" key={`${account.user_id}-${account.id}`}>
                  <span className="account-name capital-list-name" title={account.name}>
                    {account.name}
                    {isDefault && <> <span className="account-default-mark">{t('(по умолчанию)')}</span></>}
                    {account.archived && <> <span className="tag">{t('в архиве')}</span></>}
                  </span>
                  <strong className={`account-balance capital-list-value${account.balance < 0 ? ' loss' : ''}`}>{formatMoney(account.balance, account.currency)}</strong>
                  <div className="account-secondary">
                    {account.currency !== 'RUB' ? (
                      <small className="capital-list-detail">
                      ≈ {account.value_rub === null ? t('— (нет курса)') : formatMoney(account.value_rub)} {account.currency === 'USDT' ? t('по курсу USD (1 USDT ≈ 1 USD)') : t('по курсу ЦБ')}
                      {account.balance !== 0 && account.value_rub !== null && Math.abs(account.value_rub - account.booked_rub) >= 1 && (
                        <> · <span className="reval">{t('переоценка')} <Delta value={account.value_rub - account.booked_rub} /></span></>
                      )}
                      </small>
                    ) : <span aria-hidden="true">&nbsp;</span>}
                  </div>
                  <div className="card-actions account-actions">
                    <button
                      className="text"
                      onClick={() => {
                        setEditing(account)
                        setModal('edit')
                      }}
                    >
                      {t('Изменить')}
                    </button>
                    {account.id !== 0 && (account.archived
                      ? <button className="text" onClick={() => archive(account, false)}>{t('Вернуть')}</button>
                      : null)}
                  </div>
                </div>
              )
            })}
          </section>
          {userID && accounts && <SavingsGoal accounts={active.filter(account => account.user_id === Number(userID) && account.id > 0 && !account.archived)} onSaved={load} />}
          {userID && accounts && (
            <InputCurrencySelect
              userID={userID}
              accounts={active}
              setting={inputCurrency}
              loadError={inputCurrencyError}
              onRetry={reloadInputCurrency}
              onUpdated={setInputCurrency}
              onSaved={load}
            />
          )}
          {active.length <= users.length && (
            <p className="hint">
              {t('Траты и доходы в валюте счёта бот отнесёт к нему автоматически. Перевод можно описать сообщением: «перевёл 100 000 ₽ на TBC, пришло 3 200 лари». Курс и комиссию можно указать отдельно: «по курсу 31,2, комиссия 500».')}
            </p>
          )}
          {!!archived.length && (
            <p className="hint">
              {t('В архиве:')} {archived.map((account, index) => (
                <span key={account.id}>
                  {index > 0 && ', '}
                  {account.name} <button className="text" onClick={() => archive(account, false)}>{t('вернуть')}</button>
                </span>
              ))}
            </p>
          )}

          <OpeningBalances userID={userID} today={today} onSaved={() => { setNotice(t('Стартовые накопления сохранены')); onRefresh() }} onError={setError} />
          <details className="capital-secondary">
          <summary>{t('Переводы и обмен')}{transferCount > 0 && ` · ${transferCount}`}</summary>
          {transferError && <p className="error" role="alert">{transferError} <button type="button" className="text" onClick={load}>{t('Повторить')}</button></p>}
          {transferState?.key !== loadKey && loading ? <p role="status">{t('Загрузка переводов…')}</p> : transferError ? null : !transfers.length ? (
            <p className="empty">{t('Переводов пока нет.')}</p>
          ) : (
            <div className="table-wrap">
              <table className="compact wrap">
                <tbody>
                  {transfers.map(transfer => (
                    <tr key={transfer.id}>
                      <td>
                        <strong>{transfer.from_name} → {transfer.to_name}</strong>
                        <small className="sub">{transfer.made_at}</small>
                        {transfer.comment && <small className="sub">{transfer.comment}</small>}
                        <div className="card-actions">
                          <button className="text danger" onClick={() => removeTransfer(transfer)}>{t('Удалить')}</button>
                        </div>
                      </td>
                      <td className="num">
                        <strong>{formatMoney(transfer.received, transfer.to_currency)}</strong>
                        <small className="sub">{t('списано')} {formatMoney(transfer.amount + transfer.fee, transfer.from_currency)}</small>
                        {transfer.fee > 0 && <small className="sub">{t('в т.ч. комиссия')} {formatMoney(transfer.fee, transfer.from_currency)}</small>}
                        {transfer.rate !== null && <small className="sub">{t('курс')} {transfer.rate.toLocaleString(locale(), { maximumFractionDigits: 6 })}</small>}
                        {transfer.loss !== 0 && (
                          <small className={`sub ${transfer.loss > 0 ? 'loss' : 'profit'}`}>
                            {transfer.loss > 0 ? '−' : '+'}{formatMoney(Math.abs(transfer.loss))} {t('к ЦБ')}
                          </small>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          {moreError && <p className="error">{moreError}</p>}
          {transferState?.key === loadKey && transferState.nextOffset < transferCount && <button type="button" className="text" disabled={moreLoading} onClick={loadMore}>{moreLoading ? t('Загружаю…') : t('Показать ещё')}</button>}
          <p className="hint">
            {t('Разница с курсом ЦБ с учётом комиссии попадёт в бюджет: невыгодный обмен — в «комиссии переводов», выгодный — в «прочее». Сам перевод не считается тратой. Чтобы исправить его, удали перевод и запиши заново.')}
          </p>
          </details>
        </>
      )}

      {modal === 'account' && (
        <AccountModal
          users={users}
          userID={userID}
          today={today}
          onClose={() => setModal(null)}
          onSaved={() => {
            setModal(null)
            onRefresh()
          }}
          onError={setError}
        />
      )}
      {modal === 'edit' && editing && (
        <EditAccountModal
          account={editing}
          isDefault={isDefaultAccount(editing, inputCurrency, userID, active)}
          eligibleForDefault={isEligibleDefaultAccount(editing, userID)}
          onClose={() => setModal(null)}
          onSaved={message => {
            setModal(null)
            setNotice(message)
            onRefresh()
          }}
          onRemove={() => remove(editing)}
        />
      )}
      {modal === 'transfer' && (
        <TransferModal
          users={users}
          userID={userID}
          accounts={items.filter(account => !account.archived)}
          today={today}
          onClose={() => setModal(null)}
          onSaved={message => {
            setModal(null)
            setNotice(message)
            onRefresh()
          }}
          onError={setError}
        />
      )}
    </>
  )
}

type InputCurrencySelectProps = {
  userID: string
  accounts: AccountBalance[]
  setting: InputCurrencyResponse | undefined
  loadError: string
  onRetry: () => void
  onUpdated: (setting: InputCurrencyResponse) => void
  onSaved: () => void
}

function InputCurrencySelect({ userID, accounts, setting, loadError, onRetry, onUpdated, onSaved }: InputCurrencySelectProps) {
  const currency = setting?.currency
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(false)
  const beginRequest = useRequestGuard(userID)

  useEffect(() => {
    setError('')
    setSaved(false)
  }, [userID])

  const change = async (code: string) => {
    if (saving) return
    const current = beginRequest()
    setSaving(true)
    setError('')
    setSaved(false)
    try {
      await api.setInputCurrency(userID, code)
      const result = await api.inputCurrency(userID)
      if (!current()) return
      onUpdated(result)
      setSaved(true)
      onSaved()
    } catch (cause) {
      if (current()) setError((cause as Error).message)
    } finally {
      if (current()) setSaving(false)
    }
  }

  const active = accounts.filter(account => !account.archived && account.user_id === Number(userID))
  const matching = currency ? active.filter(account => accountCurrencyMatches(account.currency, currency)) : []
  const wallet = active.find(account => account.id === setting?.account_id)
  const options = new Set([...currencyCodes, ...active.map(account => (account.currency === 'USDT' ? 'USD' : account.currency))])
  if (currency) options.add(currency)
  const displayError = error || loadError
  return (
    <div className="capital-secondary">
      <label className="input-currency">
        {t('Валюта ввода в боте')}
        <select value={currency ?? ''} disabled={currency === undefined || saving} onChange={event => void change(event.target.value)}>
          <option value="">{setting?.pending ? t('Уточнить при первой записи') : t('Автоматически')}</option>
          {[...options].map(code => <option key={code} value={code}>{code}</option>)}
        </select>
      </label>
      <p className="hint">{t('Для новых сумм без валюты в чате. При смене валюты бот использует подходящий счёт или создаст кошелёк с нулевым остатком. Старые записи останутся на своих счетах.')}</p>
      {currency && currency !== 'RUB' && (
        <p className="hint">{wallet || matching.length === 1
          ? t('Расходы и доходы в {currency} без указания счёта попадут на «{name}».', { currency, name: (wallet ?? matching[0]).name })
          : matching.length > 1
            ? t('Найдено несколько счетов в {currency}. Чтобы выбрать карту по умолчанию, нажми «Изменить» на нужной карточке выше.', { currency })
            : t('Расходы и доходы в {currency} без указания счёта попадут на «Основной» в рублях по курсу на дату операции. Исходная сумма сохранится в {currency}.', { currency })}</p>
      )}
      {currency && currency !== 'RUB' && !wallet && matching.length === 0 &&
        <button type="button" className="text" disabled={saving} onClick={() => void change(currency)}>{t('Подготовить кошелёк в {currency}', { currency })}</button>}
      {saving && <p role="status">{t('Сохранение…')}</p>}
      {saved && <p className="notice-ok" role="status">{t('Валюта сохранена')}</p>}
      {displayError && <p className="error" role="alert">{displayError} {currency === undefined && <button type="button" className="text" onClick={onRetry}>{t('Повторить')}</button>}</p>}
    </div>
  )
}

function Delta({ value }: { value: number }) {
  return <span className={value > 0 ? 'profit' : 'loss'}>{value > 0 ? '+' : '−'}{formatMoney(Math.abs(value))}</span>
}

type AccountModalProps = {
  users: User[]
  userID: string
  today: string
  onClose: () => void
  onSaved: () => void
  onError: (message: string) => void
}

function AccountModal({ users, userID, today, onClose, onSaved, onError }: AccountModalProps) {
  const dialog = useModalFocus(true, onClose)
  const [form, setForm] = useState(() => ({
    user_id: userID || (users[0] ? String(users[0].telegram_id) : ''),
    name: '',
    currency: 'GEL',
    opening_balance: '',
    opened_at: today,
    opening_untracked: false,
  }))

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const fields = {
      name: form.name,
      opening_balance: form.opening_balance.trim() || '0',
      opened_at: form.opened_at,
      opening_untracked: form.opening_untracked,
    }
    api.createAccount({ ...fields, user_id: Number(form.user_id), currency: form.currency.trim().toUpperCase() })
      .then(onSaved)
      .catch((cause: Error) => onError(cause.message))
  }

  return (
    <div className="overlay">
      <form className="modal" role="dialog" aria-modal="true" aria-label={t('Новый счёт')} {...dialog} onSubmit={submit}>
        <ModalHeading title={t('Новый счёт')} onClose={onClose} />
        <label>
          {t('Название')}
          <input required maxLength={40} placeholder={t('TBC лари')} value={form.name} onChange={event => setForm({ ...form, name: event.target.value })} />
        </label>
        <label>
          {t('Валюта')}
          <input
            required
            list="currencies"
            pattern="[A-Za-z]{3}|[Uu][Ss][Dd][Tt]"
            title={t('Например GEL, USD или USDT')}
            value={form.currency}
            onChange={event => setForm({ ...form, currency: event.target.value })}
          />
          <datalist id="currencies">
            {[...currencyCodes, 'USDT'].map(code => <option key={code} value={code} />)}
          </datalist>
        </label>
        <label>
          {t('Остаток на счёте на дату')}
          <input inputMode="decimal" placeholder="0" value={form.opening_balance} onChange={event => setForm({ ...form, opening_balance: event.target.value })} />
        </label>
        <label>
          {t('Дата остатка')}
          <input type="date" required max={today} value={form.opened_at} onChange={event => setForm({ ...form, opened_at: event.target.value })} />
        </label>
        <label className="check">
          <input type="checkbox" checked={form.opening_untracked} onChange={event => setForm({ ...form, opening_untracked: event.target.checked })} />
          {t('Это новые деньги: их не было в стартовых накоплениях и доходах')}
        </label>
        <p className="hint">
          {t('Остаток обычно уже учтён в стартовых накоплениях или доходах — перенос не изменит «Всего денег». Отметь «Это новые деньги» только если сумма раньше нигде не учитывалась: она добавится к стартовым накоплениям. Операции после указанной даты записывай на этот счёт.')}
        </p>
        <div className="actions">
          <button type="submit">{t('Сохранить')}</button>
        </div>
      </form>
    </div>
  )
}

type TransferModalProps = {
  users: User[]
  userID: string
  accounts: AccountBalance[]
  today: string
  onClose: () => void
  onSaved: (message: string) => void
  onError: (message: string) => void
}

function TransferModal({ users, userID, accounts, today, onClose, onSaved, onError }: TransferModalProps) {
  const dialog = useModalFocus(true, onClose)
  const sending = useRef(false)
  const [saving, setSaving] = useState(false)
  const operation = useRef(new OperationKey())
  const [owner] = useState(() => {
    const withAccounts = accounts.find(account => account.id !== 0)
    return userID || String(withAccounts?.user_id ?? users[0]?.telegram_id ?? '')
  })
  const own = accounts.filter(account => String(account.user_id) === owner)
  const [form, setForm] = useState({ from: '0', to: '', amount: '', mode: 'received', received: '', rate: '', fee: '', made_at: today, comment: '' })
  const from = own.find(account => String(account.id) === form.from)
  const to = own.find(account => String(account.id) === form.to)
  const exchange = !!from && !!to && from.currency !== to.currency

  useEffect(() => {
    const first = own.find(account => account.id !== 0)
    setForm(current => ({ ...current, from: '0', to: first ? String(first.id) : '' }))
  }, [owner])

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (sending.current) return
    let key: string
    try { key = operation.current.get() } catch { onError(t('Не удалось подготовить перевод. Открой панель по HTTPS и попробуй снова.')); return }
    sending.current = true
    setSaving(true)
    const payload = {
      user_id: Number(owner),
      from_account_id: Number(form.from),
      to_account_id: Number(form.to),
      amount: form.amount,
      received: exchange && form.mode === 'received' ? form.received : undefined,
      rate: exchange && form.mode === 'rate' ? form.rate : undefined,
      fee: form.fee.trim() || undefined,
      made_at: form.made_at,
      comment: form.comment,
    }
    api.createTransfer({ ...payload, idempotency_key: key })
      .then(result => {
        const { transfer } = result
        let message = t('Записано: {from} → {to}.', { from: formatMoney(transfer.amount + transfer.fee, transfer.from_currency), to: formatMoney(transfer.received, transfer.to_currency) })
        if (result.expense) message += ' ' + t('Разница с курсом ЦБ {amount} добавлена в расходы «комиссии переводов».', { amount: formatMoney(result.expense.amount) })
        if (result.income) message += ' ' + t('Обмен вышел выгоднее ЦБ на {amount} — записано доходом.', { amount: formatMoney(result.income.amount) })
        onSaved(message)
      })
      .catch((cause: Error) => onError(cause.message))
      .finally(() => { sending.current = false; setSaving(false) })
  }

  return (
    <div className="overlay">
      <form className="modal" role="dialog" aria-modal="true" aria-label={t('Перевод или обмен')} {...dialog} onSubmit={submit}>
        <ModalHeading title={t('Перевод или обмен')} onClose={onClose} />
        <label>
          {t('Со счёта')}
          <select value={form.from} onChange={event => setForm({ ...form, from: event.target.value })}>
            {own.map(account => <option key={account.id} value={account.id}>{accountLabel(account)}</option>)}
          </select>
        </label>
        <label>
          {t('На счёт')}
          <select required value={form.to} onChange={event => setForm({ ...form, to: event.target.value })}>
            <option value="" disabled>{t('Выбери')}</option>
            {own.filter(account => String(account.id) !== form.from).map(account => (
              <option key={account.id} value={account.id}>{accountLabel(account)}</option>
            ))}
          </select>
        </label>
        <label>
          {t('Отправлено')}{from && `, ${from.currency}`} {t('(без комиссии)')}
          <input required inputMode="decimal" placeholder="100000" value={form.amount} onChange={event => setForm({ ...form, amount: event.target.value })} />
        </label>
        {exchange && (
          <>
            <div className="segmented">
              <label className="check">
                <input type="radio" checked={form.mode === 'received'} onChange={() => setForm({ ...form, mode: 'received' })} />
                {t('Знаю, сколько пришло')}
              </label>
              <label className="check">
                <input type="radio" checked={form.mode === 'rate'} onChange={() => setForm({ ...form, mode: 'rate' })} />
                {t('Знаю курс обмена')}
              </label>
            </div>
            {form.mode === 'received' ? (
              <label>
                {t('Пришло,')} {to?.currency}
                <input required inputMode="decimal" placeholder="3200" value={form.received} onChange={event => setForm({ ...form, received: event.target.value })} />
              </label>
            ) : (
              <label>
                {t('Курс обмена (можно в любую сторону:')} {from?.currency} {t('за 1')} {to?.currency} {t('или наоборот)')}
                <input required inputMode="decimal" placeholder="31.25" value={form.rate} onChange={event => setForm({ ...form, rate: event.target.value })} />
              </label>
            )}
          </>
        )}
        <label>
          {t('Комиссия')}{from && `, ${from.currency}`} {t('(списана сверху)')}
          <input inputMode="decimal" placeholder="0" value={form.fee} onChange={event => setForm({ ...form, fee: event.target.value })} />
        </label>
        <label>
          {t('Дата')}
          <input type="date" required max={today} value={form.made_at} onChange={event => setForm({ ...form, made_at: event.target.value })} />
        </label>
        <label>
          {t('Комментарий')}
          <input value={form.comment} onChange={event => setForm({ ...form, comment: event.target.value })} />
        </label>
        <p className="hint">{t('Разницу с курсом ЦБ вместе с комиссией сервис посчитает сам и запишет расходом «комиссии переводов».')}</p>
        <div className="actions">
          <button type="submit" disabled={!form.to || saving}>{saving ? t('Сохранение…') : t('Записать')}</button>
        </div>
      </form>
    </div>
  )
}

type AccountSelectProps = {
  accounts: AccountBalance[]
  userID: number
  value: number | null
  onChange: (accountID: number) => void
}

export function AccountSelect({ accounts, userID, value, onChange }: AccountSelectProps) {
  const own = accounts.filter(account => account.user_id === userID && (!account.archived || account.id === value))
  if (own.length <= 1) return <span>{own[0]?.name ?? t('Основной')}</span>
  return (
    <select className="inline" value={value ?? -1} onChange={event => onChange(Number(event.target.value))}>
      {value === -1 && <option value={-1} disabled>{t('разные')}</option>}
      {own.map(account => <option key={account.id} value={account.id}>{accountLabel(account)}</option>)}
    </select>
  )
}

type EditAccountModalProps = {
  account: AccountBalance
  isDefault: boolean
  eligibleForDefault: boolean
  onClose: () => void
  onSaved: (message: string) => void
  onRemove: () => Promise<boolean>
}

function EditAccountModal({ account, isDefault, eligibleForDefault, onClose, onSaved, onRemove }: EditAccountModalProps) {
  const dialog = useModalFocus(true, onClose)
  const sending = useRef(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const main = account.id === 0
  const [name, setName] = useState(account.name)
  const [balance, setBalance] = useState(account.balance.toFixed(2))
  const [fixOpening, setFixOpening] = useState(false)
  const [makeDefault, setMakeDefault] = useState(isDefault)
  const parsed = Number(balance.replace(/\s/g, '').replace(',', '.'))
  const difference = balance.trim() && Number.isFinite(parsed) ? Math.round((parsed - account.balance) * 100) / 100 : 0

  const removeAccount = async () => {
    if (sending.current) return
    sending.current = true
    setSaving(true)
    try {
      if (await onRemove()) onClose()
    } finally {
      sending.current = false
      setSaving(false)
    }
  }

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (sending.current) return
    sending.current = true
    setSaving(true)
    setError('')
    try {
      const messages: string[] = []
      if (!main && name.trim() !== account.name) {
        await api.updateAccount(account.id, { name })
        messages.push(t('Счёт переименован в «{name}».', { name: name.trim() }))
      }
      if (difference !== 0) {
        const result = await api.reconcile({ user_id: account.user_id, account_id: account.id, balance, fix_opening: fixOpening })
        messages.push(t('Остаток «{name}»: {amount}.', { name: result.name, amount: formatMoney(result.after, result.currency) }))
        if (result.opening_fixed) {
          messages.push(main
            ? t('Стартовые накопления изменены на {sign}{amount}, бюджет не изменился.', { sign: result.difference > 0 ? '+' : '−', amount: formatMoney(Math.abs(result.difference), result.currency) })
            : t('Стартовый остаток исправлен на {amount}, бюджет не изменился.', { amount: formatMoney(result.difference, result.currency) }))
        }
        else if (result.expense) messages.push(t('Разница {amount} записана расходом «корректировка остатка».', { amount: formatMoney(-result.difference, result.currency) }))
        else if (result.income) messages.push(t('Разница {amount} записана доходом «корректировка остатка».', { amount: formatMoney(result.difference, result.currency) }))
      }
      if (eligibleForDefault && makeDefault && !isDefault) {
        await api.setDefaultAccount(String(account.user_id), account.id)
        messages.push(t('Счёт «{name}» выбран по умолчанию.', { name: main ? account.name : (name.trim() || account.name) }))
      }
      onSaved(messages.join(' '))
    } catch (cause) {
      setError((cause as Error).message)
    } finally {
      sending.current = false
      setSaving(false)
    }
  }

  return (
    <div className="overlay">
      <form className="modal" role="dialog" aria-modal="true" aria-label={t('Счёт «{name}»', { name: account.name })} {...dialog} onSubmit={submit}>
        <ModalHeading title={t('Счёт «{name}»', { name: account.name })} onClose={onClose} />
        {!main && (
          <label>
            {t('Название')}
            <input required maxLength={40} value={name} onChange={event => setName(event.target.value)} />
          </label>
        )}
        <label>
          {t('Сейчас на счёте,')} {account.currency}
          <input required inputMode="decimal" value={balance} onChange={event => setBalance(event.target.value)} />
        </label>
        {eligibleForDefault && (
          <label className="check">
            <input
              type="checkbox"
              checked={makeDefault}
              disabled={isDefault}
              onChange={event => setMakeDefault(event.target.checked)}
            />
            {isDefault ? t('Выбран по умолчанию для записей в боте') : t('Использовать по умолчанию для записей в боте')}
          </label>
        )}
        {difference !== 0 && (
          <>
            <p className={difference < 0 ? 'loss' : 'profit'}>
              {t('Было')} {formatMoney(account.balance, account.currency)}, {t('разница')} {difference > 0 ? '+' : '−'}{formatMoney(Math.abs(difference), account.currency)}
            </p>
            <div className="segmented">
              <label className="check">
                <input type="radio" checked={!fixOpening} onChange={() => setFixOpening(false)} />
                {t('Были неучтённые траты или доходы — запишется корректировка в бюджет месяца')}
              </label>
              <label className="check">
                <input type="radio" checked={fixOpening} onChange={() => setFixOpening(true)} />
                {main ? t('Я ошибся в стартовых накоплениях — бюджет не изменится') : t('Я ошибся в стартовом остатке — бюджет не изменится')}
              </label>
            </div>
            {main && !fixOpening && <p className="hint">{t('Если стартовые накопления ещё не указывали, разница запишется ими, а не доходом.')}</p>}
          </>
        )}
        {error && <p className="error" role="alert">{error}</p>}
        <div className="actions">
          {!main && <button className="text danger" type="button" disabled={saving} onClick={removeAccount}>{t('Удалить счёт')}</button>}
          <button type="submit" disabled={saving}>{saving ? t('Сохранение…') : t('Сохранить')}</button>
        </div>
      </form>
    </div>
  )
}
