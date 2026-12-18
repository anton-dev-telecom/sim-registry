# План разбиения `ui/` на модули

Цель: разложить монолитный `ui/app.tsx` (2159 строк) на слои и компоненты, отделить API-вызовы от интерфейса, убрать глобальное изменяемое состояние и сохранить текущее поведение, тексты, API-контракты и CSS-классы.

## Принципы

- Каждый шаг — отдельный коммит, после которого проходят `npm run lint`, `npm test` (`tsc`) и `npm run build`.
- Новые зависимости и тестовый раннер не добавляем, роутер не вводим.
- URL, HTTP-методы, тело запросов, русские строки и разметка не меняются.
- `ui/app.css` переносится в `ui/src/styles/app.css` одним файлом без разбиения и правки селекторов.
- Сгенерированные `web/app.js`, `web/app.css`, `web/*.woff2` не коммитятся.
- Промежуточные коммиты оставляют рабочее приложение: старый код переносится частями, без временно сломанных экранов.
- Общая проверка каждого шага:

```sh
cd ui
npm run lint
npm test
npm run build
```

Дополнительные проверки для шага указаны явно. Финальная проверка Go-части выполняется на последнем шаге.

## Целевая структура

```text
ui/
├── src/
│   ├── main.tsx
│   ├── App.tsx
│   ├── api/
│   │   ├── client.ts
│   │   ├── auth.ts
│   │   ├── cards.ts
│   │   ├── catalog.ts
│   │   ├── imports.ts
│   │   ├── admin.ts
│   │   ├── audit.ts
│   │   ├── system.ts
│   │   └── dashboard.ts
│   ├── domain/
│   │   ├── card.ts
│   │   ├── permissions.ts
│   │   └── types.ts
│   ├── state/
│   │   ├── AuthContext.tsx
│   │   └── ToastContext.tsx
│   ├── hooks/
│   │   └── useData.ts
│   ├── components/
│   │   ├── Brand.tsx
│   │   ├── Dialog.tsx
│   │   ├── Do.tsx
│   │   ├── Empty.tsx
│   │   ├── Title.tsx
│   │   ├── Pager.tsx
│   │   ├── EventsTable.tsx
│   │   ├── CardCombo.tsx
│   │   ├── CardEditDialog.tsx
│   │   └── layout/
│   │       ├── AppShell.tsx
│   │       ├── Sidebar.tsx
│   │       ├── Topbar.tsx
│   │       └── navigation.ts
│   ├── auth/
│   │   ├── LoginPage.tsx
│   │   ├── PasswordDialog.tsx
│   │   └── OtpDialog.tsx
│   ├── pages/
│   │   ├── HomePage.tsx
│   │   ├── AuditPage.tsx
│   │   ├── CatalogPage.tsx
│   │   ├── SystemPage.tsx
│   │   ├── registry/
│   │   │   ├── RegistryPage.tsx
│   │   │   ├── RegistryToolbar.tsx
│   │   │   ├── RegistryTable.tsx
│   │   │   ├── ColumnsDialog.tsx
│   │   │   ├── FilterDialog.tsx
│   │   │   ├── BulkEditDialog.tsx
│   │   │   ├── registryConfig.ts
│   │   │   ├── useRegistryPreferences.ts
│   │   │   └── useRegistryQuery.ts
│   │   ├── import/
│   │   │   ├── ImportPage.tsx
│   │   │   ├── ImportDropzone.tsx
│   │   │   ├── ImportMapping.tsx
│   │   │   ├── ImportPreview.tsx
│   │   │   └── ImportHistory.tsx
│   │   └── admin/
│   │       ├── AdminPage.tsx
│   │       ├── UserDialog.tsx
│   │       └── RoleDialog.tsx
│   └── styles/
│       └── app.css
├── tsconfig.json
├── package.json
└── eslint.config.mjs
```

## Шаги

### 1. Перенести точку входа в `src/`

Коммит: `Move UI entry point into src`

- Создать `src/main.tsx`: импорт шрифта и `src/styles/app.css`, `createRoot(<App />)`.
- Перенести `ui/app.tsx` в `src/App.tsx`, удалить из него bootstrap и экспортировать `App`.
- Перенести `ui/app.css` в `src/styles/app.css` без изменений.
- В `package.json` поменять entry esbuild на `src/main.tsx`; выход оставить `../web/app.js`.
- В `tsconfig.json` заменить `include` на `["src"]`.
- В `AGENTS.md` обновить путь к UI-исходникам.

Проверка шага: старые `ui/app.tsx` и `ui/app.css` удалены; после сборки обновляются `web/app.js` и `web/app.css`; поведение и внешний вид не изменились.

### 2. Вынести API-слой и доменные типы

Коммит: `Extract UI API layer and domain types`

- Создать `domain/types.ts` (`D`, общие типы), `domain/card.ts` (`Card`, поля, порядок, статусы, наборы, цвета), `domain/permissions.ts` (`perms`).
- Создать `api/client.ts`: `fetch`, заголовок `X-Registry: 3`, JSON/FormData, разбор текста ошибки, скачивание по `Content-Disposition`, подписка на `401` с исключением `login`.
- Создать доменные модули `api/auth.ts`, `api/cards.ts`, `api/catalog.ts`, `api/imports.ts`, `api/admin.ts`, `api/audit.ts`, `api/system.ts`, `api/dashboard.ts` с типизированными функциями запросов.
- Создать `hooks/useData.ts`; компоненты получают данные через функции API, а не через строки URL.
- Заменить все вызовы `api(...)`, склейку URL и сборку `FormData` в `App.tsx` на функции из `src/api`.
- Обработчик `401` пока подключить к существующей функции `expire` через `setUnauthorizedHandler`.

Проверка шага: вне `src/api` нет `fetch(`, `/api/`, `FormData` и вызовов старого `api(...)`; запросы и скачивания файлов работают как раньше.

### 3. Добавить `AuthContext`

Коммит: `Add AuthContext and remove global session state`

- Создать `state/AuthContext.tsx`: состояния загрузки/анонимного/авторизованного пользователя, `refresh`, `logout`, `expire`, `can`, `globalRight`.
- Подключить обработчик `401` клиента внутри провайдера.
- Удалить глобальные `me` и `expire`; компоненты получают пользователя и права через `useAuth`.
- Обновление OTP выполнять через `refresh()`, не мутируя объект пользователя.
- Обернуть приложение в `AuthProvider`.

Проверка шага: в `src` нет модульных переменных `me` и `expire`; вход, выход, истечение сессии и переключение 2FA сохраняют поведение.

### 4. Добавить `ToastContext`

Коммит: `Add ToastContext and centralize error reporting`

- Создать `state/ToastContext.tsx`: `notify`, `reportError`, таймер скрытия.
- Сохранить текущее поведение: при открытом `<dialog>` ошибка показывается через `alert`, иначе — toast.
- Удалить глобальные `notify` и `error`; `Do`, `useData`, формы и страницы используют хук.
- Обернуть приложение в `ToastProvider` снаружи `AuthProvider`.

Проверка шага: в `src` нет модульных `notify`/`error`; сообщения об успехе и ошибках отображаются как раньше.

### 5. Ввести типизированную навигацию по страницам

Коммит: `Introduce typed page navigation`

- Создать `components/layout/navigation.ts`: `PageId`, конфиг страниц (id, заголовок, иконка, группа, проверка доступа) вместо параллельных массивов `pages`, `icons`, `visible`.
- Заменить числовые индексы страниц на строковые id в состоянии и функции перехода.
- Сохранить порядок страниц, группы «Рабочая область»/«Управление» и текущие правила видимости.

Проверка шага: в переходах и рендере нет магических числовых индексов страниц; меню и доступность разделов не изменились.

### 6. Вынести общие UI-компоненты

Коммит: `Extract shared UI components`

- Перенести `Brand`, `Dialog`, `Do`, `Empty`, `Title`, `Pager`, `EventsTable` в отдельные файлы `components/`.
- Обновить импорты и удалить дубли из `App.tsx`.

Проверка шага: компоненты определены в `src/components`, используются страницами и не дублируются в `App.tsx`.

### 7. Вынести экраны входа и диалоги учётной записи

Коммит: `Extract auth screens and dialogs`

- Создать `auth/LoginPage.tsx`, `auth/PasswordDialog.tsx`, `auth/OtpDialog.tsx`.
- Логин, смена пароля и OTP работают через `api/auth` и контексты.
- Заменить встроенные компоненты в `App.tsx` импортами.

Проверка шага: `App.tsx` не содержит разметку логина, смены пароля и OTP.

### 8. Вынести страницы «Обзор» и «Журнал действий»

Коммит: `Extract Home and Audit pages`

- Создать `pages/HomePage.tsx` и `pages/AuditPage.tsx`.
- Передать им `go`/навигацию, данные и права через хуки и props.
- `EventsTable` и `Pager` переиспользуются без изменений.

Проверка шага: обзор, диаграммы, переходы в реестр и журнал, поиск и пагинация журнала работают как раньше.

### 9. Вынести страницы «Справочники» и «Система»

Коммит: `Extract Catalog and System pages`

- Создать `pages/CatalogPage.tsx` и `pages/SystemPage.tsx`.
- Добавление/удаление справочников, создание резервной копии и обновление данных идут через соответствующие API-модули.

Проверка шага: в `App.tsx` нет разметки этих страниц; права на справочники и бэкапы не изменились.

### 10. Вынести администрирование и его диалоги

Коммит: `Extract admin page and dialogs`

- Создать `pages/admin/AdminPage.tsx`, `UserDialog.tsx`, `RoleDialog.tsx`.
- Вкладки «Учётные записи», «Роли и права», «Сеансы» и формы сохраняют текущее поведение.
- `UserDialog` и `RoleDialog` получают данные и обработчики через props, не используют глобальное состояние.

Проверка шага: администрирование работает через API-модуль, диалоги вынесены в отдельные файлы.

### 11. Вынести импорт Excel по шагам

Коммит: `Extract Excel import page and steps`

- Создать `pages/import/ImportPage.tsx`.
- Вынести `ImportDropzone`, `ImportMapping`, `ImportPreview`, `ImportHistory`.
- Общее состояние сценария остаётся в `ImportPage`; шаги получают props.
- Загрузка файла, preview, отчёты, apply и undo идут через `api/imports`.

Проверка шага: drag-and-drop, выбор файла, маппинг, проверка, загрузка, отчёты, история и откат работают как раньше.

### 12. Вынести компоненты SIM-карты

Коммит: `Extract shared card components`

- Создать `components/CardCombo.tsx` и `components/CardEditDialog.tsx`.
- История карточки использует общий `EventsTable`, права — `useAuth`, уведомления — `useToast`.
- Заменить встроенные `Combo` и `Edit` в реестре импортами.

Проверка шага: редактирование, создание, выбор справочных значений, история и ограничения по правам сохранены.

### 13. Вынести компоненты реестра

Коммит: `Extract registry toolbar, table and dialogs`

- Создать `pages/registry/registryConfig.ts`: значения по умолчанию, ширины колонок, ключ localStorage, расчёт видимых/закреплённых колонок.
- Создать `RegistryToolbar.tsx`, `RegistryTable.tsx`, `ColumnsDialog.tsx`, `FilterDialog.tsx`, `BulkEditDialog.tsx`.
- Логика состояния реестра пока остаётся в `App.tsx`; он использует новые компоненты.

Проверка шага: поиск, фильтры, сортировка, изменение ширины/порядка/закрепления колонок, массовое изменение и пагинация работают как раньше.

### 14. Вынести `RegistryPage` и его хуки

Коммит: `Extract RegistryPage and state hooks`

- Создать `pages/registry/RegistryPage.tsx`.
- Вынести `useRegistryPreferences.ts` (конфиг таблицы в localStorage, переключение колонок, изменение ширины/закрепления) и `useRegistryQuery.ts` (тело запроса, debounce поиска, загрузка, сброс выбора).
- Убрать оставшуюся логику реестра из `App.tsx`.

Проверка шага: `App.tsx` не содержит состояние и разметку реестра; все запросы реестра идут через `api/cards`, поведение таблицы и модальных окон сохранено.

### 15. Вынести оболочку приложения и сделать `App.tsx` тонким

Коммит: `Extract app shell and finalize thin App`

- Создать `components/layout/AppShell.tsx`, `Sidebar.tsx`, `Topbar.tsx`.
- Перенести в оболочку тему, мобильное меню, навигацию, профиль, кнопки выхода/пароля/OTP и переключение страниц.
- Оставить в `App.tsx` только провайдеры, выбор загрузка/логин/приложение и подключение `AppShell`.

Проверка шага: `App.tsx` содержит только композицию верхнего уровня; в `src` нет бывших глобальных переменных и прямых API-вызовов из компонентов.

### 16. Обновить документацию и выполнить полную проверку

Коммит: `Document UI structure and verify build`

- Дополнить `AGENTS.md` описанием слоёв `ui/src` (api/domain/state/hooks/components/pages).
- Убедиться, что в дереве нет временных файлов и неиспользуемых импортов/компонентов.
- Выполнить полную проверку.

Проверка шага:

```sh
cd ui
npm run lint
npm test
npm run build
cd ..
go test ./...
go vet ./...
make build
```

Результат: рабочее дерево чистое после коммита, UI собирается в `web/`, Go-тесты и сборка проходят, структура описана в `AGENTS.md`.
