/**
 * Диалог смены пароля.
 */

import { useRef } from "react";
import { useAuth } from "../state/AuthContext";
import { useToast } from "../state/ToastContext";
import { changePassword } from "../api/auth";
import { Dialog } from "../components/Dialog";
import { Do } from "../components/Do";

/**
 * Диалог смены пароля. Запрашивает код при включённой двухфакторной защите.
 */
export function PasswordDialog({ close }: { close: () => void }) {
  const { user } = useAuth();
  const { notify } = useToast();
  const f = useRef<HTMLFormElement>(null);
  return (
    <Dialog title="Смена пароля" close={close} small>
      <form ref={f} onSubmit={(e) => e.preventDefault()}>
        <label>
          Текущий пароль
          <input name="current" type="password" />
        </label>
        <label>
          Новый пароль · от {user.Min} символов
          <input name="password" type="password" />
        </label>
        {user.OTP && (
          <label>
            Код подтверждения
            <input name="code" />
          </label>
        )}
        <Do
          primary
          task={async () => {
            await changePassword(f.current!);
            close();
            notify("Пароль изменён");
          }}
        >
          Сохранить
        </Do>
      </form>
    </Dialog>
  );
}
