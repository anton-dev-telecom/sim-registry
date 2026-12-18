/**
 * Сопоставление столбцов файла и полей карточки.
 */

import { FileCheck2 } from "lucide-react";
import { fields } from "../../domain/card";
import type { D } from "../../domain/types";
import { Do } from "../../components/Do";

/**
 * Показывает режим импорта и списки сопоставления столбцов.
 */
export function ImportMapping({
  meta,
  mode,
  onModeChange,
  onMetaChange,
  onPreview,
}: {
  meta: D;
  mode: string;
  onModeChange: (mode: string) => void;
  onMetaChange: (meta: D) => void;
  onPreview: () => Promise<void>;
}) {
  return (
    <>
      <label>
        Режим
        <select
          value={mode}
          onChange={(e) => onModeChange(e.target.value)}
        >
          <option value="add">Только новые номера</option>
          <option value="update">
            Новые и обновление существующих по номеру
          </option>
        </select>
      </label>
      {mode === "update" && (
        <p className="warning">
          Пустые ячейки выбранных столбцов очистят данные. Пустой статус станет
          «Активна». Несопоставленные столбцы сохранят прежние значения.
        </p>
      )}
      <div className="grid">
        {fields.map((f, i) => (
          <label key={f}>
            {f}
            <select
              value={meta.mapping[i]}
              onChange={(e) =>
                onMetaChange({
                  ...meta,
                  mapping: meta.mapping.map((n: number, j: number) =>
                    i === j ? +e.target.value : n,
                  ),
                })
              }
            >
              <option value={-1}>Не загружать</option>
              {meta.headers.map((v: string, k: number) => (
                <option value={k} key={k}>
                  {k + 1} · {v}
                </option>
              ))}
            </select>
          </label>
        ))}
      </div>
      <Do primary task={onPreview}>
        <FileCheck2 />
        Проверить строки
      </Do>
    </>
  );
}
