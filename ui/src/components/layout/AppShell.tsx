/**
 * Основная оболочка приложения после входа.
 */

import { useState } from "react";
import type { D } from "../../domain/types";
import { useAuth } from "../../state/AuthContext";
import { useToast } from "../../state/ToastContext";
import { PasswordDialog } from "../../auth/PasswordDialog";
import { OtpDialog } from "../../auth/OtpDialog";
import { HomePage } from "../../pages/HomePage";
import { AuditPage } from "../../pages/AuditPage";
import { CatalogPage } from "../../pages/CatalogPage";
import { SystemPage } from "../../pages/SystemPage";
import { AdminPage } from "../../pages/admin/AdminPage";
import { ImportPage } from "../../pages/import/ImportPage";
import { RegistryPage } from "../../pages/registry/RegistryPage";
import type { PageId } from "./navigation";
import { Sidebar } from "./Sidebar";
import { Topbar } from "./Topbar";

/**
 * Показывает боковое меню, верхнюю панель и выбранную страницу.
 */
export function AppShell({
  night,
  onToggleTheme,
}: {
  night: boolean;
  onToggleTheme: () => void;
}) {
  const { user, logout, can, globalRight } = useAuth();
  const { reportError } = useToast();
  const [page, setPage] = useState<PageId>("home");
  const [filter, setFilter] = useState<D | null>(null);
  const [mobile, setMobile] = useState(false);
  const [pass, setPass] = useState(false);
  const [otp, setOtp] = useState(false);

  /**
   * Переходит к странице и передаёт необязательный фильтр реестра.
   */
  function go(id: PageId, f?: D | null) {
    setFilter(f ?? null);
    setPage(id);
    setMobile(false);
  }

  return (
    <div className={"shell " + (mobile ? "mobile" : "")}>
      <Sidebar
        page={page}
        user={user}
        access={{ can, globalRight }}
        onNavigate={go}
        onPassword={() => setPass(true)}
        onOtp={() => setOtp(true)}
        onLogout={() => void logout().catch(reportError)}
      />
      <main>
        <Topbar
          page={page}
          dept={user.Dept}
          night={night}
          onToggleMenu={() => setMobile(!mobile)}
          onToggleTheme={onToggleTheme}
        />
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
      {pass && <PasswordDialog close={() => setPass(false)} />}
      {otp && <OtpDialog close={() => setOtp(false)} />}
    </div>
  );
}
