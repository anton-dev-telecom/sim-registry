/**
 * Область выбора файла Excel.
 */

import { CloudUpload } from "lucide-react";

/**
 * Принимает файл перетаскиванием или через диалог выбора.
 */
export function ImportDropzone({
  busy,
  onFile,
}: {
  busy: boolean;
  onFile: (file: File) => void;
}) {
  return (
    <label
      className="drop"
      onDragOver={(e) => e.preventDefault()}
      onDrop={(e) => {
        e.preventDefault();
        if (e.dataTransfer.files[0]) onFile(e.dataTransfer.files[0]);
      }}
    >
      <CloudUpload />
      <strong>
        {busy ? "Чтение файла…" : "Перетащите Excel или выберите файл"}
      </strong>
      <small>Первый лист XLSX · до 16 МБ · до 20 000 строк</small>
      <input
        type="file"
        id="file"
        hidden
        disabled={busy}
        accept=".xlsx"
        onChange={(e) => {
          if (e.target.files?.[0]) onFile(e.target.files[0]);
          e.target.value = "";
        }}
      />
    </label>
  );
}
