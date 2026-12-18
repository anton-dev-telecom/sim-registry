/**
 * Хук запроса реестра с поиском, фильтрами и сортировкой.
 */

import { useEffect as effect, useRef as ref, useState as state } from "react";
import type { Card, CardsPage } from "../../domain/card";
import type { CardsQuery, D } from "../../domain/types";
import { queryCards } from "../../api/cards";

/**
 * Загружает карточки с задержкой поиска и сбрасывает выбор при запросе.
 */
export function useRegistryQuery({
  initial,
  rev,
  reportError,
}: {
  initial: D | null;
  rev: number;
  reportError: (e: unknown) => void;
}) {
  const [search, setSearch] = state(""),
    [page, setPage] = state(0),
    [filters, setFilters] = state<D[]>(initial ? [initial] : []),
    [sort, setSort] = state<D[]>([]),
    [data, setData] = state<CardsPage>({ total: 0, items: [] }),
    [selected, setSelected] = state<Card[]>([]),
    [busy, setBusy] = state(false);
  const grid = ref<HTMLDivElement>(null);
  const body: CardsQuery = { text: search, sort, filters, page };
  effect(() => {
    let on = true;
    // Show the loading state and clear selection for each new query.
    setBusy(true);
    setSelected([]);
    const timer = setTimeout(
      () =>
        queryCards({ text: search, sort, filters, page })
          .then((a) => {
            if (on) {
              setData(a);
              if (grid.current) grid.current.scrollTop = 0;
            }
          })
          .catch(reportError)
          .finally(() => {
            if (on) setBusy(false);
          }),
      search ? 235 : 0,
    );
    return () => {
      on = false;
      clearTimeout(timer);
    };
  }, [search, filters, sort, page, rev, reportError]);
  return {
    search,
    setSearch,
    page,
    setPage,
    filters,
    setFilters,
    sort,
    setSort,
    data,
    selected,
    setSelected,
    busy,
    body,
    gridRef: grid,
  };
}
