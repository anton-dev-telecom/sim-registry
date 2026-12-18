/**
 * Корневой компонент приложения и выбор экрана по состоянию входа.
 */

import { AuthProvider, useAuth } from "./state/AuthContext";
import { ToastProvider, useToast } from "./state/ToastContext";
import { LoginPage } from "./auth/LoginPage";
import { AppShell } from "./components/layout/AppShell";
import { useTheme } from "./hooks/useTheme";

/**
 * Корневой компонент приложения. Подключает провайдеры уведомлений и авторизации.
 */
export function App() {
  return (
    <ToastProvider>
      <AuthRoot />
    </ToastProvider>
  );
}

/**
 * Связывает провайдер авторизации с системой уведомлений.
 */
function AuthRoot() {
  const { reportError } = useToast();
  return (
    <AuthProvider onError={reportError}>
      <AppContent />
    </AuthProvider>
  );
}

/**
 * Показывает загрузку, форму входа или рабочую область по состоянию авторизации.
 */
function AppContent() {
  const { status, refresh } = useAuth();
  const { night, toggleTheme } = useTheme();
  if (status === "loading") return <p>Подключение…</p>;
  if (status === "anonymous") return <LoginPage reload={refresh} />;
  return <AppShell night={night} onToggleTheme={toggleTheme} />;
}
