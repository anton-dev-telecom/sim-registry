/**
 * Диалог редактирования учётной записи.
 */

import type { Catalog, D } from "../../domain/types";
import { Dialog } from "../../components/Dialog";
import { Do } from "../../components/Do";

/**
 * Диалог логина, роли, подразделения, пароля и двухфакторной защиты.
 */
export function UserDialog({
  value: u,
  onChange: U,
  roles,
  catalog,
  ldap,
  passwordMin,
  close,
  onSave,
}: {
  value: D;
  onChange: (value: D) => void;
  roles: D[];
  catalog: Catalog | null;
  ldap?: boolean;
  passwordMin: number;
  close: () => void;
  onSave: (value: D) => Promise<void>;
}) {
  return (
    <Dialog title="Учётная запись" small close={close}>
      <label>
        Логин
        <input
          value={u.login}
          disabled={u.existing}
          onChange={(e) => U({ ...u, login: e.target.value })}
        />
      </label>
      <label>
        Роль
        <select
          value={u.role}
          onChange={(e) => U({ ...u, role: e.target.value })}
        >
          {roles.map((r: D) => (
            <option key={r.name}>{r.name}</option>
          ))}
        </select>
      </label>
      <label>
        Подразделение
        <select
          value={u.dept || ""}
          onChange={(e) => U({ ...u, dept: e.target.value })}
        >
          <option value="">Все подразделения</option>
          {catalog?.[11].map((r: D) => (
            <option key={r.name}>{r.name}</option>
          ))}
        </select>
      </label>
      {ldap && (
        <label className="inline">
          <input
            type="checkbox"
            checked={!!u.directory}
            onChange={(e) => U({ ...u, directory: e.target.checked })}
          />
          Доменная учётная запись
        </label>
      )}
      {!u.directory && (
        <label>
          Пароль · от {passwordMin} символов
          <input
            type="password"
            autoComplete="new-password"
            placeholder={u.existing ? "Оставьте пустым для сохранения" : ""}
            onChange={(e) => U({ ...u, password: e.target.value })}
          />
        </label>
      )}
      <label className="inline">
        <input
          type="checkbox"
          checked={u.enabled}
          onChange={(e) => U({ ...u, enabled: e.target.checked })}
        />
        Вход разрешён
      </label>
      {u.otp && (
        <label className="inline">
          <input
            type="checkbox"
            onChange={(e) => U({ ...u, reset: e.target.checked })}
          />
          Сбросить второй фактор
        </label>
      )}
      <Do
        primary
        task={async () => {
          await onSave(u);
        }}
      >
        Сохранить
      </Do>
    </Dialog>
  );
}
