/**
 * Диалог условия фильтра столбца.
 */

import { useEffect as effect, useState as state } from "react";
import { getValues } from "../../api/cards";
import { fields, modes } from "../../domain/card";
import type { D, ValueOption } from "../../domain/types";
import { Dialog } from "../../components/Dialog";
import { useToast } from "../../state/ToastContext";

/**
 * Позволяет выбрать условие, значение или список значений фильтра.
 */
export function FilterDialog({
  j,
  old,
  apply,
  close,
}: {
  j: number;
  old?: D;
  apply: (filter: D | null) => void;
  close: () => void;
}) {
  const { reportError } = useToast();
  const [op, S] = state(old?.op || "contains"),
    [v, V] = state(old?.value || ""),
    [values, L] = state<string[]>(old?.values || []),
    [opts, O] = state<ValueOption[]>([]);
  effect(() => {
    let active = true;
    const t = setTimeout(() => {
      if (op === "list")
        getValues(j, v)
          .then((d) => {
            if (active) O(d);
          })
          .catch(reportError);
    }, 200);
    return () => {
      active = false;
      clearTimeout(t);
    };
  }, [op, v, reportError]);
  return (
    <Dialog title={fields[j]} small close={close}>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          apply({ col: j, op, value: v, values });
        }}
      >
        <label>
          Условие
          <select
            value={op}
            onChange={(e) => {
              S(e.target.value);
              V("");
            }}
          >
            {Object.keys(modes).map((k) => (
              <option key={k} value={k}>
                {modes[k]}
              </option>
            ))}
          </select>
        </label>
        {!["empty", "filled"].includes(op) && (
          <input
            autoFocus
            value={v}
            placeholder={op === "list" ? "Поиск среди значений" : "Значение"}
            required={op !== "list"}
            onChange={(e) => V(e.target.value)}
          />
        )}
        {op === "list" && (
          <>
            <small>Первые 200 совпадений · выбрано {values.length}</small>
            <div className="options">
              {opts.map(({ v: a }) => (
                <label key={a}>
                  <input
                    type="checkbox"
                    checked={values.includes(a)}
                    onChange={() =>
                      L(
                        values.includes(a)
                          ? values.filter((b) => a !== b)
                          : [...values, a],
                      )
                    }
                  />
                  {a || "Пусто"}
                </label>
              ))}
            </div>
          </>
        )}
        <div className="line">
          <button type="button" onClick={() => apply(null)}>
            Сбросить
          </button>
          <button className="primary" disabled={op === "list" && !values.length}>
            Применить
          </button>
        </div>
      </form>
    </Dialog>
  );
}
