/**
 * Управление пользователями, ролями и сеансами.
 */

import { useState as state } from "react";
import { Plus, RefreshCw } from "lucide-react";
import { useData } from "../../hooks/useData";
import type { D } from "../../domain/types";
import { perms } from "../../domain/permissions";
import { useAuth } from "../../state/AuthContext";
import { useToast } from "../../state/ToastContext";
import { deleteSession, getAdmin, saveRole, saveUser } from "../../api/admin";
import { getCatalog } from "../../api/catalog";
import { Do } from "../../components/Do";
import { Title } from "../../components/Title";
import { date } from "../../utils/format";
import { UserDialog } from "./UserDialog";
import { RoleDialog } from "./RoleDialog";

/**
 * Показывает вкладки учётных записей, ролей и сеансов.
 */
export function AdminPage() {
  const { user } = useAuth();
  const { notify, reportError } = useToast();
  const [rev, R] = state(0),
    [tab, T] = state(0),
    [u, U] = state<D>(),
    [role, L] = state<D>(),
    d = useData(getAdmin, rev, reportError),
    cat = useData(getCatalog, rev, reportError);
  /**
   * Закрывает диалог, обновляет данные и показывает уведомление.
   */
  function done() {
    U(undefined);
    L(undefined);
    R(rev + 1);
    notify("Сохранено");
  }
  return (
    <>
      <Title text="Пользователи и доступ">
        {tab !== 2 && (
          <button
            className="primary"
            onClick={() =>
              tab === 0
                ? U({ role: "Наблюдатель", login: "", enabled: true })
                : L({ rights: [], name: "" })
            }
          >
            <Plus />
            {tab === 0 ? "Добавить пользователя" : "Создать роль"}
          </button>
        )}
      </Title>
      <article>
        <div className="line">
          {["Учётные записи", "Роли и права", "Сеансы"].map((s, i) => (
            <button
              key={s}
              onClick={() => T(i)}
              className={tab === i ? "on" : ""}
            >
              {s}
            </button>
          ))}
          <span className="grow" />
          <button
            title="Обновить"
            aria-label="Обновить"
            onClick={() => R(rev + 1)}
          >
            <RefreshCw />
          </button>
        </div>
        {d &&
          tab === 0 &&
          d.users.map((r: D) => (
            <div className="line setting" key={r.login}>
              <strong>{r.login}</strong> {r.role} ·{" "}
              {r.dept || "Все подразделения"} {r.directory && "· LDAP"}{" "}
              {r.otp && "· 2FA"}
              {!r.enabled && "· Отключён"}
              <span className="grow" />
              <button
                disabled={user.Login === r.login}
                onClick={() => U({ ...r, existing: true })}
              >
                Изменить
              </button>
            </div>
          ))}
        {d &&
          tab === 1 &&
          d.roles.map((r: D) => (
            <div className="setting line" key={r.name}>
              <div>
                <strong>{r.name}</strong>
                <small>
                  {r.rights.includes("*")
                    ? "Все права"
                    : [
                        "Просмотр",
                        ...r.rights.map((k: string) => perms[k]),
                      ].join(" · ")}
                </small>
              </div>
              <span className="grow" />
              <button
                disabled={r.rights.includes("*")}
                onClick={() => L({ ...r, existing: true })}
              >
                Настроить
              </button>
            </div>
          ))}
        {d &&
          tab === 2 &&
          d.sessions.map((r: D) => (
            <div className="setting line" key={r.id}>
              <strong>{r.login}</strong>
              {r.ip} · {date(r.seen)}
              <span className="grow" />
              <Do
                disabled={r.self}
                task={async () => {
                  await deleteSession(r.id);
                  done();
                }}
              >
                {r.self ? "Этот сеанс" : "Завершить"}
              </Do>
            </div>
          ))}
      </article>
      {d && u && (
        <UserDialog
          value={u}
          onChange={U}
          roles={d.roles}
          catalog={cat}
          ldap={d.ldap}
          passwordMin={user.Min}
          close={() => U(undefined)}
          onSave={async (next) => {
            await saveUser(next);
            done();
          }}
        />
      )}
      {role && (
        <RoleDialog
          value={role}
          onChange={L}
          close={() => L(undefined)}
          onSave={async (next) => {
            await saveRole(next);
            done();
          }}
        />
      )}
    </>
  );
}
