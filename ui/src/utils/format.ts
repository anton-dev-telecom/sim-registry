export const fmt = (n: number) => n.toLocaleString("ru-RU");

export const date = (v: string) =>
  new Date(v).toLocaleString("ru-RU", {
    dateStyle: "short",
    timeStyle: "short",
  });
