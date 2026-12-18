/**
 * Поле ввода значения карточки SIM-карты.
 */

import { states } from "../domain/card";
import type { D } from "../domain/types";
import { useAuth } from "../state/AuthContext";

/**
 * Поле значения карточки. Для статуса и подразделения показывает список.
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
  const { user } = useAuth();
  if (j === 10 || j === 11)
    return (
      <select
        disabled={disabled || (j === 11 && !!user.Dept)}
        value={value}
        onChange={(e) => set(e.target.value)}
      >
        {(j === 10
          ? states
          : user.Dept
            ? [user.Dept]
            : ["", ...(cat?.[11] || []).map((a: D) => a.name)]
        ).map((v) => (
          <option key={v} value={v}>
            {v || "Без подразделения"}
          </option>
        ))}
      </select>
    );
  return (
    <>
      <input
        list={"v" + j}
        disabled={disabled}
        value={value}
        onChange={(e) => set(e.target.value)}
        required={j === 1}
        pattern={j === 1 ? "[0-9]{10}" : undefined}
        placeholder={j === 1 ? "10 цифр" : j === 3 ? "10.0.0.1" : ""}
      />
      {cat?.[j] && (
        <datalist id={"v" + j}>
          {cat[j].map((a: D) => (
            <option key={a.name}>{a.name}</option>
          ))}
        </datalist>
      )}
    </>
  );
}
