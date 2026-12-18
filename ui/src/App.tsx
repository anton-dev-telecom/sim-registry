import { AuthProvider, useAuth } from "./state/AuthContext";
import { ToastProvider, useToast } from "./state/ToastContext";
import { LoginPage } from "./auth/LoginPage";
import { AppShell } from "./components/layout/AppShell";
import { useTheme } from "./hooks/useTheme";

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
  const { status, refresh } = useAuth();
  const { night, toggleTheme } = useTheme();
  if (status === "loading") return <p>Подключение…</p>;
  if (status === "anonymous") return <LoginPage reload={refresh} />;
  return <AppShell night={night} onToggleTheme={toggleTheme} />;
}
