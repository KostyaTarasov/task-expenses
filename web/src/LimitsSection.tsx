import { LimitSettings } from './LimitSettings'
import { NavigationIcon } from './BottomNavigation'
import { WorkspaceSection } from './WorkspaceSections'
import type { OperationSectionID } from './navigation'

type Props = {
  userID: string
  currencies: string[]
  open: boolean
  onToggle: (id: OperationSectionID) => void
  onChanged: () => void
}

export function LimitsSection({ userID, currencies, open, onToggle, onChanged }: Props) {
  return <WorkspaceSection group="operations" id="limits" title="Лимиты" description="Месячные лимиты по категориям" icon={<NavigationIcon name="limits" />} open={open} onToggle={onToggle}>
    {open && <LimitSettings userID={userID} currencies={currencies} onChanged={onChanged} />}
  </WorkspaceSection>
}
