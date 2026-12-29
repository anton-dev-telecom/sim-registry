/**
 * Поле выбора значения карточки SIM-карты.
 */

import { sets, states } from "../domain/card";
import type { D } from "../domain/types";
import { useAuth } from "../state/AuthContext";

/**
 * Поле значения карточки. Показывает список для статуса и полей справочников.
 */
export function CardCombo({
  j,
  value,
  set,
  disabled = false,
  cat,
}: {
  j: number;
  value: string;
  set: (value: string) => void;
  disabled?: boolean;
  cat?: D | null;
}) {
  const { user, can } = useAuth();
  const archive = can("archive");
  if (j === 10 || sets.includes(j)) {
    const items: D[] = cat?.[j] || [];
    const options =
      j === 10
        ? archive
          ? [...states]
          : states.filter((s) => s !== "Архив")
        : j === 11 && user.Dept
          ? [user.Dept]
          : ["", ...items.map((a) => a.name)];
    if (value && !options.includes(value)) options.push(value);
    return (
      <select
        disabled={
          disabled ||
          (j === 11 && !!user.Dept) ||
          (j === 10 && !archive && value === "Архив")
        }
        value={value}
        onChange={(e) => set(e.target.value)}
      >
        {options.map((v) => (
          <option key={v} value={v}>
            {v || (j === 11 ? "Без подразделения" : "Не указано")}
          </option>
        ))}
      </select>
    );
  }
  return (
    <input
      disabled={disabled}
      value={value}
      onChange={(e) => set(e.target.value)}
      required={j === 1}
      pattern={j === 1 ? "[0-9]{10}" : undefined}
      placeholder={j === 1 ? "10 цифр" : j === 3 ? "10.0.0.1" : ""}
    />
  );
}
