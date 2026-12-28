/**
 * Запросы состояния системы.
 */

import { request } from "./client";
import type { SystemData } from "../domain/types";

/**
 * Загружает состояние системы.
 * @returns Версия приложения, версия базы и метрики.
 */
export function getSystem(): Promise<SystemData> {
  return request("system");
}
