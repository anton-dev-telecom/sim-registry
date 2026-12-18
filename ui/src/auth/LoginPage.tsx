/**
 * Форма входа в систему.
 */

import { useState, FormEvent } from "react";
import { ChevronRight } from "lucide-react";
import { useToast } from "../state/ToastContext";
import { login } from "../api/auth";
import { Brand } from "../components/Brand";

/**
 * Страница входа. Запрашивает одноразовый код при включённой защите.
 */
export function LoginPage({ reload }: { reload: () => void }) {
  const { reportError } = useToast();
  const [otp, set] = useState(false),
    [busy, wait] = useState(false);
  /**
   * Отправляет данные формы. При challenge показывает поле кода.
   */
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    wait(true);
    try {
      const d = await login(e.currentTarget);
      if (d.challenge) set(true);
      else reload();
    } catch (e) {
      reportError(e);
    } finally {
      wait(false);
    }
  }
  return (
    <div className="login">
      <form onSubmit={submit}>
        <Brand />
        <h1>Вход в систему</h1>
        <label>
          Логин
          <input name="login" autoFocus autoComplete="username" required />
        </label>
        <label>
          Пароль
          <input
            name="password"
            type="password"
            autoComplete="current-password"
            required
          />
        </label>
        {otp && (
          <label>
            Код из приложения
            <input
              autoComplete="one-time-code"
              name="code"
              pattern="[0-9]{6}"
              autoFocus
              required
            />
          </label>
        )}
        <button disabled={busy} className="primary">
          {busy ? "Проверка…" : "Войти"} <ChevronRight />
        </button>
      </form>
    </div>
  );
}
