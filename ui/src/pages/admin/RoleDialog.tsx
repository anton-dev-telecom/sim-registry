/**
 * Диалог редактирования роли.
 */

import type { D } from "../../domain/types";
import { perms } from "../../domain/permissions";
import { Dialog } from "../../components/Dialog";
import { Do } from "../../components/Do";

/**
 * Диалог названия роли и набора прав.
 */
export function RoleDialog({
  value: role,
  onChange: L,
  close,
  onSave,
}: {
  value: D;
  onChange: (value: D) => void;
  close: () => void;
  onSave: (value: D) => Promise<void>;
}) {
  return (
    <Dialog title="Права роли" small close={close}>
      <label>
        Название
        <input
          value={role.name}
          disabled={role.existing}
          onChange={(e) => L({ ...role, name: e.target.value })}
        />
      </label>
      <p>Просмотр доступен всем ролям.</p>
      {Object.keys(perms).map((k) => (
        <label key={k} className="inline">
          <input
            type="checkbox"
            checked={role.rights.includes(k)}
            onChange={(e) =>
              L({
                ...role,
                rights: e.target.checked
                  ? [...role.rights, k]
                  : role.rights.filter((a: string) => a !== k),
              })
            }
          />
          {perms[k]}
        </label>
      ))}
      <Do
        primary
        task={async () => {
          await onSave(role);
        }}
      >
        Сохранить
      </Do>
    </Dialog>
  );
}
