/**
 * Фирменный знак приложения.
 */

import { CardSim } from "lucide-react";

/**
 * Показывает название «Реестр SIM» со значком SIM-карты.
 */
export function Brand() {
  return (
    <div className="brand">
      <i>
        <CardSim size={24} />
      </i>
      Реестр SIM
    </div>
  );
}
