/**
 * Запросы справочников.
 */

import { request } from "./client";
import type { Catalog } from "../domain/types";

/**
 * Загружает все справочники.
 * @returns Значения справочников по индексам полей.
 */
export function getCatalog(): Promise<Catalog> {
  return request("catalog");
}

/**
 * Добавляет значение в справочник.
 * @param name - Название значения.
 * @param col - Индекс поля.
 */
export function addCatalogItem(name: string, col: number): Promise<void> {
  return request("catalog", { name, col }, "POST");
}

/**
 * Удаляет значение из справочника.
 * @param name - Название значения.
 * @param col - Индекс поля.
 */
export function deleteCatalogItem(name: string, col: number): Promise<void> {
  return request("catalog", { name, col }, "DELETE");
}
