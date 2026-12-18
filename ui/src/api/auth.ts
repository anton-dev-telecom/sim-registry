/**
 * Запросы входа, профиля и настроек безопасности.
 */

import { request } from "./client";
import type { D, LoginResponse } from "../domain/types";

/**
 * Отправляет логин и пароль.
 * @param form - Форма входа с полями login, password и code.
 * @returns Результат входа с признаком запроса одноразового кода.
 */
export function login(form: HTMLFormElement): Promise<LoginResponse> {
  return request("login", Object.fromEntries(new FormData(form)));
}

/**
 * Загружает текущего пользователя.
 * @returns Данные пользователя или пустой объект.
 */
export function getMe(): Promise<D> {
  return request("me");
}

/**
 * Завершает текущий сеанс.
 */
export function logout(): Promise<void> {
  return request("logout", {});
}

/**
 * Включает или отключает двухфакторную защиту.
 * @param payload - Секрет, одноразовый код и пароль пользователя.
 */
export function saveOtp(payload: {
  secret: string;
  code: string;
  password: string;
}): Promise<void> {
  return request("otp", payload);
}

/**
 * Меняет пароль текущего пользователя.
 * @param form - Форма со старым паролем, новым паролем и кодом.
 */
export function changePassword(form: HTMLFormElement): Promise<void> {
  return request("password", Object.fromEntries(new FormData(form)));
}
