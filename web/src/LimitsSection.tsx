import { t } from './i18n.ts'
import { useEffect, useState } from 'react'
import { api } from './api'
import { LimitSettings } from './LimitSettings'
import { NavigationIcon } from './BottomNavigation'
import { SummaryPlaceholder, WorkspaceSection } from './WorkspaceSections'
import type { OperationSectionID } from './navigation'
import type { CategoryLimitStatuses } from './types'

type Props = {
  userID: string
  currencies: string[]
  open: boolean
  onToggle: (id: OperationSectionID) => void
  onChanged: () => void
}

export function LimitsSection({ userID, currencies, open, onToggle, onChanged }: Props) {
  const [statuses, setStatuses] = useState<CategoryLimitStatuses | null | undefined>()
  const [revision, setRevision] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    api.limitStatuses(controller.signal)
      .then(value => { if (!controller.signal.aborted) setStatuses(value) })
      .catch(() => { if (!controller.signal.aborted) setStatuses(null) })
    return () => controller.abort()
  }, [revision])

  const count = statuses?.items.length ?? 0
  const amount = statuses === undefined ? <SummaryPlaceholder />
    : statuses === null ? '—'
    : count ? count
    : <span role="img" aria-label={t('Лимиты не заданы')} title={t('Лимиты не заданы')}>∞</span>

  return <WorkspaceSection group="operations" id="limits" title={t('Лимиты')} description={t('Месячные лимиты по категориям')} icon={<NavigationIcon name="limits" />} amount={amount} open={open} onToggle={onToggle}>
    {open && <LimitSettings userID={userID} currencies={currencies} onChanged={() => { setRevision(value => value + 1); onChanged() }} />}
  </WorkspaceSection>
}
