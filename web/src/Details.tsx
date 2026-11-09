export function Details({ rows }: { rows: [string, string][] }) {
  return (
    <dl className="details">
      {rows.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}
    </dl>
  )
}
