/**
 * Модальный диалог на элементе dialog.
 */

import { ReactNode, useEffect, useRef } from "react";
import { X } from "lucide-react";

/**
 * Открывает модальный диалог с заголовком и кнопкой закрытия.
 */
export function Dialog(p: {
  title: string;
  close: () => void;
  children: ReactNode;
  small?: boolean;
}) {
  const el = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    el.current!.showModal();
  }, []);
  return (
    <dialog ref={el} className={p.small ? "small" : ""} onCancel={p.close}>
      <header>
        <h2>{p.title}</h2>
        <button className="icon" onClick={p.close} title="Закрыть">
          <X />
        </button>
      </header>
      {p.children}
    </dialog>
  );
}
