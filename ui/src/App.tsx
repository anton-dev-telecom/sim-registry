import React, { useState as state, useEffect as effect } from "react";
import {
  LogOut,
  Sun,
  Moon,
  ChevronRight,
  ShieldCheck,
  Menu,
  Boxes,
  KeyRound,
} from "lucide-react";
import type { D } from "./domain/types";
import { AuthProvider, useAuth } from "./state/AuthContext";
import { ToastProvider, useToast } from "./state/ToastContext";
import {
  PAGES,
  pageTitle,
  type PageId,
} from "./components/layout/navigation";
import { Brand } from "./components/Brand";
import { LoginPage } from "./auth/LoginPage";
import { PasswordDialog } from "./auth/PasswordDialog";
import { OtpDialog } from "./auth/OtpDialog";
import { HomePage } from "./pages/HomePage";
import { AuditPage } from "./pages/AuditPage";
import { CatalogPage } from "./pages/CatalogPage";
import { SystemPage } from "./pages/SystemPage";
import { AdminPage } from "./pages/admin/AdminPage";
import { ImportPage } from "./pages/import/ImportPage";
import { RegistryPage } from "./pages/registry/RegistryPage";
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
                <RegistryPage initial={filter} go={go} />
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
