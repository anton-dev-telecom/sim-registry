/**
 * Запрос сводки для обзора реестра.
 */

import { request } from "./client";
import type { Summary } from "../domain/types";

/**
 * Загружает сводку по статусам, операторам и тарифам.
 * @returns Данные обзора.
 */
export function getSummary(): Promise<Summary> {
  return request("summary");
}
