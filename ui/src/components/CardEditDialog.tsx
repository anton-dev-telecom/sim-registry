/**
 * Диалог просмотра и редактирования карточки SIM-карты.
 */

import { FormEvent, useState as state } from "react";
import { History } from "lucide-react";
import { getHistory, saveCard } from "../api/cards";
import { fields, order, type Card } from "../domain/card";
import type { CardHistory, D } from "../domain/types";
import { useAuth } from "../state/AuthContext";
import { useToast } from "../state/ToastContext";
import { date } from "../utils/format";
import { CardCombo } from "./CardCombo";
import { Dialog } from "./Dialog";
import { Do } from "./Do";
import { EventsTable } from "./EventsTable";

/**
 * Диалог карточки SIM-карты. Показывает поля, историю и события.
 */
export function CardEditDialog({
  card,
  close,
  done,
  cat,
}: {
  card: Card;
  close: () => void;
  done: () => void;
  cat: D | null;
}) {
  const { can } = useAuth();
  const { reportError } = useToast();
  const [v, V] = state([...card.V]),
    [hist, H] = state<CardHistory>(),
    [busy, B] = state(false),
    write = card.ID ? can("edit") : can("create");
  /**
   * Сохраняет карточку и закрывает диалог при успехе.
   */
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!write) return;
    B(true);
    try {
      await saveCard({ ...card, V: v });
      done();
    } catch (e) {
      reportError(e);
    } finally {
      B(false);
    }
  }
  return (
    <Dialog
      title={card.ID ? "SIM · " + card.V[1] : "Новая SIM-карта"}
      close={close}
    >
      <form onSubmit={submit}>
        <div className="grid">
          {order.map((j) => (
            <label key={j} className={j === 8 ? "wide" : ""}>
              {fields[j]}
              {j === 1 && " *"}
              <CardCombo
                j={j}
                cat={cat}
                value={v[j]}
                set={(s: string) => V(v.map((x, i) => (i === j ? s : x)))}
                disabled={!write || (j === 2 && !!card.ID && !can("icc"))}
              />
            </label>
          ))}
        </div>
        <div className="line">
          {!!card.ID && (
            <Do
              task={async () =>
                H(hist ? undefined : await getHistory(card.ID))
              }
            >
              <History />
              История
            </Do>
          )}
          <span className="grow" />
          {write && (
            <button className="primary" disabled={busy}>
              Сохранить
            </button>
          )}
        </div>
      </form>
      {hist && (
        <>
          <h3>Привязки SIM</h3>
          {hist.assignments.map((r: D, i: number) => (
            <p key={i}>
              {r.icc} · {r.phone} · {date(r.assigned)} —{" "}
              {r.released ? date(r.released) : "сейчас"} · {r.actor}
            </p>
          ))}
          {hist.events && <EventsTable rows={hist.events} />}
        </>
      )}
    </Dialog>
  );
}
