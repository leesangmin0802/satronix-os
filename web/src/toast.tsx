import { createContext, useCallback, useContext, useMemo, useRef, useState, type ReactNode } from "react";
import { CheckCircle2, CircleAlert, Info, X } from "lucide-react";
import { Button } from "./components/ui/button";
import { ko } from "./messages";

export type ToastVariant = "success" | "error" | "info";

type ToastItem = {
  id: number;
  variant: ToastVariant;
  message: string;
};

type ToastContextValue = {
  show: (message: string, variant?: ToastVariant) => void;
  success: (message: string) => void;
  error: (message: string) => void;
  info: (message: string) => void;
};

const noop = () => {};
const fallbackToast: ToastContextValue = { show: noop, success: noop, error: noop, info: noop };
const ToastContext = createContext<ToastContextValue>(fallbackToast);

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([]);
  const nextId = useRef(1);

  const dismiss = useCallback((id: number) => {
    setItems((prev) => prev.filter((item) => item.id !== id));
  }, []);

  const show = useCallback((message: string, variant: ToastVariant = "info") => {
    const id = nextId.current++;
    setItems((prev) => [...prev.slice(-3), { id, variant, message }]);
    if (typeof window !== "undefined") {
      window.setTimeout(() => dismiss(id), variant === "error" ? 5500 : 3800);
    }
  }, [dismiss]);

  const value = useMemo<ToastContextValue>(() => ({
    show,
    success: (message) => show(message, "success"),
    error: (message) => show(message, "error"),
    info: (message) => show(message, "info"),
  }), [show]);

  return (
    <ToastContext.Provider value={value}>
      {children}
      {items.length > 0 && (
        <div className="toast-viewport" role="status" aria-live="polite">
          {items.map((item) => {
            const Icon = item.variant === "success" ? CheckCircle2 : item.variant === "error" ? CircleAlert : Info;
            return (
              <div key={item.id} className={`toast-item toast-${item.variant}`}>
                <Icon size={16} className="toast-icon" aria-hidden="true" />
                <span className="toast-message">{item.message}</span>
                <Button type="button" variant="ghost" size="icon-sm" className="toast-close" aria-label={ko.close} onClick={() => dismiss(item.id)}>
                  <X size={14} />
                </Button>
              </div>
            );
          })}
        </div>
      )}
    </ToastContext.Provider>
  );
}

export function useToast(): ToastContextValue {
  return useContext(ToastContext);
}
