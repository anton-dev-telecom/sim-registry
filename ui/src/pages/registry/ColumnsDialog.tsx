/**
 * Диалог настройки столбцов реестра.
 */

import { Pin } from "lucide-react";
import { fields } from "../../domain/card";
import type { D } from "../../domain/types";
import { Dialog } from "../../components/Dialog";

/**
 * Показывает видимость и закрепление столбцов, а также сброс вида.
 */
export function ColumnsDialog({
  conf,
  visible,
  onToggle,
  onReset,
  close,
}: {
  conf: D;
  visible: number[];
  onToggle: (key: string, index: number) => void;
  onReset: () => void;
  close: () => void;
}) {
  return (
    <Dialog title="Столбцы" close={close} small>
      <p>
        Порядок меняется перетаскиванием заголовка, ширина — за правый край.
        Для сортировки по нескольким полям удерживайте Shift.
      </p>
      {conf.cols.map((i: number) => (
        <div className="line setting" key={i}>
          <input
            type="checkbox"
            checked={!conf.hide.includes(i)}
            disabled={visible.length === 1 && visible[0] === i}
            onChange={() => onToggle("hide", i)}
          />
          {fields[i]}
          <span className="grow" />
          <button
            title="Закрепить"
            className={"icon " + (conf.pins.includes(i) ? "on" : "")}
            onClick={() => onToggle("pins", i)}
          >
            <Pin />
          </button>
        </div>
      ))}
      <button onClick={onReset}>Исходный вид</button>
    </Dialog>
  );
}
