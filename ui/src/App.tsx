import React, {
  useState as state,
  useEffect as effect,
  useRef as ref,
} from "react";
import {
  LogOut,
  Sun,
  Moon,
  Plus,
  Download,
  ChevronRight,
  ShieldCheck,
  Upload,
  Menu,
  Boxes,
  KeyRound,
} from "lucide-react";
import { useData } from "./hooks/useData";
import type { D, Go } from "./domain/types";
import { states, type Card, type CardsPage } from "./domain/card";
import { AuthProvider, useAuth } from "./state/AuthContext";
import { ToastProvider, useToast } from "./state/ToastContext";
import { exportCards, queryCards } from "./api/cards";
import { getCatalog } from "./api/catalog";
import {
  PAGES,
  pageTitle,
  type PageId,
} from "./components/layout/navigation";
import { Brand } from "./components/Brand";
import { Do } from "./components/Do";
import { Title } from "./components/Title";
import { Pager } from "./components/Pager";
import { CardEditDialog } from "./components/CardEditDialog";
import { fmt } from "./utils/format";
import { LoginPage } from "./auth/LoginPage";
import { PasswordDialog } from "./auth/PasswordDialog";
import { OtpDialog } from "./auth/OtpDialog";
import { HomePage } from "./pages/HomePage";
import { AuditPage } from "./pages/AuditPage";
import { CatalogPage } from "./pages/CatalogPage";
import { SystemPage } from "./pages/SystemPage";
import { AdminPage } from "./pages/admin/AdminPage";
import { ImportPage } from "./pages/import/ImportPage";
import {
  columnWidth,
  defaultRegistryConfig,
  loadRegistryConfig,
  registryStorageKey,
  stickyStyle,
  visibleColumns,
} from "./pages/registry/registryConfig";
import { RegistryToolbar } from "./pages/registry/RegistryToolbar";
import { RegistryTable } from "./pages/registry/RegistryTable";
import { ColumnsDialog } from "./pages/registry/ColumnsDialog";
import { FilterDialog } from "./pages/registry/FilterDialog";
import { BulkEditDialog } from "./pages/registry/BulkEditDialog";
export function App() {
  return (
    <ToastProvider>
      <AuthRoot />
    </ToastProvider>
  );
}
function AuthRoot() {
  const { reportError } = useToast();
  return (
    <AuthProvider onError={reportError}>
      <AppContent />
    </AuthProvider>
  );
}
function AppContent() {
  const { status, user, refresh, logout, can, globalRight } = useAuth();
  const { reportError } = useToast();
  const [page, P] = state<PageId>("home"),
    [filter, F] = state<D | null>(null),
    [night, N] = state(localStorage.theme === "dark"),
    [mobile, B] = state(false),
    [pass, W] = state(false),
    [otp, O] = state(false);
  effect(() => {
    if (status === "anonymous") {
      // Clear the previous session view after logout or 401.
      // eslint-disable-next-line react-hooks/set-state-in-effect
      P("home");
      F(null);
      O(false);
      W(false);
    }
  }, [status]);
  effect(() => {
    document.documentElement.dataset.theme = night ? "dark" : "light";
    localStorage.theme = night ? "dark" : "light";
  }, [night]);
  function go(id: PageId, f?: D | null) {
    F(f ?? null);
    P(id);
    B(false);
  }
  const access = { can, globalRight };
  return (
    <>
      {status === "loading" ? (
        <p>Подключение…</p>
      ) : status === "anonymous" ? (
        <LoginPage reload={refresh} />
      ) : (
        <div className={"shell " + (mobile ? "mobile" : "")}>
          <aside>
            <Brand />
            <div className="group">Рабочая область</div>
            {PAGES.map((item, i) => {
              if (!item.visible(access)) return null;
              const Icon = item.icon;
              const groupStart =
                item.group !== "Рабочая область" &&
                PAGES.findIndex((p) => p.group === item.group) === i;
              return (
                <React.Fragment key={item.title}>
                  {groupStart && <div className="group">{item.group}</div>}
                  <button
                    className={item.id === page ? "active" : ""}
                    onClick={() => go(item.id)}
                  >
                    <Icon />
                    {item.title}
                  </button>
                </React.Fragment>
              );
            })}
            <div className="profile">
              <div className="line">
                <i>{user.Login[0].toUpperCase()}</i>
                <div>
                  <strong>{user.Login}</strong>
                  <small>{user.Role}</small>
                </div>
              </div>
              <button onClick={() => W(true)}>
                <KeyRound />
                Смена пароля
              </button>
              <button onClick={() => O(true)}>
                <ShieldCheck />
                Защита входа
              </button>
              <button onClick={() => logout().catch(reportError)}>
                <LogOut />
                Выйти
              </button>
            </div>
          </aside>
          <main>
            <div className="top">
              <button
                title="Меню"
                className="icon burger"
                onClick={() => B(!mobile)}
              >
                <Menu />
              </button>
              <small>Управление связью</small>
              <ChevronRight />
              <strong>{pageTitle(page)}</strong>
              <span className="grow" />
              <span className="scope">
                <Boxes />
                {user.Dept || "Все подразделения"}
              </span>
              <button
                className="icon"
                title="Сменить тему"
                onClick={() => N(!night)}
              >
                {night ? <Sun /> : <Moon />}
              </button>
            </div>
            <section key={page}>
              {page === "home" ? (
                <HomePage go={go} />
              ) : page === "registry" ? (
                <Registry initial={filter} go={go} />
              ) : page === "import" ? (
                <ImportPage go={go} />
              ) : page === "catalog" ? (
                <CatalogPage />
              ) : page === "users" ? (
                <AdminPage />
              ) : page === "audit" ? (
                <AuditPage />
              ) : (
                <SystemPage />
              )}
            </section>
          </main>
          {pass && <PasswordDialog close={() => W(false)} />}
          {otp && <OtpDialog close={() => O(false)} />}
        </div>
      )}
    </>
  );
}
function Registry({ initial, go }: { initial: D | null; go: Go }) {
  const { user, can } = useAuth();
  const { notify, reportError } = useToast();
  const key = registryStorageKey(user.Login);
  const [conf, C] = state<D>(() => loadRegistryConfig(key)),
    [search, T] = state(""),
    [page, P] = state(0),
    [filters, F] = state<D[]>(initial ? [initial] : []),
    [sort, S] = state<D[]>([]),
    [data, D] = state<CardsPage>({ total: 0, items: [] }),
    [rev, R] = state(0),
    [modal, M] = state(""),
    [j, J] = state(0),
    [cur, A] = state<Card>(),
    [selected, L] = state<Card[]>([]),
    [busy, B] = state(false);
  const cat = useData(getCatalog, rev, reportError),
    grid = ref<HTMLDivElement>(null);
  effect(() => {
    localStorage.setItem(key, JSON.stringify(conf));
  }, [conf]);
  const body = { text: search, sort, filters, page };
  effect(() => {
    let on = true;
    // Show the loading state and clear selection for each new query.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    B(true);
    L([]);
    const timer = setTimeout(
      () =>
        queryCards(body)
          .then((a) => {
            if (on) {
              D(a);
              if (grid.current) grid.current.scrollTop = 0;
            }
          })
          .catch(reportError)
          .finally(() => {
            if (on) B(false);
          }),
      search ? 235 : 0,
    );
    return () => {
      on = false;
      clearTimeout(timer);
    };
  }, [search, filters, sort, page, rev, reportError]);
  function close() {
    M("");
    A(undefined);
  }
  function done() {
    close();
    R(rev + 1);
    notify("Изменения сохранены");
  }
  function sortBy(col: number, multi: boolean) {
    const old = sort.find((t) => t.col === col),
      next = multi ? sort.filter((t) => t !== old) : [];
    if (!old?.desc) next.push({ col, desc: !!old });
    S(next);
    P(0);
  }
  function toggle(k: string, i: number) {
    const list = conf[k];
    C({
      ...conf,
      [k]: list.includes(i)
        ? list.filter((a: number) => a !== i)
        : [...list, i],
    });
  }
  const check = can("edit");
  const visible = visibleColumns(conf);
  const width = (i: number) => columnWidth(conf, i);
  function sticky(i: number): React.CSSProperties {
    return stickyStyle(conf, visible, check, i);
  }
  function resize(e: React.PointerEvent, i: number) {
    e.preventDefault();
    const x = e.clientX,
      w = width(i);
    const move = (ev: PointerEvent) =>
      C({
        ...conf,
        width: {
          ...conf.width,
          [i]: Math.max(108, Math.min(700, w + ev.clientX - x)),
        },
      });
    window.addEventListener("pointermove", move);
    window.addEventListener(
      "pointerup",
      () => window.removeEventListener("pointermove", move),
      { once: true },
    );
  }
  function reset() {
    T("");
    F([]);
    S([]);
    P(0);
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
            T(v);
            P(0);
          }}
          onOpenColumns={() => M("columns")}
          onRefresh={() => R(rev + 1)}
          onReset={reset}
          onBulk={() => M("bulk")}
          onRemoveFilter={(f) => {
            F(filters.filter((k) => k !== f));
            P(0);
          }}
        />
        <RegistryTable
          conf={conf}
          onConfChange={C}
          visible={visible}
          width={width}
          sticky={sticky}
          check={check}
          data={data}
          sort={sort}
          selected={selected}
          onSelectedChange={L}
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
          gridRef={grid}
        />
        <div className="line foot">
          Записей · {fmt(data.total)}
          <span className="grow" />
          <Pager p={page} set={P} last={data.total <= (page + 1) * 50} />
        </div>
      </article>
      {cur && <CardEditDialog card={cur} close={close} done={done} cat={cat} />}
      {modal === "columns" && (
        <ColumnsDialog
          conf={conf}
          visible={visible}
          onToggle={toggle}
          onReset={() => C(defaultRegistryConfig())}
          close={close}
        />
      )}
      {modal === "filter" && (
        <FilterDialog
          j={j}
          old={filters.find((f) => f.col === j)}
          apply={(f: D | null) => {
            F([...filters.filter((f) => f.col !== j), ...(f ? [f] : [])]);
            P(0);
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
