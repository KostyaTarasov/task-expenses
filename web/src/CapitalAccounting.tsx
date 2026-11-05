import { formatMoney } from './Entries'
import type { NetWorth } from './types'

export function CapitalAccounting({ worth }: { worth: NetWorth }) {
  return (
    <details className="capital-accounting">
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
  )
}
