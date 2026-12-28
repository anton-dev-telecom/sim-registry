# План: пакет `.deb` для Astra Linux SE 1.75

Область плана: подготовить `.deb` для Astra Linux SE 1.75 (Debian 10),
перевести системную установку на пути Debian Policy и сохранить ручную
установку службы systemd как фолбэк.

Пакет не устанавливает PostgreSQL и не зависит от `postgresql-client`.
Администратор БД применяет `Create.sql` и использует подходящие клиентские
утилиты PostgreSQL на сервере БД. Приложение не запускает `pg_dump`.

Репозиторий пакетов и цифровая подпись `.deb` в план не входят. Сборка
создаёт локальный файл `.deb` для установки через `apt install ./...`.
Ручной комплект `build/publish/Linux/` сохраняется как фолбэк.

## Пути установки

| Путь | Назначение |
| --- | --- |
| `/usr/bin/sim-register` | Исполняемый файл и CLI |
| `/etc/sim-register/sim.conf` | Конфигурация, conffile, `0640 root:simreg` |
| `/lib/systemd/system/sim-register.service` | Служба из пакета |
| `/etc/systemd/system/sim-register.service` | Служба при ручной установке |
| `/usr/share/sim-register/Create.sql` | Скрипт подготовки БД |
| `/usr/share/sim-register/Template.xlsx` | Шаблон импорта |
| `/usr/share/sim-register/sim.conf.example` | Пример конфигурации |
| `/usr/share/doc/sim-register/` | `copyright`, changelog, лицензии, документация |

## Правила выполнения шагов

* Каждый шаг завершается зелёными тестами, линтерами и сборкой.
* Шаг не ссылается на файлы, цели `make` и поведение из следующих шагов.
* После каждого шага изменения оформляются отдельным коммитом.
* Пути `/opt/sim-register` и `/etc/sim-register.conf` не используются.
* Пользовательские строки API и интерфейса остаются на русском языке.
* Зависимость `postgresql-client` не добавляется.
* Версия пакета — `$(VERSION)-$(DEB_REVISION)`, по умолчанию `0.1.0-1`.
* Архитектура пакета — `amd64`. Сборка использует `dpkg-deb -Zxz`, чтобы
  `dpkg` 1.19 в Debian 10 не требовал поддержки zstd.

## Шаг 1. Перевести системную установку на пути Debian Policy

### Изменения

1. В `internal/config/config.go` добавить выбор файла конфигурации:
   * если задан непустой `SIM_CONFIG`, читать только его;
   * иначе сначала читать `sim.conf` рядом с исполняемым файлом;
   * если локального файла нет, читать `/etc/sim-register/sim.conf`;
   * если нет ни одного файла, не загружать настройки, как сейчас.
   Явно заданный отсутствующий `SIM_CONFIG` не должен переключаться на
   `/etc/sim-register/sim.conf`. Ошибка в найденном файле не должна приводить
   к чтению следующего файла. Приоритет переменных окружения над файлом
   сохраняется.

2. Добавить модульные тесты `internal/config` для порядка выбора файла:
   * явный `SIM_CONFIG`;
   * локальный `sim.conf`;
   * системный `/etc/sim-register/sim.conf`;
   * отсутствие обоих файлов;
   * ошибка локального файла и отсутствие перехода к системному;
   * явный отсутствующий `SIM_CONFIG` и отсутствие перехода к системному.
   Для тестов заменить системный путь через внутреннюю переменную или
   передавать пути в тестируемую функцию.

3. Обновить `deploy/sim-register.service`:
   * `Environment=SIM_CONFIG=/etc/sim-register/sim.conf`;
   * `ExecStart=/usr/bin/sim-register`.
   Остальные параметры службы сохранить.

4. Обновить ручную установку в `docs/Install.md`:
   * создать пользователя и группу `simreg`;
   * установить бинарник в `/usr/bin/sim-register`;
   * создать `/etc/sim-register` и установить
     `/etc/sim-register/sim.conf` с правами `0640 root:simreg`;
   * установить unit в `/etc/systemd/system/sim-register.service`;
   * заменить команды `/opt/sim-register/sim-register` на
     `sim-register`;
   * описать выбор конфигурации рядом с бинарником и в
     `/etc/sim-register/sim.conf`.
   Сохранить раздел ручной установки systemd как фолбэк.

5. Обновить упоминания старых путей в `README.md`, `docs/Guide.md`,
   `docs/Architecture.md` и `AGENTS.md`. Локальная сборка и запуск из
   `build/` с файлом `build/sim.conf` продолжают работать.

### Проверка

```sh
go test ./... -count=1
make lint
make build
make publish
```

Проверить, что `build/publish/Linux/sim-register.service` содержит
`/usr/bin/sim-register` и `/etc/sim-register/sim.conf`.

### Результат шага

Приложение находит системную конфигурацию без `SIM_CONFIG`. Ручная установка
systemd использует пути FHS. Пакет ещё не собирается.

## Шаг 2. Добавить сборку `.deb`

### Изменения

1. Добавить каталог `deploy/deb/`:
   * шаблон `control` с полями `Package: sim-register`, `Version`,
     `Architecture: amd64`, `Maintainer`, `Section: admin`,
     `Priority: optional`, `Depends: adduser, init-system-helpers`,
     `Description` и `Installed-Size`;
   * `conffiles` с путём `/etc/sim-register/sim.conf`;
   * `postinst`, `prerm` и `postrm` на POSIX `sh`;
   * файл `copyright` с лицензией Apache-2.0 и сведениями об авторе;
   * шаблон Debian changelog для `/usr/share/doc/sim-register/`.

2. В `postinst` при `configure`:
   * идемпотентно создать системную группу и пользователя `simreg` без
     домашнего каталога и с оболочкой `/usr/sbin/nologin`;
   * установить владельца `root:simreg` и права `0640` на
     `/etc/sim-register/sim.conf`;
   * выполнить `daemon-reload`, только если systemd реально работает;
   * при первой установке не включать и не запускать службу;
   * при обновлении перезапустить службу, только если она активна.
     Остановленная или упавшая служба остаётся остановленной.

3. В `prerm` при `remove` и `deconfigure` остановить и отключить службу,
   если systemd работает. При `upgrade` службу не останавливать.

4. В `postrm` выполнить `daemon-reload` при наличии systemd. При `purge`
   не удалять пользователя `simreg`, чтобы не менять системный UID.
   Конфигурацию при `purge` удаляет `dpkg` как conffile.

5. Подготовить staging-дерево пакета:
   * `/usr/bin/sim-register` — режим `0755`;
   * `/lib/systemd/system/sim-register.service` — режим `0644`;
   * `/etc/sim-register/sim.conf` из `deploy/sim.conf.example` — начальные
     права `0640 root:root`, затем `postinst` меняет группу на `simreg`;
   * `/usr/share/sim-register/Create.sql`, `Template.xlsx` и
     `sim.conf.example`;
   * `/usr/share/doc/sim-register/` с `copyright`, сжатым changelog,
     `LICENSE`, `NOTICE`, `README.md` и `docs/`;
   * каталог `/etc/sim-register` с режимом `0755 root:root`.

6. В `Makefile`:
   * добавить `DEB_REVISION ?= 1` и `DEB_VERSION := $(VERSION)-$(DEB_REVISION)`;
   * добавить цель `deb`, которая собирает интерфейс, бинарник и пакет
     `build/sim-register_$(DEB_VERSION)_amd64.deb`;
   * собирать через `dpkg-deb --root-owner-group -Zxz --build`;
   * в `publish` включать `.deb` в `build/publish/` и сохранять ручной
     комплект `build/publish/Linux/`;
   * не менять цель `build`.

### Проверка

```sh
go test ./... -count=1
make lint
make build
make deb
dpkg-deb --info build/sim-register_0.1.0-1_amd64.deb
dpkg-deb --contents build/sim-register_0.1.0-1_amd64.deb
make publish
```

Проверить:

* в `Depends` есть `adduser` и `init-system-helpers`, но нет
  `postgresql-client`;
* в пакете нет путей `/opt/sim-register` и `/etc/sim-register.conf`;
* все maintainer-скрипты проходят `sh -n`;
* `sim-register` — статический ELF-файл `amd64`;
* `/etc/sim-register/sim.conf` указан в `conffiles`.

Установить пакет в окружение Debian 10 и проверить:

* `apt install ./sim-register_0.1.0-1_amd64.deb` или `dpkg -i` проходит без
  отсутствующих зависимостей;
* созданы пользователь `simreg` и конфигурация с правами `0640 root:simreg`;
* служба не запущена и не включена;
* после изменения конфигурации и установки пакета с `DEB_REVISION=2`
  изменения conffile сохраняются;
* `remove` оставляет конфигурацию, `purge` удаляет её и сохраняет
  пользователя;
* установка не требует systemd в chroot или контейнере.

На машине с systemd проверить `systemctl enable --now sim-register`,
`systemctl status sim-register` и запись в журнале. На Astra Linux SE 1.75
повторить установку и запуск службы на целевом стенде.

### Результат шага

Команда `make deb` собирает пригодный для Debian 10 пакет. `make publish`
выдаёт `.deb` и сохраняет ручной systemd-комплект. Документация ещё не
описывает пакет как основной способ установки.

## Шаг 3. Описать установку из `.deb`

### Изменения

1. В `docs/Install.md` сделать установку из `.deb` основным разделом:
   * подготовка БД администратором PostgreSQL с помощью
     `/usr/share/sim-register/Create.sql` или файла из-под пакета;
   * установка `apt install ./sim-register_0.1.0-1_amd64.deb`;
   * отсутствие зависимости от `postgresql-client` и требования к
     клиентским утилитам на сервере БД;
   * заполнение `/etc/sim-register/sim.conf` с правами `0640 root:simreg`;
   * первый запуск через `systemctl enable --now sim-register`;
   * проверка версии командой `sim-register version` и через раздел
     «Система»;
   * обновление пакетом, резервная копия БД перед обновлением и перезапуск
     активной службы;
   * поведение `apt remove` и `apt purge`;
   * удаление ручного unit из `/etc/systemd/system/sim-register.service`
     перед переходом на пакет, иначе он перекрывает unit из
     `/lib/systemd/system/`.

2. Сохранить раздел ручной установки systemd как отдельный фолбэк. Указать,
   что он нужен, если нельзя установить пакет. Описать установку того же
   бинарника в `/usr/bin/sim-register`, конфигурации в
   `/etc/sim-register/sim.conf` и unit в `/etc/systemd/system/`.

3. Обновить:
   * `docs/Guide.md` — команда `sim-register version` и установка из пакета;
   * `docs/Architecture.md` — цель `make deb`, staging-дерево и состав
     пакета;
   * `README.md` — требование `dpkg-deb`, команды `make deb` и
     `make publish`, установка `.deb`, каталог `deploy/deb/`;
   * `AGENTS.md` — цель `make deb`, требование `dpkg-deb`, пути пакета,
     правила maintainer-скриптов и отсутствие `postgresql-client`.

4. Не изменять `CHANGELOG.md` и `version.txt` вручную. Новых зависимостей
   приложения нет, поэтому `licenses/README.md` не меняется.

### Проверка

```sh
make lint
make build
make deb
```

Проверить, что все пути и команды в документации совпадают с содержимым
пакета и unit-файлом. Проверить ручную инструкцию по тексту: она не должна
содержать `/opt/sim-register` и `/etc/sim-register.conf`.

### Результат шага

Документация описывает `.deb` как основной способ установки. Ручная установка
systemd остаётся полным фолбэком на тех же путях Debian Policy.
