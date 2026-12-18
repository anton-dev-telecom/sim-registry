import { ReactNode } from "react";

export function Title({ text, children }: { text: string; children?: ReactNode }) {
  return (
    <div className="line title">
      <h1>{text}</h1>
      <span className="grow" />
      {children}
    </div>
  );
}
