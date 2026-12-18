/**
 * Хук светлой и тёмной темы интерфейса.
 */

import { useEffect, useState } from "react";

/**
 * Управляет темой оформления и сохраняет выбор в localStorage.
 * @returns Текущая тема и функция её переключения.
 */
export function useTheme() {
  const [night, setNight] = useState(localStorage.theme === "dark");

  useEffect(() => {
    document.documentElement.dataset.theme = night ? "dark" : "light";
    localStorage.theme = night ? "dark" : "light";
  }, [night]);

  return {
    night,
    toggleTheme: () => setNight((value) => !value),
  };
}
