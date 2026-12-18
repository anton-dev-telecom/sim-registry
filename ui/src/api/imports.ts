/**
 * Запросы импорта Excel и истории загрузок.
 */

import { request } from "./client";
import type { D } from "../domain/types";

/**
 * Загружает историю загрузок Excel.
 * @returns Список пакетов импорта.
 */
export function getBatches(): Promise<D[]> {
  return request("batches");
}

/**
 * Создаёт данные формы для предпросмотра импорта.
 * @param file - Файл Excel.
 * @param mode - Режим импорта.
 * @returns Данные формы с файлом и режимом.
 */
function previewForm(file: File, mode: string): FormData {
  const form = new FormData();
  form.append("file", file);
  form.append("mode", mode);
  return form;
}

/**
 * Загружает заголовки столбцов файла Excel.
 * @param file - Файл Excel.
 * @param mode - Режим импорта.
 * @returns Заголовки, число строк и сопоставление столбцов.
 */
export function previewHeaders(file: File, mode: string): Promise<D> {
  const form = previewForm(file, mode);
  form.append("stage", "headers");
  return request("preview", form);
}

/**
 * Проверяет файл Excel с выбранным сопоставлением столбцов.
 * @param file - Файл Excel.
 * @param mode - Режим импорта.
 * @param mapping - Индексы столбцов для полей карточки.
 * @returns Результаты проверки.
 */
export function previewImport(
  file: File,
  mode: string,
  mapping: number[],
): Promise<D> {
  const form = previewForm(file, mode);
  form.append("mapping", JSON.stringify(mapping));
  return request("preview", form);
}

/**
 * Выгружает отчёт о проверке импорта.
 * @param id - Идентификатор предпросмотра.
 * @param type - Тип отчёта: duplicates или errors.
 */
export function downloadReport(id: number, type: string): Promise<void> {
  return request("report?id=" + id + "&type=" + type);
}

/**
 * Применяет проверенный импорт.
 * @param id - Идентификатор предпросмотра.
 */
export function applyImport(id: number): Promise<void> {
  return request("apply", { id });
}

/**
 * Отменяет применённый импорт.
 * @param id - Идентификатор пакета импорта.
 */
export function undoImport(id: number): Promise<void> {
  return request("undo", { id });
}
