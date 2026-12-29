/**
 * Диалог массового изменения карточек.
 */

import { useState as state } from "react";
import { bulkEdit } from "../../api/cards";
import { fields, order, states, type Card } from "../../domain/card";
import type { D } from "../../domain/types";
import { CardCombo } from "../../components/CardCombo";
import { Dialog } from "../../components/Dialog";
import { Do } from "../../components/Do";
import { useAuth } from "../../state/AuthContext";

/**
 * Позволяет задать одно значение выбранному полю для отмеченных карточек.
 */
export function BulkEditDialog({
  selected,
  cat,
  close,
  done,
}: {
  selected: Card[];
  cat: D | null;
  close: () => void;
  done: () => void;
}) {
  const { user, can } = useAuth();
  const archive = can("archive");
  const archived = selected.some((c) => c.V[10] === "Архив");
  const available = order.filter(
    (i) =>
      i !== 1 &&
      i !== 2 &&
      !(i === 11 && user.Dept) &&
      !(i === 10 && archived && !archive),
  );
  const first = available[0];
  const [j, J] = state(first);
  const [val, V] = state(first === 10 ? states[0] : "");
  return (
    <Dialog title={"Изменить записи · " + selected.length} close={close} small>
      <label>
        Поле
        <select
          value={j}
          onChange={(e) => {
            J(+e.target.value);
            V(+e.target.value === 10 ? states[0] : "");
          }}
        >
          {available.map((i) => (
            <option value={i} key={i}>
              {fields[i]}
            </option>
          ))}
        </select>
      </label>
      <label>
        Единое значение
        <CardCombo j={j} value={val} set={V} cat={cat} />
      </label>
      <Do
        primary
        task={async () => {
          if (confirm("Изменить выбранные записи?")) {
            await bulkEdit(selected, j, val);
            done();
          }
        }}
      >
        Применить
      </Do>
    </Dialog>
  );
}
