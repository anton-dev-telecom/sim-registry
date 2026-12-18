/**
 * Запросы реестра SIM-карт.
 */

import { request } from "./client";
import type { Card, CardsPage } from "../domain/card";
import type {
  CardHistory,
  CardsQuery,
  ValueOption,
} from "../domain/types";

/**
 * Загружает страницу карточек по поиску, фильтрам и сортировке.
 * @param body - Параметры запроса.
 * @returns Страница карточек и общее число записей.
 */
export function queryCards(body: CardsQuery): Promise<CardsPage> {
  return request("query", body);
}

/**
 * Создаёт или обновляет карточку SIM-карты.
 * @param card - Данные карточки. Нулевой ID создаёт новую запись.
 */
export function saveCard(card: Card): Promise<void> {
  return request("cards", card, card.ID ? "PUT" : "POST");
}

/**
 * Выгружает карточки в файл Excel.
 * @param body - Параметры поиска и фильтрации.
 */
export function exportCards(body: CardsQuery): Promise<void> {
  return request("export", body);
}

/**
 * Загружает историю изменений карточки.
 * @param id - Идентификатор карточки.
 * @returns Привязки SIM и события.
 */
export function getHistory(id: number): Promise<CardHistory> {
  return request("history?id=" + id);
}

/**
 * Ищет значения столбца для фильтра.
 * @param col - Индекс поля.
 * @param query - Строка поиска.
 * @returns Найденные значения.
 */
export function getValues(col: number, query: string): Promise<ValueOption[]> {
  return request("values?col=" + col + "&q=" + encodeURIComponent(query));
}

/**
 * Меняет выбранные карточки одним значением.
 * @param cards - Выбранные карточки.
 * @param field - Индекс поля.
 * @param value - Новое значение.
 */
export function bulkEdit(
  cards: Card[],
  field: number,
  value: string,
): Promise<void> {
  return request("bulk", { cards, field, value });
}
