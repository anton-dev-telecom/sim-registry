/**
 * Состояние системы.
 */

import { useState as state } from "react";
import { RefreshCw } from "lucide-react";
import { useData } from "../hooks/useData";
import { useToast } from "../state/ToastContext";
import { getSystem } from "../api/system";
import { Title } from "../components/Title";
import { fmt } from "../utils/format";

/**
 * Показывает версию приложения и метрики PostgreSQL.
 */
export function SystemPage() {
  const { reportError } = useToast();
  const [rev, R] = state(0),
    d = useData(getSystem, rev, reportError);
  return (
    <>
      <Title text="Состояние системы">
        <button onClick={() => R(rev + 1)}>
          <RefreshCw />
          Обновить
        </button>
      </Title>
      {d && (
        <article>
          <h2>PostgreSQL · {d.version}</h2>
          <div className="stats">
            {Object.entries({
              "Версия приложения": d.appVersion,
              "Объём базы": fmt(Math.ceil(d.size / 1048576)) + " МБ",
              Соединений: d.pool,
              "Время работы": d.uptime,
              Запросов: d.requests,
              "Ошибок HTTP": d.errors,
            }).map(([k, v]) => (
              <div key={k}>
                <small>{k}</small>
                <b>{String(v)}</b>
              </div>
            ))}
          </div>
        </article>
      )}
    </>
  );
}
