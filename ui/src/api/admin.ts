/**
 * Запросы управления пользователями, ролями и сеансами.
 */

import { request } from "./client";
import type { AdminData, D } from "../domain/types";

/**
 * Загружает данные раздела администрирования.
 * @returns Пользователи, роли, сеансы и признак LDAP.
 */
export function getAdmin(): Promise<AdminData> {
  return request("admin");
}

/**
 * Создаёт или обновляет учётную запись.
 * @param user - Данные пользователя.
 */
export function saveUser(user: D): Promise<void> {
  return request("users", user, "PUT");
}

/**
 * Создаёт или обновляет роль и её права.
 * @param role - Данные роли.
 */
export function saveRole(role: D): Promise<void> {
  return request("roles", role, "PUT");
}

/**
 * Завершает указанный сеанс.
 * @param id - Идентификатор сеанса.
 */
export function deleteSession(id: number): Promise<void> {
  return request("sessions", { id }, "DELETE");
}
