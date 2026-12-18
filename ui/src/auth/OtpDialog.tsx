/**
 * Диалог настройки двухфакторной защиты TOTP.
 */

import { useState } from "react";
import { useAuth } from "../state/AuthContext";
import { useToast } from "../state/ToastContext";
import { saveOtp } from "../api/auth";
import { Dialog } from "../components/Dialog";
import { Do } from "../components/Do";

/**
 * Диалог включения или отключения TOTP. Создаёт случайный секрет Base32.
 */
export function OtpDialog({ close }: { close: () => void }) {
  const { user, refresh } = useAuth();
  const { notify } = useToast();
  const [secret] = useState(() =>
    Array.from(
      crypto.getRandomValues(new Uint8Array(32)),
      (n) => "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"[n % 32],
    ).join(""),
  );
  const [code, C] = useState(""),
    [password, P] = useState("");
  return (
    <Dialog title="Двухфакторная защита" close={close} small>
      {user.OTP ? (
        <p>Для отключения введите текущий пароль и код.</p>
      ) : (
        <>
          <p>
            Добавьте в приложение-аутентификатор ключ для {user.Login}. Выберите
            код по времени, 6 цифр, SHA-1, 30 секунд.
          </p>
          <code>{secret}</code>
        </>
      )}
      <label>
        Пароль
        <input
          type="password"
          value={password}
          onChange={(e) => P(e.target.value)}
        />
      </label>
      <label>
        Одноразовый код
        <input value={code} onChange={(e) => C(e.target.value)} />
      </label>
      <Do
        primary
        task={async () => {
          await saveOtp({ secret, code, password });
          await refresh();
          close();
          notify("Настройки обновлены");
        }}
      >
        {user.OTP ? "Отключить" : "Включить"}
      </Do>
    </Dialog>
  );
}
