# Сборка и пакеты поставки

Версия приложения берётся из `version.txt` (`VERSION` в `Makefile`). Цели
`build`, `deb` и `publish` передают её в компоновщик Go через `LDFLAGS`
(`-X .../internal/version.Version=$(VERSION)`). Простой вызов `go build` без
`make` оставляет версию `dev`. Бинарник встраивает каталог `ui/dist`, миграции
`migrations` и файл `docs/openapi.yaml` через директивы `//go:embed` в
`main.go`.

## Цели `build`, `deb` и `publish`

* `make build` — запускает цель `ui` (при отсутствии `node_modules` выполняет
  `npm ci`, затем `npm run build` в `ui/`) и собирает бинарник в
  `build/sim-register`. На Linux x86-64 результатом является статический
  ELF-файл `amd64`. Цель `build` не требует `dpkg-deb` и не меняется целью `deb`:

  ```sh
  CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o build/sim-register .
  ```

* `make deb` — зависит от `build`. Собирает пакет
  `build/sim-register_$(DEB_VERSION)_amd64.deb`. Версия пакета вычисляется как
  `DEB_VERSION := $(VERSION)-$(DEB_REVISION)`. Значение `DEB_REVISION` по
  умолчанию равно `1`, поэтому файл называется
  `build/sim-register_0.1.0-1_amd64.deb`. Для цели нужны `dpkg-deb` (из пакета
  `dpkg` или `dpkg-dev`) и утилита `xz` на `PATH` машины сборки.
* `make publish` — зависит от `deb` и поэтому тоже требует `dpkg-deb`. Полностью
  пересоздаёт каталог `build/publish/`. В корень `build/publish/` кладёт файл
  `.deb`, файлы `LICENSE`, `NOTICE`, `README.md`, `Template.xlsx` и каталоги
  `docs/` и `licenses/`. В подкаталог `build/publish/Linux/` кладёт ручной
  комплект-фолбэк: `sim-register` (собран с `GOOS=linux GOARCH=amd64` и
  `LDFLAGS`), `Create.sql`, `sim.conf.example` и `sim-register.service`.

Так как `README.md` и каталог `docs/` копируются в пакет при сборке, после
правки документации выполняйте `make deb` или `make publish` заново.

## Staging-дерево и состав пакета

Цель `deb` собирает пакет из временного дерева `build/deb-root`
(`DEB_STAGE`). Перед сборкой старое дерево удаляется, после сборки оно
удаляется снова. Все каталоги в дереве получают права `0755`. Структура и
источники файлов:

```text
build/deb-root/
├── DEBIAN/
│   ├── control        # из deploy/deb/control, подставляются Version и Installed-Size
│   ├── conffiles      # из deploy/deb/conffiles: /etc/sim-register/sim.conf
│   ├── md5sums        # md5sum всех файлов в etc, lib и usr
│   ├── postinst       # из deploy/deb/postinst, режим 0755
│   ├── prerm          # из deploy/deb/prerm, режим 0755
│   └── postrm         # из deploy/deb/postrm, режим 0755
├── etc/
│   └── sim-register/
│       └── sim.conf   # копия deploy/sim.conf.example, при сборке 0640 root:root
├── lib/
│   └── systemd/
│       └── system/
│           └── sim-register.service  # копия deploy/sim-register.service, 0644
└── usr/
    ├── bin/
    │   └── sim-register              # копия build/sim-register, 0755
    └── share/
        ├── sim-register/
        │   ├── Create.sql            # 0644
        │   ├── Template.xlsx         # 0644
        │   └── sim.conf.example      # 0644
        └── doc/
            └── sim-register/
                ├── copyright         # deploy/deb/copyright (Apache-2.0), 0644
                ├── changelog.gz      # deploy/deb/changelog с версией, gzip -9 -n
                ├── LICENSE           # 0644
                ├── NOTICE            # 0644
                ├── README.md         # 0644
                └── docs/             # полная копия docs/ репозитория, файлы 0644
```

Начальный владелец файлов в архиве — `root:root`. Это обеспечивает флаг
`dpkg-deb --root-owner-group`, даже если сборку запускал обычный пользователь.
Группу `simreg` для `sim.conf` при установке задаёт уже скрипт `postinst`.

Пакет собирается командой:

```sh
dpkg-deb --root-owner-group -Zxz --build build/deb-root build/sim-register_0.1.0-1_amd64.deb
```

Флаг `-Zxz` задаёт сжатие данных `xz`, а не `zstd`. Это сохраняет совместимость
с `dpkg` 1.19 в Debian 10 и Astra Linux SE 1.75.

Поле `Depends` в шаблоне `deploy/deb/control` содержит только
`adduser, init-system-helpers`. Пакет не зависит от `postgresql-client` и не
устанавливает сервер PostgreSQL. Другие поля `control`: `Package: sim-register`,
`Architecture: amd64`, `Maintainer`, `Section: admin`, `Priority: optional` и
`Version`. Поле `Installed-Size` вычисляется как сумма
`du -sk` по каталогам `etc`, `lib` и `usr` в КиБ. Пакет не подписывается и
ставится локально через `apt install ./...`.

Пакет не запускает `Create.sql` автоматически. Подготовку БД выполняет
администратор PostgreSQL. Установленный пакет кладёт файлы по следующим путям:

| Путь в системе | Источник в пакете |
| --- | --- |
| `/usr/bin/sim-register` | `usr/bin/sim-register` |
| `/etc/sim-register/sim.conf` | `etc/sim-register/sim.conf` (conffile, после `postinst` `0640 root:simreg`) |
| `/lib/systemd/system/sim-register.service` | `lib/systemd/system/sim-register.service` |
| `/usr/share/sim-register/Create.sql`, `Template.xlsx`, `sim.conf.example` | `usr/share/sim-register/` |
| `/usr/share/doc/sim-register/` | `usr/share/doc/sim-register/` |

Unit из пакета (`deploy/sim-register.service`) задаёт `User=simreg`,
`Group=simreg`, `Environment=SIM_CONFIG=/etc/sim-register/sim.conf` и
`ExecStart=/usr/bin/sim-register`. При ручной установке тот же unit ставится
в `/etc/systemd/system/sim-register.service`. Путь в `/etc/systemd/system/`
перекрывает `/lib/systemd/system/sim-register.service`, поэтому перед
установкой пакета ручной unit удаляется.

## Правила maintainer-скриптов

Скрипты `deploy/deb/postinst`, `prerm` и `postrm` написаны на POSIX `sh`. Все
три скрипта используют `set -e` и завершаются явным `exit 0`. Они не вызывают
клиентские программы PostgreSQL и не меняют данные в базе. Работа со службой
через `systemctl` проверяет наличие команды `systemctl`. В `postinst` и `prerm`
дополнительно проверяется каталог `/run/systemd/system` (systemd запущен).
Поэтому установка и удаление работают в chroot или контейнере без systemd.

* `postinst` выполняет действия только при аргументе `configure`:
  * идемпотентно создаёт системную группу `simreg` (`addgroup --system`) и
    пользователя `simreg` (`adduser --system`, группа `simreg`, каталог
    `/nonexistent` без создания, оболочка `/usr/sbin/nologin`);
  * если существует `/etc/sim-register/sim.conf`, задаёт ему `root:simreg` и
    режим `0640` (conffile сохраняет правки администратора);
  * при работающем systemd вызывает `systemctl daemon-reload`;
  * при непустом `$2` (обновление или переустановка с указанием прежней версии)
    вызывает `systemctl try-restart sim-register.service`, только если
    `systemctl is-active --quiet sim-register.service` вернула успех;
  * при первой установке (`$2` пуст) службу не включает и не запускает.
  * Остановленная или упавшая служба при обновлении не перезапускается и не
    запускается.
* `prerm` при аргументах `remove` или `deconfigure` выполняет
  `systemctl stop sim-register.service` и `systemctl disable sim-register.service`
  (с `|| true`), только если systemd работает. При `upgrade` и
  `failed-upgrade` службу не останавливает.
* `postrm` вызывает `systemctl daemon-reload` (`|| true`), если команда
  `systemctl` найдена в системе. При `purge` пользователь и группа `simreg`
  не удаляются, чтобы системные UID и GID не менялись. Файл
  `/etc/sim-register/sim.conf` при `purge` удаляет сам `dpkg` как conffile.
  При `remove` этот файл остаётся на диске.
