/**
 * Кнопка выполнения асинхронного действия.
 */

import { ReactNode, useState } from "react";
import { useToast } from "../state/ToastContext";

/**
 * Кнопка действия. Показывает занятость и выводит ошибки уведомлением.
 */
export function Do({
  task,
  children,
  primary = false,
  disabled = false,
}: {
  task: () => unknown;
  children: ReactNode;
  primary?: boolean;
  disabled?: boolean;
}) {
  const { reportError } = useToast();
  const [busy, set] = useState(false);
  return (
    <button
      type="button"
      className={primary ? "primary" : ""}
      disabled={disabled || busy}
      onClick={async () => {
        set(true);
        try {
          await task();
        } catch (e) {
          reportError(e);
        } finally {
          set(false);
        }
      }}
    >
      {busy ? "Выполняется…" : children}
    </button>
  );
}
