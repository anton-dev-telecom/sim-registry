/**
 * Контекст авторизации, профиля и прав пользователя.
 */

import {
  createContext,
  ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
} from "react";
import { setUnauthorizedHandler } from "../api/client";
import { getMe, logout as logoutRequest } from "../api/auth";
import type { D } from "../domain/types";

/**
 * Состояние авторизации: загрузка, анонимный доступ или вход выполнен.
 */
type AuthState =
  | { status: "loading" }
  | { status: "anonymous" }
  | { status: "authenticated"; user: D };

/**
 * Значения контекста авторизации.
 */
export type AuthContextValue = {
  status: AuthState["status"];
  user: D;
  refresh: () => Promise<void>;
  logout: () => Promise<void>;
  expire: () => void;
  can: (key: string) => boolean;
  globalRight: (key: string) => boolean;
};

const AuthContext = createContext<AuthContextValue | null>(null);

/**
 * Провайдер состояния авторизации. Загружает пользователя и следит за истечением сеанса.
 */
export function AuthProvider({
  children,
  onError,
}: {
  children: ReactNode;
  onError?: (e: unknown) => void;
}) {
  const [state, setState] = useState<AuthState>({ status: "loading" });

  /**
   * Переводит интерфейс в анонимное состояние без запроса к серверу.
   */
  const expire = useCallback(() => {
    setState({ status: "anonymous" });
  }, []);

  /**
   * Перезагружает текущего пользователя и обновляет состояние входа.
   */
  const refresh = useCallback(async () => {
    try {
      const user = await getMe();
      setState(
        user.Login
          ? { status: "authenticated", user }
          : { status: "anonymous" },
      );
    } catch (e) {
      setState({ status: "anonymous" });
      const message = e instanceof Error ? e.message : "";
      if (!message.includes("Сеанс")) onError?.(e);
    }
  }, [onError]);

  useEffect(() => {
    setUnauthorizedHandler(expire);
    return () => setUnauthorizedHandler(null);
  }, [expire]);

  useEffect(() => {
    // Load the current user once on startup.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    void refresh();
  }, [refresh]);

  /**
   * Завершает сеанс на сервере и очищает состояние входа.
   */
  const logout = useCallback(async () => {
    await logoutRequest();
    expire();
  }, [expire]);

  /**
   * Формирует значения контекста и проверки прав.
   */
  const value = useMemo<AuthContextValue>(() => {
    const user = state.status === "authenticated" ? state.user : {};
    const can = (key: string) =>
      !!user.Rights?.includes("*") || !!user.Rights?.includes(key);
    const globalRight = (key: string) => !user.Dept && can(key);
    return {
      status: state.status,
      user,
      refresh,
      logout,
      expire,
      can,
      globalRight,
    };
  }, [state, refresh, logout, expire]);

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

/**
 * Возвращает контекст авторизации.
 * @returns Текущее состояние входа, пользователь и проверки прав.
 * @throws Error если хук вызван вне AuthProvider.
 */
export function useAuth() {
  const context = useContext(AuthContext);
  if (!context) throw new Error("useAuth must be used within AuthProvider");
  return context;
}
