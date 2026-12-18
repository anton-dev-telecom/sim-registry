/**
 * Журнал действий с поиском и страницами.
 */

import { useCallback, useState as state } from "react";
import { RefreshCw, Search } from "lucide-react";
import { useData } from "../hooks/useData";
import { useToast } from "../state/ToastContext";
import { listAudit } from "../api/audit";
import { Title } from "../components/Title";
import { EventsTable } from "../components/EventsTable";
import { Pager } from "../components/Pager";

/**
 * Загружает и показывает журнал действий.
 */
export function AuditPage() {
  const { reportError } = useToast();
  const [p, P] = state(0),
    [t, T] = state(""),
    [term, S] = state(""),
    [rev, R] = state(0);
  const loadAudit = useCallback(() => listAudit(p, term), [p, term]);
  const data = useData(loadAudit, rev, reportError);
  return (
    <>
      <Title text="Журнал действий">
        <button onClick={() => R(rev + 1)}>
          <RefreshCw />
          Обновить
        </button>
      </Title>
      <article>
        <form
          className="line"
          onSubmit={(e) => {
            e.preventDefault();
            P(0);
            S(t);
          }}
        >
          <input
            className="grow"
            value={t}
            onChange={(e) => T(e.target.value)}
            placeholder="Логин, номер, IP или действие"
          />
          <button>
            <Search />
            Найти
          </button>
        </form>
        {data && (
          <>
            <EventsTable rows={data.slice(0, 50)} />
            <Pager p={p} set={P} last={data.length <= 50} />
          </>
        )}
      </article>
    </>
  );
}
