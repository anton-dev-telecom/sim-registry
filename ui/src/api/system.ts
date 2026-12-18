/**
 * Запросы состояния системы и резервных копий.
 */

import { request } from "./client";
import type { SystemData } from "../domain/types";

/**
 * Загружает состояние системы.
 * @returns Версия базы, метрики и список резервных копий.
 */
export function getSystem(): Promise<SystemData> {
  return request("system");
}

/**
 * Создаёт резервную копию на сервере.
 */
export function createBackup(): Promise<void> {
  return request("backup", {});
}
