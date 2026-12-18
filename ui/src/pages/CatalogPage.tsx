/**
 * Управление справочниками полей карточки.
 */

import { useState as state } from "react";
import { Plus, X } from "lucide-react";
import { useData } from "../hooks/useData";
import type { D } from "../domain/types";
import { fields, sets } from "../domain/card";
import { useAuth } from "../state/AuthContext";
import { useToast } from "../state/ToastContext";
import { addCatalogItem, deleteCatalogItem, getCatalog } from "../api/catalog";
import { Do } from "../components/Do";
import { Empty } from "../components/Empty";
import { Title } from "../components/Title";

/**
 * Показывает справочники и изменяет их при наличии права catalog.
 */
export function CatalogPage() {
  const { globalRight } = useAuth();
  const { reportError } = useToast();
  const [j, J] = state(4),
    [val, V] = state(""),
    [rev, R] = state(0),
    d = useData(getCatalog, rev, reportError);
  /**
   * Добавляет значение в выбранный справочник и обновляет список.
   */
  async function add() {
    await addCatalogItem(val, j);
    V("");
    R(rev + 1);
  }
  /**
   * Удаляет значение из выбранного справочника и обновляет список.
   */
  async function remove(name: string) {
    await deleteCatalogItem(name, j);
    V("");
    R(rev + 1);
  }
  return (
    <>
      <Title text="Справочники" />
      <article>
        <div className="line">
          {sets.map((i) => (
            <button
              key={i}
              className={j === i ? "on" : ""}
              onClick={() => {
                J(i);
                V("");
              }}
            >
              {fields[i]}
            </button>
          ))}
        </div>
        {globalRight("catalog") && (
          <div className="line">
            <input
              className="grow"
              placeholder="Новое значение"
              value={val}
              onChange={(e) => V(e.target.value)}
            />
            <Do primary task={add}>
              <Plus />
              Добавить
            </Do>
          </div>
        )}
        {(d?.[j] || []).map((r: D) => (
          <div className="line setting" key={r.name}>
            {r.name}
            <span className="grow" />
            {globalRight("catalog") && (
              <Do
                task={() =>
                  confirm("Удалить из справочника?") && remove(r.name)
                }
              >
                <X />
              </Do>
            )}
          </div>
        ))}
        {!d?.[j].length && <Empty />}
      </article>
    </>
  );
}
