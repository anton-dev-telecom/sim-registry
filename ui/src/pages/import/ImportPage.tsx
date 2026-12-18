/**
 * Импорт Excel: выбор файла, сопоставление, проверка и загрузка.
 */

import { useState as state } from "react";
import { FileSpreadsheet, Table2 } from "lucide-react";
import { useData } from "../../hooks/useData";
import type { D, Go } from "../../domain/types";
import { useToast } from "../../state/ToastContext";
import {
  applyImport,
  downloadReport,
  getBatches,
  previewHeaders,
  previewImport,
  undoImport,
} from "../../api/imports";
import { Title } from "../../components/Title";
import { ImportDropzone } from "./ImportDropzone";
import { ImportMapping } from "./ImportMapping";
import { ImportPreview } from "./ImportPreview";
import { ImportHistory } from "./ImportHistory";

/**
 * Управляет шагами импорта Excel и историей загрузок.
 */
export function ImportPage({ go }: { go: Go }) {
  const { reportError, notify } = useToast();
  const [file, F] = state<File>(),
    [meta, H] = state<D>(),
    [mode, M] = state("add"),
    [preview, R] = state<D>(),
    [applied, A] = state(false),
    [rev, S] = state(0),
    [busy, B] = state(false);
  const history = useData(getBatches, rev, reportError);
  /**
   * Загружает заголовки или предпросмотр файла.
   */
  async function upload(f: File, headers: boolean) {
    B(true);
    try {
      const d = headers
        ? await previewHeaders(f, mode)
        : await previewImport(f, mode, meta!.mapping);
      if (headers) {
        H(d);
        F(f);
      } else {
        R(d);
        if (d.duplicates) await downloadReport(d.id, "duplicates");
      }
    } catch (e) {
      reportError(e);
    } finally {
      B(false);
    }
  }
  /**
   * Сбрасывает выбранный файл и шаги импорта.
   */
  function reset() {
    M("add");
    R(undefined);
    F(undefined);
    H(undefined);
    A(false);
  }
  /**
   * Применяет проверенный импорт после подтверждения.
   */
  async function apply() {
    if (!confirm("Сохранить проверенные строки в базе?")) return;
    await applyImport(preview!.id);
    A(true);
    S(rev + 1);
    notify("Импорт выполнен");
  }
  /**
   * Отменяет загрузку после подтверждения и обновляет историю.
   */
  async function undo(id: number) {
    if (
      confirm(
        "Отменить загрузку? Новые строки будут исключены, изменённые вернутся к прежним значениям.",
      )
    ) {
      await undoImport(id);
      S(rev + 1);
      reset();
      notify("Загрузка отменена");
    }
  }
  return (
    <>
      <Title text="Импорт Excel">
        <button onClick={() => go("registry")}>
          <Table2 />
          Реестр
        </button>
      </Title>
      <article>
        <div className="steps">
          {["Выбор файла", "Столбцы", "Проверка", "Загрузка"].map((s, i) => (
            <span
              className={
                i <= (applied ? 3 : preview ? 2 : meta ? 1 : 0) ? "current" : ""
              }
              key={s}
            >
              {i + 1} · {s}
            </span>
          ))}
        </div>
        {!meta ? (
          <ImportDropzone
            busy={busy}
            onFile={(f) => {
              void upload(f, true);
            }}
          />
        ) : (
          <>
            <div className="line">
              <FileSpreadsheet />
              <strong>{file?.name}</strong> · {meta.count} строк
              <span className="grow" />
              <button onClick={reset}>Другой файл</button>
            </div>
            {!preview ? (
              <ImportMapping
                meta={meta}
                mode={mode}
                onModeChange={(m) => M(m)}
                onMetaChange={(d) => H(d)}
                onPreview={() => upload(file!, false)}
              />
            ) : (
              <ImportPreview
                preview={preview}
                applied={applied}
                onBack={() => R(undefined)}
                onDownload={(type) => downloadReport(preview.id, type)}
                onApply={apply}
              />
            )}
          </>
        )}
      </article>
      <ImportHistory history={history} onUndo={undo} />
    </>
  );
}
