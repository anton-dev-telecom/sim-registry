/**
 * Таблица событий журнала действий.
 */

import type { D } from "../domain/types";
import { fields } from "../domain/card";
import { date } from "../utils/format";

/**
 * Показывает события с раскрытием изменений полей карточки.
 */
export function EventsTable({ rows }: { rows: D[] }) {
  return (
    <div className="scroll">
      <table>
        <thead>
          <tr>
            {["Дата и время", "Пользователь", "Действие", "Сведения"].map(
              (h) => (
                <th key={h}>{h}</th>
              ),
            )}
          </tr>
        </thead>
        <tbody>
          {rows.map((r, i) => (
            <tr key={i}>
              <td>{date(r.at)}</td>
              <td>
                {r.actor}
                <small>{r.ip}</small>
              </td>
              <td>{r.action}</td>
              <td className="wrap">
                {r.detail}
                {(r.previous || r.current_vals) && (
                  <details>
                    <summary>Изменения</summary>
                    {fields.map(
                      (f, i) =>
                        r.previous?.[i] !== r.current_vals?.[i] && (
                          <div key={i}>
                            {f} · {r.previous?.[i] || "—"} →{" "}
                            {r.current_vals?.[i] || "—"}
                          </div>
                        ),
                    )}
                  </details>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
