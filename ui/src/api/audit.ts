/**
 * Запрос журнала действий.
 */

import { request } from "./client";
import type { D } from "../domain/types";

/**
 * Загружает страницу журнала действий.
 * @param page - Номер страницы.
 * @param query - Строка поиска.
 * @returns Записи журнала.
 */
export function listAudit(page: number, query: string): Promise<D[]> {
  return request("audit?page=" + page + "&q=" + encodeURIComponent(query));
}
