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

type ToastContextValue = {
  notify: (t: string, err?: boolean) => void;
  reportError: (e: unknown) => void;
};

const ToastContext = createContext<ToastContextValue | null>(null);

export function ToastProvider({ children }: { children: ReactNode }) {
  const [msg, setMsg] = useState<{ t: string; err: boolean } | null>(null);
  const timer = useRef<number>(0);
  const hide = useCallback(() => {
    clearTimeout(timer.current);
    setMsg(null);
  }, []);
  const notify = useCallback((t: string, err = false) => {
    clearTimeout(timer.current);
    setMsg({ t, err });
    timer.current = window.setTimeout(() => setMsg(null), err ? 7000 : 3300);
  }, []);
  useEffect(() => () => clearTimeout(timer.current), []);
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

export function useToast() {
  const context = useContext(ToastContext);
  if (!context) throw new Error("useToast must be used within ToastProvider");
  return context;
}
