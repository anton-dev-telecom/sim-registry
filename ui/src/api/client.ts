/**
 * HTTP-клиент API. Добавляет заголовок X-Registry и обрабатывает ошибки.
 */

/**
 * Обработчик истечения сеанса. Клиент вызывает его при ответе 401.
 */
export type UnauthorizedHandler = () => void;

/**
 * Текущий обработчик ответа 401. Его устанавливает AuthProvider.
 */
let unauthorizedHandler: UnauthorizedHandler | null = null;

/**
 * Устанавливает обработчик истечения сеанса.
 * @param handler - Функция обработки ответа 401 или null.
 */
export function setUnauthorizedHandler(handler: UnauthorizedHandler | null) {
  unauthorizedHandler = handler;
}

/**
 * Отправляет запрос к API и возвращает результат.
 * @param path - Путь API без префикса /api/.
 * @param body - Тело запроса или данные формы.
 * @param method - HTTP-метод. По умолчанию GET или POST.
 * @returns Ответ сервера. Для выгрузки файла возвращает undefined.
 * @throws Error с текстом ответа сервера.
 */
export async function request<T = unknown>(
  path: string,
  body?: unknown,
  method?: string,
): Promise<T> {
  const r = await fetch("/api/" + path, {
    method: method || (body ? "POST" : "GET"),
    headers:
      body && !(body instanceof FormData)
        ? { "X-Registry": "sim", "Content-Type": "application/json" }
        : { "X-Registry": "sim" },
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
