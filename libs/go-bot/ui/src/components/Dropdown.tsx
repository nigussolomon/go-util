import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import { Check, ChevronDown } from 'lucide-react'

export interface DropdownOption {
  value: string
  label: string
}

interface Props {
  label?: string
  value: string
  onChange: (value: string) => void
  options: Array<string | DropdownOption>
  help?: string
  ariaLabel?: string
  className?: string
}

function normalize(options: Array<string | DropdownOption>): DropdownOption[] {
  return options.map((o) =>
    typeof o === 'string' ? { value: o, label: o === '' ? '— none —' : o } : o,
  )
}

export default function Dropdown({
  label, value, onChange, options, help, ariaLabel, className = '',
}: Props) {
  const idBase = useId()
  const items = normalize(options)
  const selectedIndex = Math.max(0, items.findIndex((o) => o.value === value))
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(selectedIndex)
  const rootRef = useRef<HTMLDivElement | null>(null)
  const triggerRef = useRef<HTMLButtonElement | null>(null)
  const menuRef = useRef<HTMLUListElement | null>(null)

  useEffect(() => {
    if (!open) return
    const onPointer = (event: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(event.target as Node)) setOpen(false)
    }
    const onKey = (event: globalThis.KeyboardEvent) => {
      if (event.key === 'Escape') {
        setOpen(false)
        triggerRef.current?.focus()
      }
    }
    document.addEventListener('mousedown', onPointer)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('mousedown', onPointer)
      document.removeEventListener('keydown', onKey)
    }
  }, [open])

  useEffect(() => {
    if (open) menuRef.current?.focus()
  }, [open])

  function openMenu() {
    setActive(selectedIndex)
    setOpen(true)
  }

  function choose(index: number) {
    const item = items[index]
    if (item) onChange(item.value)
    setOpen(false)
    triggerRef.current?.focus()
  }

  function onTriggerKey(event: KeyboardEvent<HTMLButtonElement>) {
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp' || event.key === 'Enter' || event.key === ' ') {
      event.preventDefault()
      openMenu()
    }
  }

  function onMenuKey(event: KeyboardEvent<HTMLUListElement>) {
    if (event.key === 'ArrowDown') {
      event.preventDefault()
      setActive((i) => Math.min(i + 1, items.length - 1))
    } else if (event.key === 'ArrowUp') {
      event.preventDefault()
      setActive((i) => Math.max(i - 1, 0))
    } else if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault()
      choose(active)
    } else if (event.key === 'Tab') {
      setOpen(false)
    }
  }

  const current = items[selectedIndex]

  return (
    <div className={`dd ${className}`} ref={rootRef}>
      {label && <span className="dd-label">{label}</span>}
      <button
        ref={triggerRef}
        type="button"
        className="dd-trigger"
        aria-label={ariaLabel}
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={() => (open ? setOpen(false) : openMenu())}
        onKeyDown={onTriggerKey}
      >
        <span className="dd-value">{current?.label ?? '—'}</span>
        <ChevronDown size={14} className="dd-chevron" aria-hidden="true" />
      </button>
      {open && (
        <ul
          ref={menuRef}
          className="dd-menu"
          role="listbox"
          tabIndex={-1}
          aria-label={ariaLabel ?? label}
          aria-activedescendant={`${idBase}-opt-${active}`}
          onKeyDown={onMenuKey}
        >
          {items.map((item, i) => {
            const isSelected = item.value === value
            return (
              <li
                key={item.value}
                id={`${idBase}-opt-${i}`}
                role="option"
                aria-selected={isSelected}
                className={i === active ? 'active' : ''}
                onMouseEnter={() => setActive(i)}
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => choose(i)}
              >
                <span className="truncate">{item.label}</span>
                {isSelected && <Check size={13} aria-hidden="true" />}
              </li>
            )
          })}
        </ul>
      )}
      {help && <small className="dd-help">{help}</small>}
    </div>
  )
}
