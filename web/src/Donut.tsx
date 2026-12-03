import { formatMoney } from './format'
import { t } from './i18n.ts'
import type { Slice } from './Entries'

const radius = 80
const circumference = 2 * Math.PI * radius

export function Donut({ slices, total, active, onSelect, currency }: { slices: Slice[]; total: number; active: string; onSelect: (key: string) => void; currency: string }) {
  const gap = slices.length > 1 ? 2 : 0
  let start = 0
  return (
    <svg className="donut" viewBox="-125 -125 250 250" role="img" aria-label={slices.map(slice => `${slice.label}: ${formatMoney(slice.amount, currency)}`).join(', ') || t('Нет операций')}>
      {!slices.length && <circle className="donut-empty" r={radius} />}
      {slices.map(slice => {
        const share = total ? slice.amount / total : 0
        const length = share * circumference
        const angle = ((start + length / 2) / circumference) * 2 * Math.PI - Math.PI / 2
        const offset = start
        start += length
        return (
          <g key={slice.key} className={`donut-slice${active && active !== slice.key ? ' dim' : ''}`} onClick={() => onSelect(slice.key)}>
            <title>{`${slice.label}: ${formatMoney(slice.amount, currency)}`}</title>
            <circle r={radius} stroke={slice.color} strokeDasharray={`${Math.max(length - gap, 0.5)} ${circumference}`} strokeDashoffset={-offset} transform="rotate(-90)" />
            {slices.length > 1 && share >= 0.04 && <text x={Math.cos(angle) * (radius + 30)} y={Math.sin(angle) * (radius + 30)}>{Math.round(share * 100)}%</text>}
          </g>
        )
      })}
    </svg>
  )
}
