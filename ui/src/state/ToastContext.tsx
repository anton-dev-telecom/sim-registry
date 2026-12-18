/**
 * Контекст всплывающих уведомлений и ошибок.
 */

import {
  createContext,
  ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { AlertCircle, Check } from "lucide-react";

/**
 * Функции контекста уведомлений.
 */
type ToastContextValue = {
  notify: (t: string, err?: boolean) => void;
  reportError: (e: unknown) => void;
};

const ToastContext = createContext<ToastContextValue | null>(null);

/**
 * Провайдер всплывающих уведомлений с таймером скрытия.
 */
export function ToastProvider({ children }: { children: ReactNode }) {
  const [msg, setMsg] = useState<{ t: string; err: boolean } | null>(null);
  const timer = useRef<number>(0);
  /**
   * Скрывает текущее уведомление и отменяет таймер.
   */
  const hide = useCallback(() => {
    clearTimeout(timer.current);
    setMsg(null);
  }, []);
  /**
   * Показывает уведомление. Ошибка остаётся дольше обычного сообщения.
   */
  const notify = useCallback((t: string, err = false) => {
    clearTimeout(timer.current);
    setMsg({ t, err });
    timer.current = window.setTimeout(() => setMsg(null), err ? 7000 : 3300);
  }, []);
  useEffect(() => () => clearTimeout(timer.current), []);
  /**
   * Показывает ошибку. В открытом диалоге использует alert.
   */
  const reportError = useCallback(
    (e: unknown) => {
      const message = e instanceof Error ? e.message : "";
      if (document.querySelector("dialog[open]")) {
        alert(message);
        return;
      }
      notify(message || "Нет подключения к серверу", true);
    },
    [notify],
  );
  const value = useMemo(
    () => ({ notify, reportError }),
    [notify, reportError],
  );
  return (
    <ToastContext.Provider value={value}>
      {children}
      {msg && (
        <div
          onClick={hide}
          className={"toast " + (msg.err ? "error" : "")}
        >
          {msg.err ? <AlertCircle /> : <Check />}
          {msg.t}
        </div>
      )}
    </ToastContext.Provider>
  );
}

/**
 * Возвращает контекст уведомлений.
 * @returns Функции показа сообщений и ошибок.
 * @throws Error если хук вызван вне ToastProvider.
 */
export function useToast() {
  const context = useContext(ToastContext);
  if (!context) throw new Error("useToast must be used within ToastProvider");
  return context;
}
