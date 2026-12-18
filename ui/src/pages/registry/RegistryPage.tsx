/**
 * Страница реестра SIM-карт.
 */

import { useState as state } from "react";
import { Download, Plus, Upload } from "lucide-react";
import type { D, Go } from "../../domain/types";
import { states, type Card } from "../../domain/card";
import { useAuth } from "../../state/AuthContext";
import { useToast } from "../../state/ToastContext";
import { exportCards } from "../../api/cards";
import { getCatalog } from "../../api/catalog";
import { useData } from "../../hooks/useData";
import { Title } from "../../components/Title";
import { Do } from "../../components/Do";
import { Pager } from "../../components/Pager";
import { CardEditDialog } from "../../components/CardEditDialog";
import { fmt } from "../../utils/format";
import { RegistryToolbar } from "./RegistryToolbar";
import { RegistryTable } from "./RegistryTable";
import { ColumnsDialog } from "./ColumnsDialog";
import { FilterDialog } from "./FilterDialog";
import { BulkEditDialog } from "./BulkEditDialog";
import { useRegistryPreferences } from "./useRegistryPreferences";
import { useRegistryQuery } from "./useRegistryQuery";

/**
 * Показывает реестр, фильтры, сортировку, массовую правку и экспорт.
 */
export function RegistryPage({
  initial,
  go,
}: {
  initial: D | null;
  go: Go;
}) {
  const { user, can } = useAuth();
  const { notify, reportError } = useToast();
  const [rev, R] = state(0),
    [modal, M] = state(""),
    [j, J] = state(0),
    [cur, A] = state<Card>();
  const check = can("edit");
  const {
    conf,
    setConf,
    visible,
    width,
    sticky,
    toggle,
    resize,
    resetConfig,
  } = useRegistryPreferences(user.Login, check);
  const {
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
    gridRef,
  } = useRegistryQuery({ initial, rev, reportError });
  const cat = useData(getCatalog, rev, reportError);
  /**
   * Закрывает активный диалог и очищает выбранную карточку.
   */
  function close() {
    M("");
    A(undefined);
  }
  /**
   * Закрывает диалог, обновляет реестр и показывает уведомление.
   */
  function done() {
    close();
    R(rev + 1);
    notify("Изменения сохранены");
  }
  /**
   * Меняет сортировку по столбцу с поддержкой нескольких столбцов.
   */
  function sortBy(col: number, multi: boolean) {
    const old = sort.find((t) => t.col === col),
      next = multi ? sort.filter((t) => t !== old) : [];
    if (!old?.desc) next.push({ col, desc: !!old });
    setSort(next);
    setPage(0);
  }
  /**
   * Сбрасывает поиск, фильтры, сортировку и страницу.
   */
  function reset() {
    setSearch("");
    setFilters([]);
    setSort([]);
    setPage(0);
  }
  return (
    <>
      <Title text="Реестр SIM-карт">
        {can("import") && (
          <button onClick={() => go("import")}>
            <Upload />
            Импорт
          </button>
        )}
        {can("export") && (
          <Do task={() => exportCards(body)}>
            <Download />
            Экспорт
          </Do>
        )}
        {can("create") && (
          <button
            className="primary"
            onClick={() => {
              const v = Array(13).fill("");
              v[10] = states[0];
              v[11] = user.Dept;
              A({ ID: 0, Version: 0, V: v });
            }}
          >
            <Plus />
            Добавить SIM
          </button>
        )}
      </Title>
      <article className="registry">
        <RegistryToolbar
          search={search}
          filters={filters}
          selectedCount={selected.length}
          canReset={!!(search || filters.length > 0 || sort.length > 0)}
          onSearch={(v) => {
            setSearch(v);
            setPage(0);
          }}
          onOpenColumns={() => M("columns")}
          onRefresh={() => R(rev + 1)}
          onReset={reset}
          onBulk={() => M("bulk")}
          onRemoveFilter={(f) => {
            setFilters(filters.filter((k) => k !== f));
            setPage(0);
          }}
        />
        <RegistryTable
          conf={conf}
          onConfChange={setConf}
          visible={visible}
          width={width}
          sticky={sticky}
          check={check}
          data={data}
          sort={sort}
          selected={selected}
          onSelectedChange={setSelected}
          busy={busy}
          search={search}
          filters={filters}
          onSort={sortBy}
          onFilter={(i) => {
            J(i);
            M("filter");
          }}
          onResize={resize}
          onOpen={A}
          gridRef={gridRef}
        />
        <div className="line foot">
          Записей · {fmt(data.total)}
          <span className="grow" />
          <Pager p={page} set={setPage} last={data.total <= (page + 1) * 50} />
        </div>
      </article>
      {cur && <CardEditDialog card={cur} close={close} done={done} cat={cat} />}
      {modal === "columns" && (
        <ColumnsDialog
          conf={conf}
          visible={visible}
          onToggle={toggle}
          onReset={resetConfig}
          close={close}
        />
      )}
      {modal === "filter" && (
        <FilterDialog
          j={j}
          old={filters.find((f) => f.col === j)}
          apply={(f: D | null) => {
            setFilters([
              ...filters.filter((f) => f.col !== j),
              ...(f ? [f] : []),
            ]);
            setPage(0);
            close();
          }}
          close={close}
        />
      )}
      {modal === "bulk" && (
        <BulkEditDialog selected={selected} cat={cat} close={close} done={done} />
      )}
    </>
  );
}
