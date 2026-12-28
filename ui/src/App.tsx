/**
 * Корневой компонент приложения и выбор экрана по настройке и состоянию входа.
 */

import { useEffect, useState } from "react";
import { ChevronRight } from "lucide-react";
import { AuthProvider, useAuth } from "./state/AuthContext";
import { ToastProvider, useToast } from "./state/ToastContext";
import { LoginPage } from "./auth/LoginPage";
import { SetupPage } from "./auth/SetupPage";
import { getSetupStatus, type SetupStatus } from "./api/setup";
import { Brand } from "./components/Brand";
import { AppShell } from "./components/layout/AppShell";
import { useTheme } from "./hooks/useTheme";

/**
 * Корневой компонент приложения. Подключает уведомления и проверку первичной настройки.
 */
export function App() {
  return (
    <ToastProvider>
      <SetupGate />
    </ToastProvider>
  );
}

/**
 * Проверяет статус первичной настройки до подключения провайдера авторизации.
 */
function SetupGate() {
  const { reportError } = useToast();
  const [status, setStatus] = useState<SetupStatus | null>(null);
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    let active = true;
    getSetupStatus().then(
      (s) => {
        if (!active) return;
        setStatus(s);
        setFailed(false);
      },
      (e: unknown) => {
        if (!active) return;
        setStatus(null);
        setFailed(true);
        reportError(e);
      },
    );
    return () => {
      active = false;
    };
  }, [attempt, reportError]);

  if (!status) {
    if (failed) {
      return (
        <div className="login">
          <form
            onSubmit={(e) => {
              e.preventDefault();
              setFailed(false);
              setAttempt((n) => n + 1);
            }}
          >
            <Brand />
            <h1>Нет подключения к серверу</h1>
            <p>Не удалось проверить статус первичной настройки.</p>
            <button type="submit" className="primary">
              Повторить <ChevronRight />
            </button>
          </form>
        </div>
      );
    }
    return <p>Подключение…</p>;
  }
  if (status.required) return <SetupPage passwordMin={status.password_min} />;
  return <AuthRoot />;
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
