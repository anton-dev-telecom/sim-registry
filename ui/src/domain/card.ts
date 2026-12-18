import type { D } from "./types";

export type Card = { ID: number; Version: number; V: string[] };

export type CardsPage = { total: number; items: Card[] };

export const fields = [
  "Назначение",
  "№ телефона",
  "ICC",
  "IP-адрес",
  "Оператор",
  "Тариф",
  "Место установки",
  "Документооборот",
  "Примечание",
  "ПЭУ",
  "Статус",
  "Подразделение",
  "Устройство",
];

export const order = [1, 10, 4, 5, 3, 2, 11, 6, 12, 0, 9, 7, 8];

export const states = ["Активна", "Блокировка", "Резерв", "Архив"];

export const sets = [4, 5, 11, 6, 12];

export const colors = [
  "#247361",
  "#4c7fde",
  "#da963b",
  "#7261bc",
  "#3fa7b4",
  "#d96b54",
  "#96af62",
  "#6b7b90",
];

export const modes: D = {
  contains: "Содержит",
  not: "Не содержит",
  eq: "Равно",
  neq: "Не равно",
  start: "Начинается с",
  end: "Заканчивается на",
  empty: "Пусто",
  filled: "Заполнено",
  list: "Выбрать значения",
};
