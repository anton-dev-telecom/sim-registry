export type UnauthorizedHandler = () => void;

let unauthorizedHandler: UnauthorizedHandler | null = null;

export function setUnauthorizedHandler(handler: UnauthorizedHandler | null) {
  unauthorizedHandler = handler;
}

export async function request<T = unknown>(
  path: string,
  body?: unknown,
  method?: string,
): Promise<T> {
  const r = await fetch("/api/" + path, {
    method: method || (body ? "POST" : "GET"),
    headers:
      body && !(body instanceof FormData)
        ? { "X-Registry": "3", "Content-Type": "application/json" }
        : { "X-Registry": "3" },
    body: body instanceof FormData ? body : JSON.stringify(body),
  });
  if (!r.ok) {
    if (r.status === 401 && path !== "login") unauthorizedHandler?.();
    throw Error(await r.text());
  }
  if (r.headers.get("Content-Disposition")) {
    const link = document.createElement("a");
    link.download = r.headers.get("Content-Disposition")!.split("filename=")[1];
    link.href = URL.createObjectURL(await r.blob());
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 60000);
    return undefined as T;
  }
  return r.json() as Promise<T>;
}
