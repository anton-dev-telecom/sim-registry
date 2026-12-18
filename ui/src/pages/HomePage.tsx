/**
 * Обзор реестра: показатели, диаграммы и последние действия.
 */

import { useState as state } from "react";
import {
  Archive,
  Boxes,
  CardSim,
  ChevronRight,
  PauseCircle,
  RefreshCw,
  Signal,
} from "lucide-react";
import { useData } from "../hooks/useData";
import type { D, Go } from "../domain/types";
import { colors, states } from "../domain/card";
import { useToast } from "../state/ToastContext";
import { getSummary } from "../api/dashboard";
import { Empty } from "../components/Empty";
import { Title } from "../components/Title";
import { EventsTable } from "../components/EventsTable";
import { fmt } from "../utils/format";

/**
 * Показывает сводку по статусам, операторам, тарифам и событиям.
 */
export function HomePage({ go }: { go: Go }) {
  const { reportError } = useToast();
  const [rev, R] = state(0),
    d = useData(getSummary, rev, reportError);
  if (!d) return <Empty t="Загрузка обзора…" />;
  const count = (s: string) => d.status.find((r: D) => r.label === s)?.n || 0,
    total = d.status.reduce((a: number, r: D) => a + r.n, 0);
  const cards = [
    ["Все номера", total, CardSim],
    ["Активные", count(states[0]), Signal],
    ["Заблокированы", count(states[1]), PauseCircle],
    ["В резерве", count(states[2]), Boxes],
    ["В архиве", count(states[3]), Archive],
  ] as const;
  return (
    <>
      <Title text="Обзор реестра">
        <button onClick={() => R(rev + 1)}>
          <RefreshCw />
          Обновить
        </button>
        <button className="primary" onClick={() => go("registry")}>
          Открыть реестр <ChevronRight />
        </button>
      </Title>
      <div className="metrics">
        {cards.map(([name, n, Icon], i) => (
          <button
            key={i}
            onClick={() =>
              go(
                "registry",
                i ? { col: 10, op: "eq", value: states[i - 1] } : null,
              )
            }
          >
            <span>
              <Icon />
              {name}
            </span>
            <b>{fmt(n)}</b>
          </button>
        ))}
      </div>
      <div className="split">
        {[d.carriers, d.tariffs].map((rows: D[], k) => (
          <article key={k}>
            <h2>{k ? "Тарифы" : "Операторы"}</h2>
            {!rows.length ? (
              <Empty t="Добавьте SIM-карты в реестр" />
            ) : (
              <div className="distribution">
                {!k && (
                  <div className="donut">
                    <svg viewBox="0 0 42 42">
                      <circle
                        cx="21"
                        cy="21"
                        r="16"
                        stroke="var(--line)"
                        strokeWidth="6"
                        fill="none"
                      />
                      {rows.map((r, i) => (
                        <circle
                          key={i}
                          cx="21"
                          cy="21"
                          r="16"
                          fill="none"
                          strokeWidth="6"
                          stroke={colors[i]}
                          pathLength="100"
                          strokeDasharray={
                            Math.max(0, (100 * r.n) / total - 0.55) + " 100"
                          }
                          strokeDashoffset={
                            (-100 *
                              rows.slice(0, i).reduce((a, r) => a + r.n, 0)) /
                            total
                          }
                        />
                      ))}
                    </svg>
                    <b>
                      {fmt(total)}
                      <small>номеров</small>
                    </b>
                  </div>
                )}
                <div className="grow">
                  {rows.map((r, i) => (
                    <button
                      key={i}
                      className="bar"
                      onClick={() =>
                        go("registry", {
                          col: k ? 5 : 4,
                          op: r.label ? "eq" : "empty",
                          value: r.label,
                        })
                      }
                    >
                      <span>
                        {!k && <i style={{ background: colors[i] }} />}
                        {r.label || "Не указано"}
                      </span>
                      <strong>{fmt(r.n)}</strong>
                      {!!k && (
                        <div>
                          <div
                            style={{ width: (100 * r.n) / rows[0].n + "%" }}
                          />
                        </div>
                      )}
                    </button>
                  ))}
                </div>
              </div>
            )}
          </article>
        ))}
      </div>
      {d.events && (
        <article>
          <div className="line">
            <h2>Последние действия</h2>
            <span className="grow" />
            <button className="flat" onClick={() => go("audit")}>
              Весь журнал <ChevronRight />
            </button>
          </div>
          <EventsTable rows={d.events} />
        </article>
      )}
    </>
  );
}
