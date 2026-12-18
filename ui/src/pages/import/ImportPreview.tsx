/**
 * Результаты проверки импорта Excel.
 */

import { ArrowLeft, Download } from "lucide-react";
import { fields, order, type Card } from "../../domain/card";
import type { D } from "../../domain/types";
import { Do } from "../../components/Do";

/**
 * Показывает итоги проверки, отчёты, первые строки и загрузку.
 */
export function ImportPreview({
  preview,
  applied,
  onBack,
  onDownload,
  onApply,
}: {
  preview: D;
  applied: boolean;
  onBack: () => void;
  onDownload: (type: string) => Promise<void>;
  onApply: () => Promise<void>;
}) {
  return (
    <>
      <h2>{applied ? "Загрузка завершена" : "Результаты проверки"}</h2>
      <div className="stats">
        {Object.entries({
          Новых: "added",
          Изменено: "changed",
          "Без изменений": "same",
          Дубликатов: "duplicates",
          Ошибок: "errors",
          "Исправлено IP": "fixed",
        }).map(([k, v]) => (
          <div key={v}>
            <small>{k}</small>
            <b>{preview[v]}</b>
          </div>
        ))}
      </div>
      <div className="line">
        {[
          ["duplicates", "Дубликаты"],
          ["errors", "Ошибки"],
        ].map(
          ([key, title]) =>
            !!preview[key] && (
              <Do key={key} task={() => onDownload(key)}>
                <Download />
                {title} · XLSX
              </Do>
            ),
        )}
      </div>
      {(preview.issues || []).map((v: D) => (
        <p key={v.Line}>
          Строка {v.Line} · {v.Reason}
        </p>
      ))}
      {(preview.sample?.length || 0) > 0 && (
        <>
          <h3>Первые строки к загрузке</h3>
          <div className="scroll">
            <table>
              <thead>
                <tr>
                  {order.map((i) => (
                    <th key={i}>{fields[i]}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {preview.sample.map((c: Card) => (
                  <tr key={c.V[1]}>
                    {order.map((i) => (
                      <td key={i}>{c.V[i] || "—"}</td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
      {!applied && (
        <div className="line">
          <button onClick={onBack}>
            <ArrowLeft />К столбцам
          </button>
          <Do
            primary
            disabled={!(preview.added + preview.changed)}
            task={onApply}
          >
            Загрузить · {preview.added + preview.changed}
          </Do>
        </div>
      )}
    </>
  );
}
