/**
 * Конфигурация столбцов реестра и сохранение настроек.
 */

import type { CSSProperties } from "react";
import { order } from "../../domain/card";
import type { D } from "../../domain/types";

/**
 * Ширина столбцов по умолчанию в пикселях по индексам полей.
 */
export const COLUMN_WIDTHS = [
  260, 155, 227, 169, 160, 192, 185, 210, 210, 128, 165, 200, 170,
];

/**
 * Возвращает ключ localStorage для настроек пользователя.
 * @param login - Логин пользователя.
 * @returns Ключ хранения настроек таблицы.
 */
export function registryStorageKey(login: string): string {
  return "tbl3." + login;
}

/**
 * Возвращает конфигурацию столбцов по умолчанию.
 * @returns Объект с порядком, закреплением, скрытием и шириной столбцов.
 */
export function defaultRegistryConfig(): D {
  return { cols: order, pins: [1], hide: [], width: {} };
}

/**
 * Загружает конфигурацию столбцов из localStorage.
 * @param key - Ключ хранения настроек.
 * @returns Сохранённая или конфигурация по умолчанию.
 */
export function loadRegistryConfig(key: string): D {
  return (
    JSON.parse(localStorage.getItem(key) || "null") || defaultRegistryConfig()
  );
}

/**
 * Возвращает видимые столбцы в порядке показа.
 * @param conf - Конфигурация столбцов.
 * @returns Индексы видимых полей.
 */
export function visibleColumns(conf: D): number[] {
  return [
    ...conf.pins,
    ...conf.cols.filter((i: number) => !conf.pins.includes(i)),
  ].filter((i: number) => !conf.hide.includes(i));
}

/**
 * Возвращает ширину столбца.
 * @param conf - Конфигурация столбцов.
 * @param i - Индекс поля.
 * @returns Ширина в пикселях.
 */
export function columnWidth(conf: D, i: number): number {
  return conf.width[i] || COLUMN_WIDTHS[i];
}

/**
 * Возвращает стиль закреплённого столбца.
 * @param conf - Конфигурация столбцов.
 * @param visible - Видимые столбцы.
 * @param check - Признак столбца выбора карточек.
 * @param i - Индекс поля.
 * @returns CSS-стили закрепления или пустой объект.
 */
export function stickyStyle(
  conf: D,
  visible: number[],
  check: boolean,
  i: number,
): CSSProperties {
  return conf.pins.includes(i)
    ? {
        position: "sticky",
        left:
          (check ? 46 : 0) +
          visible
            .slice(0, visible.indexOf(i))
            .reduce((n, j) => n + columnWidth(conf, j), 0),
      }
    : {};
}
