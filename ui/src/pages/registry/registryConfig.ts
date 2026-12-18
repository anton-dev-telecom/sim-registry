import type { CSSProperties } from "react";
import { order } from "../../domain/card";
import type { D } from "../../domain/types";

export const COLUMN_WIDTHS = [
  260, 155, 227, 169, 160, 192, 185, 210, 210, 128, 165, 200, 170,
];

export function registryStorageKey(login: string): string {
  return "tbl3." + login;
}

export function defaultRegistryConfig(): D {
  return { cols: order, pins: [1], hide: [], width: {} };
}

export function loadRegistryConfig(key: string): D {
  return (
    JSON.parse(localStorage.getItem(key) || "null") || defaultRegistryConfig()
  );
}

export function visibleColumns(conf: D): number[] {
  return [
    ...conf.pins,
    ...conf.cols.filter((i: number) => !conf.pins.includes(i)),
  ].filter((i: number) => !conf.hide.includes(i));
}

export function columnWidth(conf: D, i: number): number {
  return conf.width[i] || COLUMN_WIDTHS[i];
}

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
