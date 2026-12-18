/**
 * Таблица реестра SIM-карт.
 */

import type {
  CSSProperties,
  PointerEvent as ReactPointerEvent,
  RefObject,
} from "react";
import { ArrowDown, ArrowUp, ArrowUpDown, Filter } from "lucide-react";
import { fields, states, type Card, type CardsPage } from "../../domain/card";
import type { D } from "../../domain/types";
import { Empty } from "../../components/Empty";

/**
 * Показывает карточки с сортировкой, фильтрами, закреплением и изменением ширины.
 */
export function RegistryTable({
  conf,
  onConfChange,
  visible,
  width,
  sticky,
  check,
  data,
  sort,
  selected,
  onSelectedChange,
  busy,
  search,
  filters,
  onSort,
  onFilter,
  onResize,
  onOpen,
  gridRef,
}: {
  conf: D;
  onConfChange: (conf: D) => void;
  visible: number[];
  width: (i: number) => number;
  sticky: (i: number) => CSSProperties;
  check: boolean;
  data: CardsPage;
  sort: D[];
  selected: Card[];
  onSelectedChange: (cards: Card[]) => void;
  busy: boolean;
  search: string;
  filters: D[];
  onSort: (col: number, multi: boolean) => void;
  onFilter: (col: number) => void;
  onResize: (e: ReactPointerEvent, i: number) => void;
  onOpen: (card: Card) => void;
  gridRef: RefObject<HTMLDivElement | null>;
}) {
  return (
    <div ref={gridRef} className={"scroll gridview " + (busy ? "busy" : "")}>
      <table
        style={{
          width: visible.reduce((n, j) => n + width(j), check ? 46 : 0),
          tableLayout: "fixed",
        }}
      >
        <colgroup>
          {check && <col style={{ width: 46 }} />}
          {visible.map((i) => (
            <col key={i} style={{ width: width(i) }} />
          ))}
        </colgroup>
        <thead>
          <tr>
            {check && (
              <th className="pinned" style={{ left: 0 }}>
                <input
                  type="checkbox"
                  aria-label="Вся страница"
                  checked={
                    data.items.length > 0 &&
                    selected.length === data.items.length
                  }
                  onChange={(e) =>
                    onSelectedChange(e.target.checked ? data.items : [])
                  }
                />
              </th>
            )}
            {visible.map((i) => {
              const n = sort.findIndex((t) => t.col === i),
                Icon = n < 0 ? ArrowUpDown : sort[n].desc ? ArrowDown : ArrowUp;
              return (
                <th
                  key={i}
                  className={conf.pins.includes(i) ? "pinned" : ""}
                  style={sticky(i)}
                  onDragOver={(e) => e.preventDefault()}
                  onDrop={(e) => {
                    const x = Number(e.dataTransfer.getData("col"));
                    if (!conf.cols.includes(x) || x === i) return;
                    const cols = conf.cols.filter((a: number) => a !== x);
                    cols.splice(cols.indexOf(i), 0, x);
                    onConfChange({
                      ...conf,
                      cols,
                      pins: conf.pins.filter((p: number) => p !== x),
                    });
                  }}
                >
                  <div className="line now">
                    <button
                      draggable
                      onDragStart={(e) =>
                        e.dataTransfer.setData("col", String(i))
                      }
                      className={n < 0 ? "sort" : "sort on"}
                      onClick={(e) => onSort(i, e.shiftKey)}
                      title={fields[i] + " · Shift для нескольких столбцов"}
                    >
                      <span>{fields[i]}</span>
                      <Icon />
                      {n >= 0 && sort.length > 1 && n + 1}
                    </button>
                    <button
                      className={
                        filters.some((f) => f.col === i) ? "filt on" : "filt"
                      }
                      title={"Фильтр · " + fields[i]}
                      onClick={() => onFilter(i)}
                    >
                      <Filter />
                    </button>
                  </div>
                  <div
                    className="grip"
                    onPointerDown={(e) => onResize(e, i)}
                  />
                </th>
              );
            })}
          </tr>
        </thead>
        <tbody>
          {data.items.map((c: Card) => (
            <tr className="click" key={c.ID} onClick={() => onOpen(c)}>
              {check && (
                <td
                  className="pinned"
                  style={{ left: 0 }}
                  onClick={(e) => e.stopPropagation()}
                >
                  <input
                    type="checkbox"
                    checked={selected.includes(c)}
                    onChange={(e) =>
                      onSelectedChange(
                        e.target.checked
                          ? [...selected, c]
                          : selected.filter((a) => a !== c),
                      )
                    }
                  />
                </td>
              )}
              {visible.map((i) => (
                <td
                  key={i}
                  className={
                    (conf.pins.includes(i) ? "pinned " : "") +
                    (i === 1 ? "phone" : "")
                  }
                  title={c.V[i]}
                  style={sticky(i)}
                >
                  {i === 10 ? (
                    <span className={"badge s" + states.indexOf(c.V[i])}>
                      {c.V[i]}
                    </span>
                  ) : (
                    c.V[i] || "—"
                  )}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      {!data.items.length && (
        <Empty
          t={
            busy
              ? "Поиск…"
              : filters.length || search
                ? "Совпадений нет"
                : "Нет записей. Добавьте номер или загрузите Excel."
          }
        />
      )}
    </div>
  );
}
