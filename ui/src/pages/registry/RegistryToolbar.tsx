/**
 * Панель поиска, столбцов и фильтров реестра.
 */

import { Columns3, RefreshCw, Search, X } from "lucide-react";
import { fields, modes } from "../../domain/card";
import type { D } from "../../domain/types";

/**
 * Показывает поиск, выбор столбцов, обновление и текущие фильтры.
 */
export function RegistryToolbar({
  search,
  filters,
  selectedCount,
  canReset,
  onSearch,
  onOpenColumns,
  onRefresh,
  onReset,
  onBulk,
  onRemoveFilter,
}: {
  search: string;
  filters: D[];
  selectedCount: number;
  canReset: boolean;
  onSearch: (value: string) => void;
  onOpenColumns: () => void;
  onRefresh: () => void;
  onReset: () => void;
  onBulk: () => void;
  onRemoveFilter: (filter: D) => void;
}) {
  return (
    <div className="line tools">
      <div className="search">
        <Search />
        <input
          placeholder="Найти номер, ICC, IP или текст"
          value={search}
          onChange={(e) => onSearch(e.target.value)}
        />
      </div>
      <button onClick={onOpenColumns}>
        <Columns3 />
        Столбцы
      </button>
      <button title="Обновить" className="icon" onClick={onRefresh}>
        <RefreshCw />
      </button>
      {canReset && (
        <button className="flat" onClick={onReset}>
          Сбросить всё
        </button>
      )}
      <span className="grow" />
      {selectedCount > 0 && (
        <button className="primary" onClick={onBulk}>
          Изменить · {selectedCount}
        </button>
      )}
      {filters.map((f) => (
        <button
          className="pill"
          key={f.col}
          onClick={() => onRemoveFilter(f)}
        >
          {fields[f.col]} · {modes[f.op]}{" "}
          {f.op === "list" ? f.values.length : f.value}
          <X />
        </button>
      ))}
    </div>
  );
}
