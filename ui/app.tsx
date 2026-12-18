import React, {
  useState as state,
  useEffect as effect,
  useRef as ref,
  ReactNode,
  FormEvent,
} from "react";
import { createRoot } from "react-dom/client";
import {
  CardSim,
  LayoutDashboard,
  Table2,
  FileSpreadsheet,
  Library,
  History,
  Server,
  LogOut,
  Sun,
  Moon,
  Plus,
  Download,
  RefreshCw,
  Search,
  X,
  ChevronLeft,
  ChevronRight,
  ArrowUp,
  ArrowDown,
  ArrowUpDown,
  Filter,
  Columns3,
  Pin,
  Check,
  ShieldCheck,
  HardDrive,
  ArrowLeft,
  Undo2,
  Upload,
  Menu,
  Signal,
  PauseCircle,
  Archive,
  Boxes,
  Users,
  KeyRound,
  CloudUpload,
  FileCheck2,
  AlertCircle,
} from "lucide-react";
import "@fontsource-variable/inter/index.css";
import "./app.css";
// eslint-disable-next-line @typescript-eslint/no-explicit-any
type D = Record<string, any>;
type Card = { ID: number; Version: number; V: string[] };
type Go = (page: number, filter?: D | null) => void;
const fields = [
  "Назначение",
  "№ телефона",
  "ICC",
  "IP-адрес",
  "Оператор",
  "Тариф",
  "Место установки",
  "Документооборот",
  "Примечание",
  "ПЭУ",
  "Статус",
  "Подразделение",
  "Устройство",
];
const order = [1, 10, 4, 5, 3, 2, 11, 6, 12, 0, 9, 7, 8];
const states = ["Активна", "Блокировка", "Резерв", "Архив"];
const sets = [4, 5, 11, 6, 12];
const perms: D = {
  create: "Добавление номеров",
  edit: "Изменение данных",
  icc: "Замена ICC",
  archive: "Архивирование",
  import: "Загрузка Excel",
  export: "Выгрузка Excel",
  audit: "Журнал действий",
  catalog: "Справочники",
  backup: "Резервирование и откат",
};
const pages = [
  "Обзор",
  "Реестр SIM-карт",
  "Импорт Excel",
  "Справочники",
  "Пользователи",
  "Журнал действий",
  "Система",
];
const icons = [
  LayoutDashboard,
  Table2,
  FileSpreadsheet,
  Library,
  Users,
  History,
  Server,
];
const fmt = (n: number) => n.toLocaleString("ru-RU");
const date = (v: string) =>
  new Date(v).toLocaleString("ru-RU", {
    dateStyle: "short",
    timeStyle: "short",
  });
let me: D = {},
  notify: (t: string, err?: boolean) => void,
  expire: () => void;
function can(k: string) {
  return me.Rights?.includes("*") || me.Rights?.includes(k);
}
function globalRight(k: string) {
  return !me.Dept && can(k);
}
async function api(url: string, body?: unknown, method?: string) {
  const r = await fetch("/api/" + url, {
    method: method || (body ? "POST" : "GET"),
    headers:
      body && !(body instanceof FormData)
        ? { "X-Registry": "3", "Content-Type": "application/json" }
        : { "X-Registry": "3" },
    body: body instanceof FormData ? body : JSON.stringify(body),
  });
  if (!r.ok) {
    if (r.status === 401 && url !== "login") expire();
    throw Error(await r.text());
  }
  if (r.headers.get("Content-Disposition")) {
    const link = document.createElement("a");
    link.download = r.headers.get("Content-Disposition")!.split("filename=")[1];
    link.href = URL.createObjectURL(await r.blob());
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 60000);
    return;
  }
  return r.json();
}
function error(e: unknown) {
  const message = e instanceof Error ? e.message : "";
  if (document.querySelector("dialog[open]")) {
    alert(message);
    return;
  }
  notify(message || "Нет подключения к серверу", true);
}
function useData(path: string, revision: number = 0) {
  const [data, set] = state<D | null>(null);
  effect(() => {
    let alive = true;
    api(path)
      .then((x) => {
        if (alive) set(x);
      })
      .catch(error);
    return () => {
      alive = false;
    };
  }, [path, revision]);
  return data;
}
function Dialog(p: {
  title: string;
  close: () => void;
  children: ReactNode;
  small?: boolean;
}) {
  const el = ref<HTMLDialogElement>(null);
  effect(() => {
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
function Do({
  task,
  children,
  primary = false,
  disabled = false,
}: {
  task: () => unknown;
  children: ReactNode;
  primary?: boolean;
  disabled?: boolean;
}) {
  const [busy, set] = state(false);
  return (
    <button
      type="button"
      className={primary ? "primary" : ""}
      disabled={disabled || busy}
      onClick={async () => {
        set(true);
        try {
          await task();
        } catch (e) {
          error(e);
        } finally {
          set(false);
        }
      }}
    >
      {busy ? "Выполняется…" : children}
    </button>
  );
}
function Brand() {
  return (
    <div className="brand">
      <i>
        <CardSim size={24} />
      </i>
      Реестр SIM <small>3.0</small>
    </div>
  );
}
function Login({ reload }: { reload: () => void }) {
  const [otp, set] = state(false),
    [busy, wait] = state(false);
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    wait(true);
    try {
      const d = await api(
        "login",
        Object.fromEntries(new FormData(e.currentTarget)),
      );
      if (d.challenge) set(true);
      else reload();
    } catch (e) {
      error(e);
    } finally {
      wait(false);
    }
  }
  return (
    <div className="login">
      <form onSubmit={submit}>
        <Brand />
        <h1>Вход в систему</h1>
        <label>
          Логин
          <input name="login" autoFocus autoComplete="username" required />
        </label>
        <label>
          Пароль
          <input
            name="password"
            type="password"
            autoComplete="current-password"
            required
          />
        </label>
        {otp && (
          <label>
            Код из приложения
            <input
              autoComplete="one-time-code"
              name="code"
              pattern="[0-9]{6}"
              autoFocus
              required
            />
          </label>
        )}
        <button disabled={busy} className="primary">
          {busy ? "Проверка…" : "Войти"} <ChevronRight />
        </button>
      </form>
    </div>
  );
}
function OTP({ close }: { close: () => void }) {
  const [secret] = state(() =>
    Array.from(
      crypto.getRandomValues(new Uint8Array(32)),
      (n) => "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"[n % 32],
    ).join(""),
  );
  const [code, C] = state(""),
    [password, P] = state("");
  return (
    <Dialog title="Двухфакторная защита" close={close} small>
      {me.OTP ? (
        <p>Для отключения введите текущий пароль и код.</p>
      ) : (
        <>
          <p>
            Добавьте в приложение-аутентификатор ключ для {me.Login}. Выберите
            код по времени, 6 цифр, SHA-1, 30 секунд.
          </p>
          <code>{secret}</code>
        </>
      )}
      <label>
        Пароль
        <input
          type="password"
          value={password}
          onChange={(e) => P(e.target.value)}
        />
      </label>
      <label>
        Одноразовый код
        <input value={code} onChange={(e) => C(e.target.value)} />
      </label>
      <Do
        primary
        task={async () => {
          await api("otp", { secret, code, password });
          me.OTP = !me.OTP;
          close();
          notify("Настройки обновлены");
        }}
      >
        {me.OTP ? "Отключить" : "Включить"}
      </Do>
    </Dialog>
  );
}
function Password({ close }: { close: () => void }) {
  const f = ref<HTMLFormElement>(null);
  return (
    <Dialog title="Смена пароля" close={close} small>
      <form ref={f} onSubmit={(e) => e.preventDefault()}>
        <label>
          Текущий пароль
          <input name="current" type="password" />
        </label>
        <label>
          Новый пароль · от {me.Min} символов
          <input name="password" type="password" />
        </label>
        {me.OTP && (
          <label>
            Код подтверждения
            <input name="code" />
          </label>
        )}
        <Do
          primary
          task={async () => {
            await api("password", Object.fromEntries(new FormData(f.current!)));
            close();
            notify("Пароль изменён");
          }}
        >
          Сохранить
        </Do>
      </form>
    </Dialog>
  );
}
function App() {
  const [user, U] = state<D | null>(null),
    [page, P] = state(0),
    [filter, F] = state<D | null>(null),
    [night, N] = state(localStorage.theme === "dark"),
    [mobile, B] = state(false),
    [pass, W] = state(false),
    [otp, O] = state(false),
    [msg, T] = state<{ t: string; err: boolean } | null>(null),
    timer = ref<number>(0);
  effect(() => {
    notify = (t, err = false) => {
      clearTimeout(timer.current);
      T({ t, err });
      timer.current = window.setTimeout(() => T(null), err ? 7000 : 3300);
    };
    expire = () => {
      U({});
      P(0);
      O(false);
      W(false);
      F(null);
    };
  }, []);
  function reload() {
    api("me")
      .then((d) => {
        me = d;
        U(d);
      })
      .catch((e) => {
        expire();
        if (!e.message.includes("Сеанс")) error(e);
      });
  }
  effect(reload, []);
  effect(() => {
    document.documentElement.dataset.theme = night ? "dark" : "light";
    localStorage.theme = night ? "dark" : "light";
  }, [night]);
  function go(i: number, f?: D | null) {
    F(f ?? null);
    P(i);
    B(false);
  }
  const visible = [
    true,
    true,
    can("import"),
    true,
    globalRight("users"),
    can("audit"),
    globalRight("backup"),
  ];
  return (
    <>
      {!user ? (
        <p>Подключение…</p>
      ) : !user.Login ? (
        <Login reload={reload} />
      ) : (
        <div className={"shell " + (mobile ? "mobile" : "")}>
          <aside>
            <Brand />
            <div className="group">Рабочая область</div>
            {pages.map((t, i) => {
              const Icon = icons[i];
              return (
                visible[i] && (
                  <React.Fragment key={t}>
                    {i === 4 && <div className="group">Управление</div>}
                    <button
                      className={i === page ? "active" : ""}
                      onClick={() => go(i)}
                    >
                      <Icon />
                      {t}
                    </button>
                  </React.Fragment>
                )
              );
            })}
            <div className="profile">
              <div className="line">
                <i>{user.Login[0].toUpperCase()}</i>
                <div>
                  <strong>{user.Login}</strong>
                  <small>{user.Role}</small>
                </div>
              </div>
              <button onClick={() => W(true)}>
                <KeyRound />
                Смена пароля
              </button>
              <button onClick={() => O(true)}>
                <ShieldCheck />
                Защита входа
              </button>
              <button
                onClick={() => api("logout", {}).then(expire).catch(error)}
              >
                <LogOut />
                Выйти
              </button>
            </div>
          </aside>
          <main>
            <div className="top">
              <button
                title="Меню"
                className="icon burger"
                onClick={() => B(!mobile)}
              >
                <Menu />
              </button>
              <small>Управление связью</small>
              <ChevronRight />
              <strong>{pages[page]}</strong>
              <span className="grow" />
              <span className="scope">
                <Boxes />
                {user.Dept || "Все подразделения"}
              </span>
              <button
                className="icon"
                title="Сменить тему"
                onClick={() => N(!night)}
              >
                {night ? <Sun /> : <Moon />}
              </button>
            </div>
            <section key={page}>
              {page === 0 ? (
                <Home go={go} />
              ) : page === 1 ? (
                <Registry initial={filter} go={go} />
              ) : page === 2 ? (
                <Import go={go} />
              ) : page === 3 ? (
                <Catalog />
              ) : page === 4 ? (
                <Admin />
              ) : page === 5 ? (
                <Audit />
              ) : (
                <System />
              )}
            </section>
          </main>
          {pass && <Password close={() => W(false)} />}
          {otp && <OTP close={() => O(false)} />}
        </div>
      )}
      {msg && (
        <div
          onClick={() => T(null)}
          className={"toast " + (msg.err ? "error" : "")}
        >
          {msg.err ? <AlertCircle /> : <Check />}
          {msg.t}
        </div>
      )}
    </>
  );
}
function Title({ text, children }: { text: string; children?: ReactNode }) {
  return (
    <div className="line title">
      <h1>{text}</h1>
      <span className="grow" />
      {children}
    </div>
  );
}
function Empty({ t = "Здесь пока нет записей" }: { t?: string }) {
  return <div className="empty">{t}</div>;
}
const colors = [
  "#247361",
  "#4c7fde",
  "#da963b",
  "#7261bc",
  "#3fa7b4",
  "#d96b54",
  "#96af62",
  "#6b7b90",
];
function Home({ go }: { go: Go }) {
  const [rev, R] = state(0),
    d = useData("summary", rev);
  if (!d) return <Empty t="Загрузка обзора…" />;
  const count = (s: string) => d.status.find((r: D) => r.label === s)?.n || 0,
    total = d.status.reduce((a: number, r: D) => a + r.n, 0);
  const cards = [
    ["Все номера", total, CardSim],
    ["Активные", count(states[0]), Signal],
    ["Заблокированы", count(states[1]), PauseCircle],
    ["В резерве", count(states[2]), Boxes],
    ["В архиве", count(states[3]), Archive],
  ] as const;
  return (
    <>
      <Title text="Обзор реестра">
        <button onClick={() => R(rev + 1)}>
          <RefreshCw />
          Обновить
        </button>
        <button className="primary" onClick={() => go(1)}>
          Открыть реестр <ChevronRight />
        </button>
      </Title>
      <div className="metrics">
        {cards.map(([name, n, Icon], i) => (
          <button
            key={i}
            onClick={() =>
              go(1, i ? { col: 10, op: "eq", value: states[i - 1] } : null)
            }
          >
            <span>
              <Icon />
              {name}
            </span>
            <b>{fmt(n)}</b>
          </button>
        ))}
      </div>
      <div className="split">
        {[d.carriers, d.tariffs].map((rows: D[], k) => (
          <article key={k}>
            <h2>{k ? "Тарифы" : "Операторы"}</h2>
            {!rows.length ? (
              <Empty t="Добавьте SIM-карты в реестр" />
            ) : (
              <div className="distribution">
                {!k && (
                  <div className="donut">
                    <svg viewBox="0 0 42 42">
                      <circle
                        cx="21"
                        cy="21"
                        r="16"
                        stroke="var(--line)"
                        strokeWidth="6"
                        fill="none"
                      />
                      {rows.map((r, i) => (
                        <circle
                          key={i}
                          cx="21"
                          cy="21"
                          r="16"
                          fill="none"
                          strokeWidth="6"
                          stroke={colors[i]}
                          pathLength="100"
                          strokeDasharray={
                            Math.max(0, (100 * r.n) / total - 0.55) + " 100"
                          }
                          strokeDashoffset={
                            (-100 *
                              rows.slice(0, i).reduce((a, r) => a + r.n, 0)) /
                            total
                          }
                        />
                      ))}
                    </svg>
                    <b>
                      {fmt(total)}
                      <small>номеров</small>
                    </b>
                  </div>
                )}
                <div className="grow">
                  {rows.map((r, i) => (
                    <button
                      key={i}
                      className="bar"
                      onClick={() =>
                        go(1, {
                          col: k ? 5 : 4,
                          op: r.label ? "eq" : "empty",
                          value: r.label,
                        })
                      }
                    >
                      <span>
                        {!k && <i style={{ background: colors[i] }} />}
                        {r.label || "Не указано"}
                      </span>
                      <strong>{fmt(r.n)}</strong>
                      {!!k && (
                        <div>
                          <div
                            style={{ width: (100 * r.n) / rows[0].n + "%" }}
                          />
                        </div>
                      )}
                    </button>
                  ))}
                </div>
              </div>
            )}
          </article>
        ))}
      </div>
      {d.events && (
        <article>
          <div className="line">
            <h2>Последние действия</h2>
            <span className="grow" />
            <button className="flat" onClick={() => go(5)}>
              Весь журнал <ChevronRight />
            </button>
          </div>
          <Events rows={d.events} />
        </article>
      )}
    </>
  );
}
function Events({ rows }: { rows: D[] }) {
  return (
    <div className="scroll">
      <table>
        <thead>
          <tr>
            {["Дата и время", "Пользователь", "Действие", "Сведения"].map(
              (h) => (
                <th key={h}>{h}</th>
              ),
            )}
          </tr>
        </thead>
        <tbody>
          {rows.map((r, i) => (
            <tr key={i}>
              <td>{date(r.at)}</td>
              <td>
                {r.actor}
                <small>{r.ip}</small>
              </td>
              <td>{r.action}</td>
              <td className="wrap">
                {r.detail}
                {(r.previous || r.current_vals) && (
                  <details>
                    <summary>Изменения</summary>
                    {fields.map(
                      (f, i) =>
                        r.previous?.[i] !== r.current_vals?.[i] && (
                          <div key={i}>
                            {f} · {r.previous?.[i] || "—"} →{" "}
                            {r.current_vals?.[i] || "—"}
                          </div>
                        ),
                    )}
                  </details>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
function Audit() {
  const [p, P] = state(0),
    [t, T] = state(""),
    [term, S] = state(""),
    [rev, R] = state(0);
  const data = useData(
    "audit?page=" + p + "&q=" + encodeURIComponent(term),
    rev,
  );
  return (
    <>
      <Title text="Журнал действий">
        <button onClick={() => R(rev + 1)}>
          <RefreshCw />
          Обновить
        </button>
      </Title>
      <article>
        <form
          className="line"
          onSubmit={(e) => {
            e.preventDefault();
            P(0);
            S(t);
          }}
        >
          <input
            className="grow"
            value={t}
            onChange={(e) => T(e.target.value)}
            placeholder="Логин, номер, IP или действие"
          />
          <button>
            <Search />
            Найти
          </button>
        </form>
        {data && (
          <>
            <Events rows={data.slice(0, 50)} />
            <Pager p={p} set={P} last={data.length <= 50} />
          </>
        )}
      </article>
    </>
  );
}
function Pager({
  p,
  set,
  last,
}: {
  p: number;
  set: (page: number) => void;
  last: boolean;
}) {
  return (
    <div className="line pager">
      <button disabled={p === 0} onClick={() => set(p - 1)}>
        <ChevronLeft />
      </button>
      Стр. {p + 1}
      <button disabled={last} onClick={() => set(p + 1)}>
        <ChevronRight />
      </button>
    </div>
  );
}
function Combo({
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
  if (j === 10 || j === 11)
    return (
      <select
        disabled={disabled || (j === 11 && !!me.Dept)}
        value={value}
        onChange={(e) => set(e.target.value)}
      >
        {(j === 10
          ? states
          : me.Dept
            ? [me.Dept]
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
function Edit({
  card,
  close,
  done,
  cat,
}: {
  card: Card;
  close: () => void;
  done: () => void;
  cat: D | null;
}) {
  const [v, V] = state([...card.V]),
    [hist, H] = state<D>(),
    [busy, B] = state(false),
    write = card.ID ? can("edit") : can("create");
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!write) return;
    B(true);
    try {
      await api("cards", { ...card, V: v }, card.ID ? "PUT" : "POST");
      done();
    } catch (e) {
      error(e);
    } finally {
      B(false);
    }
  }
  return (
    <Dialog
      title={card.ID ? "SIM · " + card.V[1] : "Новая SIM-карта"}
      close={close}
    >
      <form onSubmit={submit}>
        <div className="grid">
          {order.map((j) => (
            <label key={j} className={j === 8 ? "wide" : ""}>
              {fields[j]}
              {j === 1 && " *"}
              <Combo
                j={j}
                cat={cat}
                value={v[j]}
                set={(s: string) => V(v.map((x, i) => (i === j ? s : x)))}
                disabled={!write || (j === 2 && !!card.ID && !can("icc"))}
              />
            </label>
          ))}
        </div>
        <div className="line">
          {!!card.ID && (
            <Do
              task={async () =>
                H(hist ? undefined : await api("history?id=" + card.ID))
              }
            >
              <History />
              История
            </Do>
          )}
          <span className="grow" />
          {write && (
            <button className="primary" disabled={busy}>
              Сохранить
            </button>
          )}
        </div>
      </form>
      {hist && (
        <>
          <h3>Привязки SIM</h3>
          {hist.assignments.map((r: D, i: number) => (
            <p key={i}>
              {r.icc} · {r.phone} · {date(r.assigned)} —{" "}
              {r.released ? date(r.released) : "сейчас"} · {r.actor}
            </p>
          ))}
          {hist.events && <Events rows={hist.events} />}
        </>
      )}
    </Dialog>
  );
}
const modes: D = {
  contains: "Содержит",
  not: "Не содержит",
  eq: "Равно",
  neq: "Не равно",
  start: "Начинается с",
  end: "Заканчивается на",
  empty: "Пусто",
  filled: "Заполнено",
  list: "Выбрать значения",
};
function Choice({
  j,
  old,
  apply,
  close,
}: {
  j: number;
  old?: D;
  apply: (filter: D | null) => void;
  close: () => void;
}) {
  const [op, S] = state(old?.op || "contains"),
    [v, V] = state(old?.value || ""),
    [values, L] = state<string[]>(old?.values || []),
    [opts, O] = state<D[]>([]);
  effect(() => {
    let active = true;
    const t = setTimeout(() => {
      if (op === "list")
        api("values?col=" + j + "&q=" + encodeURIComponent(v))
          .then((d) => {
            if (active) O(d);
          })
          .catch(error);
    }, 200);
    return () => {
      active = false;
      clearTimeout(t);
    };
  }, [op, v]);
  return (
    <Dialog title={fields[j]} small close={close}>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          apply({ col: j, op, value: v, values });
        }}
      >
        <label>
          Условие
          <select
            value={op}
            onChange={(e) => {
              S(e.target.value);
              V("");
            }}
          >
            {Object.keys(modes).map((k) => (
              <option key={k} value={k}>
                {modes[k]}
              </option>
            ))}
          </select>
        </label>
        {!["empty", "filled"].includes(op) && (
          <input
            autoFocus
            value={v}
            placeholder={op === "list" ? "Поиск среди значений" : "Значение"}
            required={op !== "list"}
            onChange={(e) => V(e.target.value)}
          />
        )}
        {op === "list" && (
          <>
            <small>Первые 200 совпадений · выбрано {values.length}</small>
            <div className="options">
              {opts.map(({ v: a }) => (
                <label key={a}>
                  <input
                    type="checkbox"
                    checked={values.includes(a)}
                    onChange={() =>
                      L(
                        values.includes(a)
                          ? values.filter((b) => a !== b)
                          : [...values, a],
                      )
                    }
                  />
                  {a || "Пусто"}
                </label>
              ))}
            </div>
          </>
        )}
        <div className="line">
          <button type="button" onClick={() => apply(null)}>
            Сбросить
          </button>
          <button
            className="primary"
            disabled={op === "list" && !values.length}
          >
            Применить
          </button>
        </div>
      </form>
    </Dialog>
  );
}
function Registry({ initial, go }: { initial: D | null; go: Go }) {
  const key = "tbl3." + me.Login;
  const [conf, C] = state<D>(
      () =>
        JSON.parse(localStorage.getItem(key) || "null") || {
          cols: order,
          pins: [1],
          hide: [],
          width: {},
        },
    ),
    [search, T] = state(""),
    [page, P] = state(0),
    [filters, F] = state<D[]>(initial ? [initial] : []),
    [sort, S] = state<D[]>([]),
    [data, D] = state<D>({ total: 0, items: [] }),
    [rev, R] = state(0),
    [modal, M] = state(""),
    [j, J] = state(0),
    [cur, A] = state<Card>(),
    [selected, L] = state<Card[]>([]),
    [val, V] = state(""),
    [busy, B] = state(false);
  const cat = useData("catalog", rev),
    grid = ref<HTMLDivElement>(null);
  effect(() => {
    localStorage.setItem(key, JSON.stringify(conf));
  }, [conf]);
  const body = { text: search, sort, filters, page };
  effect(() => {
    let on = true;
    // Show the loading state and clear selection for each new query.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    B(true);
    L([]);
    const timer = setTimeout(
      () =>
        api("query", body)
          .then((a) => {
            if (on) {
              D(a);
              if (grid.current) grid.current.scrollTop = 0;
            }
          })
          .catch(error)
          .finally(() => {
            if (on) B(false);
          }),
      search ? 235 : 0,
    );
    return () => {
      on = false;
      clearTimeout(timer);
    };
  }, [search, filters, sort, page, rev]);
  function close() {
    M("");
    A(undefined);
  }
  function done() {
    close();
    R(rev + 1);
    notify("Изменения сохранены");
  }
  function sortBy(col: number, multi: boolean) {
    const old = sort.find((t) => t.col === col),
      next = multi ? sort.filter((t) => t !== old) : [];
    if (!old?.desc) next.push({ col, desc: !!old });
    S(next);
    P(0);
  }
  function toggle(k: string, i: number) {
    const list = conf[k];
    C({
      ...conf,
      [k]: list.includes(i)
        ? list.filter((a: number) => a !== i)
        : [...list, i],
    });
  }
  const check = can("edit");
  const visible: number[] = [
    ...conf.pins,
    ...conf.cols.filter((i: number) => !conf.pins.includes(i)),
  ].filter((i) => !conf.hide.includes(i));
  const width = (i: number) =>
    conf.width[i] ||
    [260, 155, 227, 169, 160, 192, 185, 210, 210, 128, 165, 200, 170][i];
  function sticky(i: number): React.CSSProperties {
    return conf.pins.includes(i)
      ? {
          position: "sticky",
          left:
            (check ? 46 : 0) +
            visible
              .slice(0, visible.indexOf(i))
              .reduce((n, j) => n + width(j), 0),
        }
      : {};
  }
  function resize(e: React.PointerEvent, i: number) {
    e.preventDefault();
    const x = e.clientX,
      w = width(i);
    const move = (ev: PointerEvent) =>
      C({
        ...conf,
        width: {
          ...conf.width,
          [i]: Math.max(108, Math.min(700, w + ev.clientX - x)),
        },
      });
    window.addEventListener("pointermove", move);
    window.addEventListener(
      "pointerup",
      () => window.removeEventListener("pointermove", move),
      { once: true },
    );
  }
  function reset() {
    T("");
    F([]);
    S([]);
    P(0);
  }
  return (
    <>
      <Title text="Реестр SIM-карт">
        {can("import") && (
          <button onClick={() => go(2)}>
            <Upload />
            Импорт
          </button>
        )}
        {can("export") && (
          <Do task={() => api("export", body)}>
            <Download />
            Экспорт
          </Do>
        )}
        {can("create") && (
          <button
            className="primary"
            onClick={() => {
              const v = Array(13).fill("");
              v[10] = states[0];
              v[11] = me.Dept;
              A({ ID: 0, Version: 0, V: v });
            }}
          >
            <Plus />
            Добавить SIM
          </button>
        )}
      </Title>
      <article className="registry">
        <div className="line tools">
          <div className="search">
            <Search />
            <input
              placeholder="Найти номер, ICC, IP или текст"
              value={search}
              onChange={(e) => {
                T(e.target.value);
                P(0);
              }}
            />
          </div>
          <button onClick={() => M("columns")}>
            <Columns3 />
            Столбцы
          </button>
          <button title="Обновить" className="icon" onClick={() => R(rev + 1)}>
            <RefreshCw />
          </button>
          {(search || filters.length > 0 || sort.length > 0) && (
            <button className="flat" onClick={reset}>
              Сбросить всё
            </button>
          )}
          <span className="grow" />
          {selected.length > 0 && (
            <button
              className="primary"
              onClick={() => {
                J(10);
                V(states[0]);
                M("bulk");
              }}
            >
              Изменить · {selected.length}
            </button>
          )}
          {filters.map((f) => (
            <button
              className="pill"
              key={f.col}
              onClick={() => {
                F(filters.filter((k) => k !== f));
                P(0);
              }}
            >
              {fields[f.col]} · {modes[f.op]}{" "}
              {f.op === "list" ? f.values.length : f.value}
              <X />
            </button>
          ))}
        </div>
        <div ref={grid} className={"scroll gridview " + (busy ? "busy" : "")}>
          <table
            style={{
              width: visible.reduce((n, j) => n + width(j), check ? 46 : 0),
              tableLayout: "fixed",
            }}
          >
            <colgroup>
              {check && <col style={{ width: 46 }} />}
              {visible.map((i) => (
                <col key={i} style={{ width: width(i) }} />
              ))}
            </colgroup>
            <thead>
              <tr>
                {check && (
                  <th className="pinned" style={{ left: 0 }}>
                    <input
                      type="checkbox"
                      aria-label="Вся страница"
                      checked={
                        data.items.length > 0 &&
                        selected.length === data.items.length
                      }
                      onChange={(e) => L(e.target.checked ? data.items : [])}
                    />
                  </th>
                )}
                {visible.map((i) => {
                  const n = sort.findIndex((t) => t.col === i),
                    Icon =
                      n < 0 ? ArrowUpDown : sort[n].desc ? ArrowDown : ArrowUp;
                  return (
                    <th
                      key={i}
                      className={conf.pins.includes(i) ? "pinned" : ""}
                      style={sticky(i)}
                      onDragOver={(e) => e.preventDefault()}
                      onDrop={(e) => {
                        const x = Number(e.dataTransfer.getData("col"));
                        if (!conf.cols.includes(x) || x === i) return;
                        const cols = conf.cols.filter((a: number) => a !== x);
                        cols.splice(cols.indexOf(i), 0, x);
                        C({
                          ...conf,
                          cols,
                          pins: conf.pins.filter((p: number) => p !== x),
                        });
                      }}
                    >
                      <div className="line now">
                        <button
                          draggable
                          onDragStart={(e) =>
                            e.dataTransfer.setData("col", String(i))
                          }
                          className={n < 0 ? "sort" : "sort on"}
                          onClick={(e) => sortBy(i, e.shiftKey)}
                          title={fields[i] + " · Shift для нескольких столбцов"}
                        >
                          <span>{fields[i]}</span>
                          <Icon />
                          {n >= 0 && sort.length > 1 && n + 1}
                        </button>
                        <button
                          className={
                            filters.some((f) => f.col === i)
                              ? "filt on"
                              : "filt"
                          }
                          title={"Фильтр · " + fields[i]}
                          onClick={() => {
                            J(i);
                            M("filter");
                          }}
                        >
                          <Filter />
                        </button>
                      </div>
                      <div
                        className="grip"
                        onPointerDown={(e) => resize(e, i)}
                      />
                    </th>
                  );
                })}
              </tr>
            </thead>
            <tbody>
              {data.items.map((c: Card) => (
                <tr className="click" key={c.ID} onClick={() => A(c)}>
                  {check && (
                    <td
                      className="pinned"
                      style={{ left: 0 }}
                      onClick={(e) => e.stopPropagation()}
                    >
                      <input
                        type="checkbox"
                        checked={selected.includes(c)}
                        onChange={(e) =>
                          L(
                            e.target.checked
                              ? [...selected, c]
                              : selected.filter((a) => a !== c),
                          )
                        }
                      />
                    </td>
                  )}
                  {visible.map((i) => (
                    <td
                      key={i}
                      className={
                        (conf.pins.includes(i) ? "pinned " : "") +
                        (i === 1 ? "phone" : "")
                      }
                      title={c.V[i]}
                      style={sticky(i)}
                    >
                      {i === 10 ? (
                        <span className={"badge s" + states.indexOf(c.V[i])}>
                          {c.V[i]}
                        </span>
                      ) : (
                        c.V[i] || "—"
                      )}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
          {!data.items.length && (
            <Empty
              t={
                busy
                  ? "Поиск…"
                  : filters.length || search
                    ? "Совпадений нет"
                    : "Нет записей. Добавьте номер или загрузите Excel."
              }
            />
          )}
        </div>
        <div className="line foot">
          Записей · {fmt(data.total)}
          <span className="grow" />
          <Pager p={page} set={P} last={data.total <= (page + 1) * 50} />
        </div>
      </article>
      {cur && <Edit card={cur} close={close} done={done} cat={cat} />}
      {modal === "columns" && (
        <Dialog title="Столбцы" close={close} small>
          <p>
            Порядок меняется перетаскиванием заголовка, ширина — за правый край.
            Для сортировки по нескольким полям удерживайте Shift.
          </p>
          {conf.cols.map((i: number) => (
            <div className="line setting" key={i}>
              <input
                type="checkbox"
                checked={!conf.hide.includes(i)}
                disabled={visible.length === 1 && visible[0] === i}
                onChange={() => toggle("hide", i)}
              />
              {fields[i]}
              <span className="grow" />
              <button
                title="Закрепить"
                className={"icon " + (conf.pins.includes(i) ? "on" : "")}
                onClick={() => toggle("pins", i)}
              >
                <Pin />
              </button>
            </div>
          ))}
          <button
            onClick={() => C({ cols: order, pins: [1], hide: [], width: {} })}
          >
            Исходный вид
          </button>
        </Dialog>
      )}
      {modal === "filter" && (
        <Choice
          j={j}
          old={filters.find((f) => f.col === j)}
          apply={(f: D | null) => {
            F([...filters.filter((f) => f.col !== j), ...(f ? [f] : [])]);
            P(0);
            close();
          }}
          close={close}
        />
      )}
      {modal === "bulk" && (
        <Dialog
          title={"Изменить записи · " + selected.length}
          close={close}
          small
        >
          <label>
            Поле
            <select
              value={j}
              onChange={(e) => {
                J(+e.target.value);
                V(+e.target.value === 10 ? states[0] : "");
              }}
            >
              {order
                .filter((i) => i !== 1 && i !== 2 && !(i === 11 && me.Dept))
                .map((i) => (
                  <option value={i} key={i}>
                    {fields[i]}
                  </option>
                ))}
            </select>
          </label>
          <label>
            Единое значение
            <Combo j={j} value={val} set={V} cat={cat} />
          </label>
          <Do
            primary
            task={async () => {
              if (confirm("Изменить выбранные записи?")) {
                await api("bulk", { cards: selected, field: j, value: val });
                done();
              }
            }}
          >
            Применить
          </Do>
        </Dialog>
      )}
    </>
  );
}
function Import({ go }: { go: Go }) {
  const [file, F] = state<File>(),
    [meta, H] = state<D>(),
    [mode, M] = state("add"),
    [preview, R] = state<D>(),
    [applied, A] = state(false),
    [rev, S] = state(0),
    [busy, B] = state(false);
  const history = useData("batches", rev);
  async function upload(f: File, headers: boolean) {
    const form = new FormData();
    form.append("file", f);
    form.append("mode", mode);
    if (headers) form.append("stage", "headers");
    else form.append("mapping", JSON.stringify(meta!.mapping));
    B(true);
    try {
      const d = await api("preview", form);
      if (headers) {
        H(d);
        F(f);
      } else {
        R(d);
        if (d.duplicates) await api("report?id=" + d.id + "&type=duplicates");
      }
    } catch (e) {
      error(e);
    } finally {
      B(false);
    }
  }
  function reset() {
    M("add");
    R(undefined);
    F(undefined);
    H(undefined);
    A(false);
  }
  return (
    <>
      <Title text="Импорт Excel">
        <button onClick={() => go(1)}>
          <Table2 />
          Реестр
        </button>
      </Title>
      <article>
        <div className="steps">
          {["Выбор файла", "Столбцы", "Проверка", "Загрузка"].map((s, i) => (
            <span
              className={
                i <= (applied ? 3 : preview ? 2 : meta ? 1 : 0) ? "current" : ""
              }
              key={s}
            >
              {i + 1} · {s}
            </span>
          ))}
        </div>
        {!meta ? (
          <label
            className="drop"
            onDragOver={(e) => e.preventDefault()}
            onDrop={(e) => {
              e.preventDefault();
              if (e.dataTransfer.files[0])
                upload(e.dataTransfer.files[0], true);
            }}
          >
            <CloudUpload />
            <strong>
              {busy ? "Чтение файла…" : "Перетащите Excel или выберите файл"}
            </strong>
            <small>Первый лист XLSX · до 16 МБ · до 20 000 строк</small>
            <input
              type="file"
              id="file"
              hidden
              disabled={busy}
              accept=".xlsx"
              onChange={(e) => {
                if (e.target.files?.[0]) upload(e.target.files[0], true);
                e.target.value = "";
              }}
            />
          </label>
        ) : (
          <>
            <div className="line">
              <FileSpreadsheet />
              <strong>{file?.name}</strong> · {meta.count} строк
              <span className="grow" />
              <button onClick={reset}>Другой файл</button>
            </div>
            {!preview ? (
              <>
                <label>
                  Режим
                  <select value={mode} onChange={(e) => M(e.target.value)}>
                    <option value="add">Только новые номера</option>
                    <option value="update">
                      Новые и обновление существующих по номеру
                    </option>
                  </select>
                </label>
                {mode === "update" && (
                  <p className="warning">
                    Пустые ячейки выбранных столбцов очистят данные. Пустой
                    статус станет «Активна». Несопоставленные столбцы сохранят
                    прежние значения.
                  </p>
                )}
                <div className="grid">
                  {fields.map((f, i) => (
                    <label key={f}>
                      {f}
                      <select
                        value={meta.mapping[i]}
                        onChange={(e) =>
                          H({
                            ...meta,
                            mapping: meta.mapping.map((n: number, j: number) =>
                              i === j ? +e.target.value : n,
                            ),
                          })
                        }
                      >
                        <option value={-1}>Не загружать</option>
                        {meta.headers.map((v: string, k: number) => (
                          <option value={k} key={k}>
                            {k + 1} · {v}
                          </option>
                        ))}
                      </select>
                    </label>
                  ))}
                </div>
                <Do primary task={() => upload(file!, false)}>
                  <FileCheck2 />
                  Проверить строки
                </Do>
              </>
            ) : (
              <>
                <h2>
                  {applied ? "Загрузка завершена" : "Результаты проверки"}
                </h2>
                <div className="stats">
                  {Object.entries({
                    Новых: "added",
                    Изменено: "changed",
                    "Без изменений": "same",
                    Дубликатов: "duplicates",
                    Ошибок: "errors",
                    "Исправлено IP": "fixed",
                  }).map(([k, v]) => (
                    <div key={v}>
                      <small>{k}</small>
                      <b>{preview[v]}</b>
                    </div>
                  ))}
                </div>
                <div className="line">
                  {[
                    ["duplicates", "Дубликаты"],
                    ["errors", "Ошибки"],
                  ].map(
                    ([key, title]) =>
                      !!preview[key] && (
                        <Do
                          key={key}
                          task={() =>
                            api("report?id=" + preview.id + "&type=" + key)
                          }
                        >
                          <Download />
                          {title} · XLSX
                        </Do>
                      ),
                  )}
                </div>
                {(preview.issues || []).map((v: D) => (
                  <p key={v.Line}>
                    Строка {v.Line} · {v.Reason}
                  </p>
                ))}
                {(preview.sample?.length || 0) > 0 && (
                  <>
                    <h3>Первые строки к загрузке</h3>
                    <div className="scroll">
                      <table>
                        <thead>
                          <tr>
                            {order.map((i) => (
                              <th key={i}>{fields[i]}</th>
                            ))}
                          </tr>
                        </thead>
                        <tbody>
                          {preview.sample.map((c: Card) => (
                            <tr key={c.V[1]}>
                              {order.map((i) => (
                                <td key={i}>{c.V[i] || "—"}</td>
                              ))}
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  </>
                )}
                {!applied && (
                  <div className="line">
                    <button onClick={() => R(undefined)}>
                      <ArrowLeft />К столбцам
                    </button>
                    <Do
                      primary
                      disabled={!(preview.added + preview.changed)}
                      task={async () => {
                        if (!confirm("Сохранить проверенные строки в базе?"))
                          return;
                        await api("apply", { id: preview.id });
                        A(true);
                        S(rev + 1);
                        notify("Импорт выполнен");
                      }}
                    >
                      Загрузить · {preview.added + preview.changed}
                    </Do>
                  </div>
                )}
              </>
            )}
          </>
        )}
      </article>
      <article>
        <h2>История загрузок</h2>
        {!history?.length ? (
          <Empty />
        ) : (
          <div className="scroll">
            <table>
              <thead>
                <tr>
                  {[
                    "Файл",
                    "Пользователь",
                    "Новых",
                    "Изменено",
                    "Пропущено",
                    "Состояние",
                  ].map((s) => (
                    <th key={s}>{s}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {history.map((r: D) => (
                  <tr key={r.id}>
                    <td>
                      {r.filename}
                      <small>{date(r.created)}</small>
                    </td>
                    <td>{r.actor}</td>
                    <td>{r.added}</td>
                    <td>{r.changed}</td>
                    <td>{r.skipped}</td>
                    <td>
                      {r.undone ? (
                        "Отменена"
                      ) : globalRight("backup") &&
                        can("icc") &&
                        can("archive") &&
                        can("edit") ? (
                        <Do
                          task={async () => {
                            if (
                              confirm(
                                "Отменить загрузку? Новые строки будут исключены, изменённые вернутся к прежним значениям.",
                              )
                            ) {
                              await api("undo", { id: r.id });
                              S(rev + 1);
                              reset();
                              notify("Загрузка отменена");
                            }
                          }}
                        >
                          <Undo2 />
                          Откатить
                        </Do>
                      ) : (
                        "Завершена"
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </article>
    </>
  );
}
function Catalog() {
  const [j, J] = state(4),
    [val, V] = state(""),
    [rev, R] = state(0),
    d = useData("catalog", rev);
  async function act(name: string, method: string) {
    await api("catalog", { name, col: j }, method);
    V("");
    R(rev + 1);
  }
  return (
    <>
      <Title text="Справочники" />
      <article>
        <div className="line">
          {sets.map((i) => (
            <button
              key={i}
              className={j === i ? "on" : ""}
              onClick={() => {
                J(i);
                V("");
              }}
            >
              {fields[i]}
            </button>
          ))}
        </div>
        {globalRight("catalog") && (
          <div className="line">
            <input
              className="grow"
              placeholder="Новое значение"
              value={val}
              onChange={(e) => V(e.target.value)}
            />
            <Do primary task={() => act(val, "POST")}>
              <Plus />
              Добавить
            </Do>
          </div>
        )}
        {(d?.[j] || []).map((r: D) => (
          <div className="line setting" key={r.name}>
            {r.name}
            <span className="grow" />
            {globalRight("catalog") && (
              <Do
                task={() =>
                  confirm("Удалить из справочника?") && act(r.name, "DELETE")
                }
              >
                <X />
              </Do>
            )}
          </div>
        ))}
        {!d?.[j].length && <Empty />}
      </article>
    </>
  );
}
function Admin() {
  const [rev, R] = state(0),
    [tab, T] = state(0),
    [u, U] = state<D>(),
    [role, L] = state<D>(),
    d = useData("admin", rev),
    cat = useData("catalog", rev);
  function done() {
    U(undefined);
    L(undefined);
    R(rev + 1);
    notify("Сохранено");
  }
  return (
    <>
      <Title text="Пользователи и доступ">
        {tab !== 2 && (
          <button
            className="primary"
            onClick={() =>
              tab === 0
                ? U({ role: "Наблюдатель", login: "", enabled: true })
                : L({ rights: [], name: "" })
            }
          >
            <Plus />
            {tab === 0 ? "Добавить пользователя" : "Создать роль"}
          </button>
        )}
      </Title>
      <article>
        <div className="line">
          {["Учётные записи", "Роли и права", "Сеансы"].map((s, i) => (
            <button
              key={s}
              onClick={() => T(i)}
              className={tab === i ? "on" : ""}
            >
              {s}
            </button>
          ))}
          <span className="grow" />
          <button onClick={() => R(rev + 1)}>
            <RefreshCw />
          </button>
        </div>
        {d &&
          tab === 0 &&
          d.users.map((r: D) => (
            <div className="line setting" key={r.login}>
              <strong>{r.login}</strong> {r.role} ·{" "}
              {r.dept || "Все подразделения"} {r.directory && "· LDAP"}{" "}
              {r.otp && "· 2FA"}
              {!r.enabled && "· Отключён"}
              <span className="grow" />
              <button
                disabled={me.Login === r.login}
                onClick={() => U({ ...r, existing: true })}
              >
                Изменить
              </button>
            </div>
          ))}
        {d &&
          tab === 1 &&
          d.roles.map((r: D) => (
            <div className="setting line" key={r.name}>
              <div>
                <strong>{r.name}</strong>
                <small>
                  {r.rights.includes("*")
                    ? "Все права"
                    : [
                        "Просмотр",
                        ...r.rights.map((k: string) => perms[k]),
                      ].join(" · ")}
                </small>
              </div>
              <span className="grow" />
              <button
                disabled={r.rights.includes("*")}
                onClick={() => L({ ...r, existing: true })}
              >
                Настроить
              </button>
            </div>
          ))}
        {d &&
          tab === 2 &&
          d.sessions.map((r: D) => (
            <div className="setting line" key={r.id}>
              <strong>{r.login}</strong>
              {r.ip} · {date(r.seen)}
              <span className="grow" />
              <Do
                disabled={r.self}
                task={async () => {
                  await api("sessions", { id: r.id }, "DELETE");
                  done();
                }}
              >
                {r.self ? "Этот сеанс" : "Завершить"}
              </Do>
            </div>
          ))}
      </article>
      {d && u && (
        <Dialog title="Учётная запись" small close={() => U(undefined)}>
          <label>
            Логин
            <input
              value={u.login}
              disabled={u.existing}
              onChange={(e) => U({ ...u, login: e.target.value })}
            />
          </label>
          <label>
            Роль
            <select
              value={u.role}
              onChange={(e) => U({ ...u, role: e.target.value })}
            >
              {d.roles.map((r: D) => (
                <option key={r.name}>{r.name}</option>
              ))}
            </select>
          </label>
          <label>
            Подразделение
            <select
              value={u.dept || ""}
              onChange={(e) => U({ ...u, dept: e.target.value })}
            >
              <option value="">Все подразделения</option>
              {cat?.[11].map((r: D) => (
                <option key={r.name}>{r.name}</option>
              ))}
            </select>
          </label>
          {d.ldap && (
            <label className="inline">
              <input
                type="checkbox"
                checked={!!u.directory}
                onChange={(e) => U({ ...u, directory: e.target.checked })}
              />
              Доменная учётная запись
            </label>
          )}
          {!u.directory && (
            <label>
              Пароль · от {me.Min} символов
              <input
                type="password"
                autoComplete="new-password"
                placeholder={u.existing ? "Оставьте пустым для сохранения" : ""}
                onChange={(e) => U({ ...u, password: e.target.value })}
              />
            </label>
          )}
          <label className="inline">
            <input
              type="checkbox"
              checked={u.enabled}
              onChange={(e) => U({ ...u, enabled: e.target.checked })}
            />
            Вход разрешён
          </label>
          {u.otp && (
            <label className="inline">
              <input
                type="checkbox"
                onChange={(e) => U({ ...u, reset: e.target.checked })}
              />
              Сбросить второй фактор
            </label>
          )}
          <Do
            primary
            task={async () => {
              await api("users", u, "PUT");
              done();
            }}
          >
            Сохранить
          </Do>
        </Dialog>
      )}
      {role && (
        <Dialog title="Права роли" small close={() => L(undefined)}>
          <label>
            Название
            <input
              value={role.name}
              disabled={role.existing}
              onChange={(e) => L({ ...role, name: e.target.value })}
            />
          </label>
          <p>Просмотр доступен всем ролям.</p>
          {Object.keys(perms).map((k) => (
            <label key={k} className="inline">
              <input
                type="checkbox"
                checked={role.rights.includes(k)}
                onChange={(e) =>
                  L({
                    ...role,
                    rights: e.target.checked
                      ? [...role.rights, k]
                      : role.rights.filter((a: string) => a !== k),
                  })
                }
              />
              {perms[k]}
            </label>
          ))}
          <Do
            primary
            task={async () => {
              await api("roles", role, "PUT");
              done();
            }}
          >
            Сохранить
          </Do>
        </Dialog>
      )}
    </>
  );
}
function System() {
  const [rev, R] = state(0),
    d = useData("system", rev);
  return (
    <>
      <Title text="Состояние системы">
        <button onClick={() => R(rev + 1)}>
          <RefreshCw />
          Обновить
        </button>
      </Title>
      {d && (
        <>
          <article>
            <h2>PostgreSQL · {d.version}</h2>
            <div className="stats">
              {Object.entries({
                "Объём базы": fmt(Math.ceil(d.size / 1048576)) + " МБ",
                Соединений: d.pool,
                "Время работы": d.uptime,
                Запросов: d.requests,
                "Ошибок HTTP": d.errors,
              }).map(([k, v]) => (
                <div key={k}>
                  <small>{k}</small>
                  <b>{String(v)}</b>
                </div>
              ))}
            </div>
          </article>
          <article>
            <div className="line">
              <h2>Резервные копии</h2>
              <span className="grow" />
              <Do
                primary
                task={async () => {
                  await api("backup", {});
                  R(rev + 1);
                  notify("Копия сохранена на сервере");
                }}
              >
                <HardDrive />
                Создать копию
              </Do>
            </div>
            <p>Плановое копирование · {d.time} по времени сервера</p>
            {d.copies
              .slice()
              .reverse()
              .map((a: D) => (
                <div className="setting line" key={a.name}>
                  <HardDrive />
                  {a.name}
                  <span className="grow" />
                  {(a.bytes / 1048576).toFixed(2)} МБ · {date(a.date)}
                </div>
              ))}
          </article>
        </>
      )}
    </>
  );
}
createRoot(document.getElementById("root")!).render(<App />);
