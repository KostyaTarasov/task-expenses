import type { AccountBalance, InputCurrencyResponse } from './types'

type AccountLike = Pick<AccountBalance, 'id' | 'user_id' | 'currency' | 'archived'>

export function accountCurrencyMatches(accountCurrency: string, targetCurrency: string): boolean {
  return accountCurrency === targetCurrency || (targetCurrency === 'USD' && accountCurrency === 'USDT')
}

export function isEligibleDefaultAccount(account: AccountLike, userID: string): boolean {
  const owner = Number(userID)
  return Boolean(userID) && Number.isFinite(owner) && account.user_id === owner && !account.archived
}

export function isDefaultAccount(
  account: AccountLike,
  setting: InputCurrencyResponse | undefined,
  userID: string,
  allAccounts: AccountLike[],
): boolean {
  if (!setting || !isEligibleDefaultAccount(account, userID)) return false
  if (setting.account_id !== null && setting.account_id !== undefined) {
    return account.id === setting.account_id
  }
  if (setting.currency === 'RUB') {
    return account.id === 0
  }
  if (setting.currency) {
    const matching = allAccounts.filter(
      item => isEligibleDefaultAccount(item, userID) && accountCurrencyMatches(item.currency, setting.currency),
    )
    return matching.length === 1 && matching[0].id === account.id
  }
  return false
}

export function initialEntryAccountID(
  options: Pick<AccountBalance, 'id' | 'currency' | 'archived'>[],
  setting: InputCurrencyResponse | undefined,
): number {
  if (!setting) return 0
  const active = options.filter(option => !option.archived)
  if (setting.account_id !== null && setting.account_id !== undefined) {
    return active.some(option => option.id === setting.account_id) ? setting.account_id : 0
  }
  const currency = setting.currency
  if (currency && currency !== 'RUB') {
    const matching = active.filter(option => accountCurrencyMatches(option.currency, currency))
    if (matching.length === 1) return matching[0].id
  }
  return 0
}
