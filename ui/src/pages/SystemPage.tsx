/**
 * Состояние системы и резервные копии.
 */

import { useState as state } from "react";
import { HardDrive, RefreshCw } from "lucide-react";
import { useData } from "../hooks/useData";
import type { D } from "../domain/types";
import { useToast } from "../state/ToastContext";
import { createBackup, getSystem } from "../api/system";
import { Do } from "../components/Do";
import { Title } from "../components/Title";
import { date, fmt } from "../utils/format";

/**
 * Показывает версию приложения, метрики PostgreSQL, резервные копии и создаёт новую копию.
 */
export function SystemPage() {
  const { notify, reportError } = useToast();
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
        <>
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
          <article>
            <div className="line">
              <h2>Резервные копии</h2>
              <span className="grow" />
              <Do
                primary
                task={async () => {
                  await createBackup();
                  R(rev + 1);
                  notify("Копия сохранена на сервере");
                }}
              >
                <HardDrive />
                Создать копию
              </Do>
            </div>
            <p>Плановое копирование · {d.time} по времени сервера</p>
            {d.copies
              .slice()
              .reverse()
              .map((a: D) => (
                <div className="setting line" key={a.name}>
                  <HardDrive />
                  {a.name}
                  <span className="grow" />
                  {(a.bytes / 1048576).toFixed(2)} МБ · {date(a.date)}
                </div>
              ))}
          </article>
        </>
      )}
    </>
  );
}
