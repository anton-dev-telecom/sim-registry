/**
 * Форма первичной настройки для создания первого администратора.
 */

import { useState, FormEvent } from "react";
import { ChevronRight } from "lucide-react";
import { useToast } from "../state/ToastContext";
import { createInitialAdmin } from "../api/setup";
import { Brand } from "../components/Brand";

/**
 * Страница первичной настройки. После создания администратора перезагружает страницу.
 * @param passwordMin - Минимальная длина пароля из настроек сервера.
 */
export function SetupPage({ passwordMin }: { passwordMin?: number }) {
  const { reportError } = useToast();
  const [busy, wait] = useState(false);

  /**
   * Проверяет совпадение паролей и отправляет данные первичной настройки.
   */
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const data = new FormData(e.currentTarget);
    const login = String(data.get("login") ?? "");
    const password = String(data.get("password") ?? "");
    const confirm = String(data.get("confirm") ?? "");
    if (password !== confirm) {
      reportError(new Error("Пароли не совпадают"));
      return;
    }
    wait(true);
    try {
      await createInitialAdmin(login, password);
      window.location.reload();
    } catch (err) {
      reportError(err);
    } finally {
      wait(false);
    }
  }

  return (
    <div className="login">
      <form onSubmit={submit}>
        <Brand />
        <h1>Первичная настройка</h1>
        {passwordMin ? (
          <small>Пароль — не менее {passwordMin} символов</small>
        ) : null}
        <label>
          Логин
          <input name="login" autoFocus autoComplete="username" required />
        </label>
        <label>
          Пароль
          <input
            name="password"
            type="password"
            autoComplete="new-password"
            required
          />
        </label>
        <label>
          Повторите пароль
          <input name="confirm" type="password" autoComplete="new-password" />
        </label>
        <button type="submit" disabled={busy} className="primary">
          {busy ? "Создание…" : "Создать администратора"} <ChevronRight />
        </button>
      </form>
    </div>
  );
}
