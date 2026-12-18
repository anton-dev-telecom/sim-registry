import { request } from "./client";
import type { Card, CardsPage } from "../domain/card";
import type {
  CardHistory,
  CardsQuery,
  ValueOption,
} from "../domain/types";

export function queryCards(body: CardsQuery): Promise<CardsPage> {
  return request("query", body);
}

export function saveCard(card: Card): Promise<void> {
  return request("cards", card, card.ID ? "PUT" : "POST");
}

export function exportCards(body: CardsQuery): Promise<void> {
  return request("export", body);
}

export function getHistory(id: number): Promise<CardHistory> {
  return request("history?id=" + id);
}

export function getValues(col: number, query: string): Promise<ValueOption[]> {
  return request("values?col=" + col + "&q=" + encodeURIComponent(query));
}

export function bulkEdit(
  cards: Card[],
  field: number,
  value: string,
): Promise<void> {
  return request("bulk", { cards, field, value });
}
