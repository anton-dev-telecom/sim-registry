/**
 * Форматирование чисел и дат для интерфейса.
 */

/**
 * Форматирует число по правилам русской локали.
 * @param n - Исходное число.
 * @returns Число с разделителями разрядов.
 */
export const fmt = (n: number) => n.toLocaleString("ru-RU");

/**
 * Форматирует дату и время по правилам русской локали.
 * @param v - Строка даты или времени.
 * @returns Дата и время в коротком формате.
 */
export const date = (v: string) =>
  new Date(v).toLocaleString("ru-RU", {
    dateStyle: "short",
    timeStyle: "short",
  });
