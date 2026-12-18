import { useEffect, useState } from "react";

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
