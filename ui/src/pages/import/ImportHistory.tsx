/**
 * История загрузок Excel и откат импорта.
 */

import { Undo2 } from "lucide-react";
import type { D } from "../../domain/types";
import { useAuth } from "../../state/AuthContext";
import { Do } from "../../components/Do";
import { Empty } from "../../components/Empty";
import { date } from "../../utils/format";

/**
 * Показывает историю импорта и кнопку отката при наличии прав.
 */
export function ImportHistory({
  history,
  onUndo,
}: {
  history: D[] | null;
  onUndo: (id: number) => Promise<void>;
}) {
  const { can, globalRight } = useAuth();
  return (
    <article>
      <h2>История загрузок</h2>
      {!history?.length ? (
        <Empty />
      ) : (
        <div className="scroll">
          <table>
            <thead>
              <tr>
                {[
                  "Файл",
                  "Пользователь",
                  "Новых",
                  "Изменено",
                  "Пропущено",
                  "Состояние",
                ].map((s) => (
                  <th key={s}>{s}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {history.map((r: D) => (
                <tr key={r.id}>
                  <td>
                    {r.filename}
                    <small>{date(r.created)}</small>
                  </td>
                  <td>{r.actor}</td>
                  <td>{r.added}</td>
                  <td>{r.changed}</td>
                  <td>{r.skipped}</td>
                  <td>
                    {r.undone ? (
                      "Отменена"
                    ) : globalRight("import") &&
                      can("icc") &&
                      can("archive") &&
                      can("edit") ? (
                      <Do task={() => onUndo(r.id)}>
                        <Undo2 />
                        Откатить
                      </Do>
                    ) : (
                      "Завершена"
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </article>
  );
}
