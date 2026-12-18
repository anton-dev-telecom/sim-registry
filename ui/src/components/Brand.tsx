/**
 * Фирменный знак приложения.
 */

import { CardSim } from "lucide-react";

/**
 * Показывает название «Реестр SIM 3.0» со значком SIM-карты.
 */
export function Brand() {
  return (
    <div className="brand">
      <i>
        <CardSim size={24} />
      </i>
      Реестр SIM <small>3.0</small>
    </div>
  );
}
