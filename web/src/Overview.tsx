import { useRequestGuard } from './useRequestGuard'
import { useEffect, useState, type FormEvent } from 'react'
import { api, downloadMonth } from './api'
import { canShareFile, saveFile } from './download'
import { inTelegram } from './telegram'
import { BudgetChart } from './BudgetChart'
import { formatMoney } from './Entries'
import { depositEventTitle, upcomingDepositEvents } from './depositDates'
import type { Budget, Deposit, NetWorth, Opening, User } from './types'

type Props = { users: User[]; today: string; onYear: (year: number, userID: string) => void; onInvestments: (userID: string) => void }

function monthRange(month: string) {
  const [year, monthNumber] = month.split('-').map(Number)
  const lastDay = new Date(year, monthNumber, 0).getDate()
  return { from: `${month}-01`, to: `${month}-${String(lastDay).padStart(2, '0')}` }
}

export function Overview({ users, today, onYear, onInvestments }: Props) {
  const [userID, setUserID] = useState('')
  const [month, setMonth] = useState(today.slice(0, 7))
  const [budget, setBudget] = useState<Budget>()
  const [worth, setWorth] = useState<NetWorth>()
  const [deposits, setDeposits] = useState<Deposit[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [exporting, setExporting] = useState(false)
  const [exportFile, setExportFile] = useState<{ month: string; file: File }>()
  const [exportHint, setExportHint] = useState('')

  useEffect(() => {
    setExportFile(undefined)
    setExportHint('')
  }, [month])

  const exportMonth = async () => {
    setError('')
    setExporting(true)
    try {
      if (inTelegram) {
        await api.sendMonthToTelegram(month)
        setExportHint('Файл отправлен в чат с ботом — откройте его там, чтобы сохранить или переслать.')
        return
      }
      if (exportFile?.month === month) {
        const result = await saveFile(exportFile.file)
        if (result === 'shared') setExportHint('Чтобы оставить файл на устройстве, выберите сохранение в системном меню.')
        return
      }
      const file = await downloadMonth(month)
      if (canShareFile(file)) {
        setExportFile({ month, file })
        setExportHint('Файл готов. Нажмите «Сохранить Excel», затем «Сохранить в Файлы» или выберите приложение.')
      } else {
        await saveFile(file)
        setExportHint('Если скачивание не началось, откройте панель в Safari или Chrome через меню браузера Telegram и повторите.')
      }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : 'Не удалось скачать Excel. Попробуйте ещё раз.')
    } finally {
      setExporting(false)
    }
  }

  const beginRequest = useRequestGuard(userID + ':' + month)
  const load = () => {
    const current = beginRequest()
    if (!current()) return
    setLoading(true)
    setError('')
    setDeposits([])
    const { from, to } = monthRange(month)
    Promise.all([
      api.budget(userID, from, to).then(response => { if (current()) setBudget(response) }),
      api.netWorth(userID).then(response => { if (current()) setWorth(response) }),
      api.deposits(userID).then(response => { if (current()) setDeposits(response.items) }),
    ])
      .catch((cause: Error) => { if (current()) setError(cause.message) })
      .finally(() => { if (current()) setLoading(false) })
  }

  useEffect(() => setMonth(today.slice(0, 7)), [today])
  useEffect(load, [userID, month, today])

  const currentDeposits = userID ? deposits.filter(deposit => String(deposit.user_id) === userID) : deposits
  const depositEvents = upcomingDepositEvents(currentDeposits, today)
  const nextDepositEvent = depositEvents[0]

  return (
    <>
      <section className="filters">
        {users.length > 1 && (
          <label>
            Член семьи
            <select value={userID} onChange={event => setUserID(event.target.value)}>
              <option value="">Вся семья</option>
              {users.map(user => (
                <option key={user.telegram_id} value={user.telegram_id}>{user.name || user.telegram_id}</option>
              ))}
            </select>
          </label>
        )}
        <label>
          Месяц бюджета
          <input type="month" required value={month} disabled={exporting} onChange={event => event.target.value && setMonth(event.target.value)} />
        </label>
        <div className="actions push">
          <button className="text" onClick={load} disabled={loading}>Обновить</button>
          <button
            className="text"
            title="Таблица за выбранный месяц только с вашими записями"
            disabled={exporting}
            onClick={exportMonth}
          >
            {exporting ? 'Подготовка…' : exportFile?.month === month ? 'Сохранить Excel' : 'Скачать Excel'}
          </button>
        </div>
      </section>

      {error && <p className="error">{error}</p>}
      {exportHint && <p role="status">{exportHint}</p>}
      {worth?.warning && <p className="error">{worth.warning}</p>}
      {budget?.warning && <p className="error">{budget.warning}</p>}
      {nextDepositEvent && <button type="button" className={`deposit-notice${nextDepositEvent.days <= 1 ? ' urgent' : ''}`} onClick={() => onInvestments(userID)}>
        <span>
          <strong>{depositEventTitle(nextDepositEvent)}</strong>
          <small>{nextDepositEvent.deposit.bank || 'Вклад'}{depositEvents.length > 1 && ` · ещё событий: ${depositEvents.length - 1}`}</small>
        </span>
        <span aria-hidden="true">›</span>
      </button>}
      {loading && !budget && <p>Загрузка…</p>}
      {budget && (
        <>
          <div className="overview-budget-head">
            <h2>Бюджет за месяц</h2>
            {month.slice(0, 4) >= '2000' && month.slice(0, 4) <= today.slice(0, 4) && <button className="text" onClick={() => onYear(Number(month.slice(0, 4)), userID)}>Весь {month.slice(0, 4)} год →</button>}
          </div>
          <section className="cards">
            <div className="card">
              <span>Получено</span>
              <strong>{formatMoney(budget.income_amount)}</strong>
            </div>
            <div className="card">
              <span>Потрачено</span>
              <strong>{formatMoney(budget.expense_amount)}</strong>
            </div>
            <div className="card">
              <span>Накоплено</span>
              <strong className={budget.saved < 0 ? 'loss' : 'profit'}>{formatMoney(budget.saved)}</strong>
              <small>
                получено − потрачено
                {budget.income_amount > 0 && `, ${Math.round((budget.saved * 100) / budget.income_amount)}% дохода`}
              </small>
            </div>
            <div className="card">
              <span>Вложено</span>
              <strong>{formatMoney(budget.invested_in_assets + budget.invested_in_deposits)}</strong>
              <small>
                акции {formatMoney(budget.invested_in_stocks)}, крипта {formatMoney(budget.invested_in_crypto)}, вклады {formatMoney(budget.invested_in_deposits)}
                {budget.assets_sold > 0 && `; продано активов на ${formatMoney(budget.assets_sold)}`}
              </small>
            </div>
          </section>
          <BudgetChart userID={userID} />
        </>
      )}
      {loading && budget && !worth && <p>Считаю «Всего денег»…</p>}
      {worth && (
        <>
          <section className="total-card section-title">
            <h2>Всего денег</h2>
            <strong>{formatMoney(worth.total)}</strong>
            <small>Счета, инвестиции, вклады и долги</small>
          </section>

          <section className="cards">
            <div className="card">
              <span>Свободные деньги</span>
              <strong className={worth.free_cash < 0 ? 'loss' : ''}>{formatMoney(worth.free_cash)}</strong>
              <small>На картах и наличными</small>
            </div>
            <div className="card">
              <span>Крипта и акции сейчас</span>
              <strong>{formatMoney(worth.assets_value)}</strong>
              <Delta value={worth.assets_value + worth.assets_sold - worth.invested_in_assets} />
            </div>
            <div className="card">
              <span>Вклады</span>
              <strong>{formatMoney(worth.deposits_value)}</strong>
              <small>С начисленными процентами</small>
            </div>
          </section>

          <details className="overview-details">
            <summary>Подробности учёта</summary>
            <div className="table-wrap breakdown">
              <table>
                <tbody>
                  <tr><td>Стартовые деньги на руках (с новыми деньгами на других счетах)</td><td>{formatMoney(worth.opening_cash)}</td></tr>
                  <tr><td>Доходы за всё время</td><td>{formatMoney(worth.income_amount)}</td></tr>
                  <tr><td>Расходы за всё время</td><td>− {formatMoney(worth.expense_amount)}</td></tr>
                  <tr><td>Вложено в крипту и акции (в рублях на день покупки)</td><td>− {formatMoney(worth.invested_in_assets)}</td></tr>
                  {worth.assets_sold > 0 && <tr><td>Получено от продажи крипты и акций</td><td>+ {formatMoney(worth.assets_sold)}</td></tr>}
                  <tr><td>Вложено во вклады</td><td>− {formatMoney(worth.invested_in_deposits)}</td></tr>
                  {worth.deposit_returned > 0 && <tr><td>Возвращено со вкладов: снятия и тело при закрытии</td><td>+ {formatMoney(worth.deposit_returned)}</td></tr>}
                  <tr><td>Выплачено процентов и получено при закрытии вкладов</td><td>+ {formatMoney(worth.deposit_paid_out)}</td></tr>
                  {worth.debts_cash_shift !== 0 && (
                    <tr>
                      <td>Отдано и получено в долг с начала учёта</td>
                      <td>{worth.debts_cash_shift > 0 ? '+' : '−'} {formatMoney(Math.abs(worth.debts_cash_shift))}</td>
                    </tr>
                  )}
                  {Math.abs(worth.revaluation) >= 1 && (
                    <tr>
                      <td>Переоценка валютных счетов к курсу ЦБ на сегодня</td>
                      <td>{worth.revaluation > 0 ? '+' : '−'} {formatMoney(Math.abs(worth.revaluation))}</td>
                    </tr>
                  )}
                  {worth.debts_owed_to_me !== 0 && <tr><td>Мне должны</td><td>+ {formatMoney(worth.debts_owed_to_me)}</td></tr>}
                  {worth.debts_i_owe !== 0 && <tr><td>Мои долги</td><td>− {formatMoney(worth.debts_i_owe)}</td></tr>}
                </tbody>
              </table>
            </div>
          </details>
          <details className="overview-details">
            <summary>Стартовые накопления</summary>
            <OpeningEditor userID={userID} users={users} today={today} onSaved={load} onError={setError} />
          </details>
        </>
      )}
    </>
  )
}

function Delta({ value }: { value: number }) {
  if (!value) return null
  return <small className={value > 0 ? 'profit' : 'loss'}>{value > 0 ? '+' : ''}{formatMoney(value)} к вложенному</small>
}

type EditorProps = {
  userID: string
  users: User[]
  today: string
  onSaved: () => void
  onError: (message: string) => void
}

function OpeningEditor({ userID, users, today, onSaved, onError }: EditorProps) {
  const [openings, setOpenings] = useState<Opening[]>([])
  const [form, setForm] = useState({ cash: '', started_at: today })

  useEffect(() => {
    api.openings(userID)
      .then(response => {
        setOpenings(response.items)
        const own = response.items[0]
        if (userID && own) setForm({ cash: own.cash ? String(own.cash) : '', started_at: own.started_at })
      })
      .catch((cause: Error) => onError(cause.message))
  }, [userID])

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    api.setOpening(Number(userID), { cash: form.cash.trim() || '0', started_at: form.started_at })
      .then(onSaved)
      .catch((cause: Error) => onError(cause.message))
  }

  const name = (id: number) => users.find(user => user.telegram_id === id)?.name || String(id)

  return (
    <section className="opening">
      <p className="hint">
        Деньги на картах и наличные, которые были к началу учёта, — они не считаются доходом месяца. Если часть из них
        лежит на отдельном счёте (например, в лари), заведите его во вкладке «Счета»: остаток перенесётся с основного
        счёта и не задвоится. Вклады и
        крипту, которые уже были, добавьте как обычно, но с их настоящей датой до начала учёта: тогда они войдут в
        капитал, но не будут вычитаться из денег на руках и не попадут во «вложено» за месяц.
      </p>
      {userID ? (
        <form className="filters" onSubmit={submit}>
          <label>
            Деньги на руках
            <input inputMode="decimal" placeholder="1000000" value={form.cash} onChange={event => setForm({ ...form, cash: event.target.value })} />
          </label>
          <label>
            Начало учёта
            <input type="date" required max={today} value={form.started_at} onChange={event => setForm({ ...form, started_at: event.target.value })} />
          </label>
          <div className="actions push">
            <button type="submit">Сохранить</button>
          </div>
        </form>
      ) : (
        <div className="table-wrap breakdown">
          <table>
            <tbody>
              {openings.map(opening => (
                <tr key={opening.user_id}>
                  <td>{name(opening.user_id)}, учёт с {opening.started_at}</td>
                  <td>{formatMoney(opening.cash)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <p className="hint pad">Чтобы изменить сумму, выберите члена семьи вверху.</p>
        </div>
      )}
    </section>
  )
}
