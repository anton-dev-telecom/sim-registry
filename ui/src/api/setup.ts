/**
 * Запросы статуса и выполнения первичной настройки.
 */

import { request } from "./client";

/**
 * Статус первичной настройки. password_min приходит при required=true.
 */
export type SetupStatus = {
  required: boolean;
  password_min?: number;
};

/**
 * Загружает статус первичной настройки.
 * @returns Признак необходимости настройки и минимальная длина пароля.
 */
export function getSetupStatus(): Promise<SetupStatus> {
  return request("setup");
}

/**
 * Создаёт первого администратора с указанным логином и паролем.
 * @param login - Логин первого администратора.
 * @param password - Пароль первого администратора.
 * @returns Ответ сервера с признаком успешного создания.
 */
export function createInitialAdmin(
  login: string,
  password: string,
): Promise<{ success: boolean }> {
  return request("setup", { login, password });
}
