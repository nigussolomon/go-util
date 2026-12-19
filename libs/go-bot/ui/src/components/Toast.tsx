import { createContext, useCallback, useContext, useState, type ReactNode } from 'react'
import { AlertCircle, CheckCircle2, Info } from 'lucide-react'

type ToastKind = 'success' | 'error' | 'info'

interface ToastItem {
  id: number
  kind: ToastKind
  message: string
}

const ToastContext = createContext<{ notify: (message: string, kind?: ToastKind) => void }>({
  notify: () => {},
})

let nextToastId = 1

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([])

  const notify = useCallback((message: string, kind: ToastKind = 'info') => {
    const id = nextToastId++
    setItems((prev) => [...prev.slice(-3), { id, kind, message }])
    window.setTimeout(() => setItems((prev) => prev.filter((item) => item.id !== id)), 3500)
  }, [])

  return (
    <ToastContext.Provider value={{ notify }}>
      {children}
      {items.length > 0 && (
        <div className="toast-stack" role="status" aria-live="polite">
          {items.map((item) => (
            <div key={item.id} className={`toast ${item.kind}`}>
              {item.kind === 'success' ? <CheckCircle2 size={15} /> : item.kind === 'error' ? <AlertCircle size={15} /> : <Info size={15} />}
              <span>{item.message}</span>
            </div>
          ))}
        </div>
      )}
    </ToastContext.Provider>
  )
}

export function useToast() {
  return useContext(ToastContext)
}
