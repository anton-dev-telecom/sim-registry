/**
 * Хук загрузки данных с повтором по счётчику ревизии.
 */

import { useEffect, useState } from "react";

/**
 * Пустой обработчик ошибок по умолчанию.
 */
const noop = () => {};

/**
 * Загружает данные при монтировании и изменении ревизии.
 * @template T - Тип данных.
 * @param load - Функция загрузки.
 * @param revision - Счётчик для повторной загрузки.
 * @param onError - Обработчик ошибок.
 * @returns Данные или null до завершения загрузки.
 */
export function useData<T>(
  load: () => Promise<T>,
  revision = 0,
  onError: (e: unknown) => void = noop,
): T | null {
  const [data, set] = useState<T | null>(null);
  useEffect(() => {
    let alive = true;
    load()
      .then((x) => {
        if (alive) set(x);
      })
      .catch(onError);
    return () => {
      alive = false;
    };
  }, [load, revision, onError]);
  return data;
}
