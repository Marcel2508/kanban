/** A row of buttons choosing one value (filters, modes); the chosen one is pressed. */
export function Segmented<T extends string>({ value, options, onChange, ariaLabel, className = '' }: {
  value: T
  options: { value: T; label: string; className?: string }[]
  onChange: (v: T) => void
  ariaLabel: string
  className?: string
}) {
  return (
    <div className={`segmented ${className}`} role="group" aria-label={ariaLabel}>
      {options.map((o) => (
        <button key={o.value} type="button" className={`${value === o.value ? 'on' : ''} ${o.className ?? ''}`} aria-pressed={value === o.value} onClick={() => onChange(o.value)}>
          {o.label}
        </button>
      ))}
    </div>
  )
}
