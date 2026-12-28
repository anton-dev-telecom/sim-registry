# Лицензии сторонних компонентов

Код SIM Register распространяется под лицензией Apache License 2.0. Текст
лицензии проекта находится в файле [`LICENSE`](../LICENSE).

В этом каталоге собраны лицензии сторонних компонентов, которые входят в
дистрибутив SIM Register. Версии взяты из `go.mod` и `ui/package-lock.json`.
Тексты лицензий приведены без изменений.

Инструменты сборки (`typescript`, `esbuild`, ESLint и `@types/*`) в дистрибутив
не входят. Их лицензии здесь не приведены.

## Серверная часть (Go)

| Компонент | Версия | Лицензия | Назначение | Файл |
| --- | --- | --- | --- | --- |
| Go runtime | 1.27.5 | BSD-3-Clause | Среда выполнения бинарника | `go/LICENSE-Go.txt` |
| `golang.org/x/*` | см. модули | Дополнительный патентный грант | Все модули `golang.org/x/*` | `go/PATENTS-golang.org-x.txt` |
| `github.com/Azure/go-ntlmssp` | 0.1.1 | MIT | NTLM-аутентификация LDAP | `go/github.com_Azure_go-ntlmssp.txt` |
| `github.com/go-asn1-ber/asn1-ber` | 1.5.8 | MIT | ASN.1 BER для LDAP | `go/github.com_go-asn1-ber_asn1-ber.txt` |
| `github.com/go-ldap/ldap/v3` | 3.4.15 | MIT | LDAP-клиент | `go/github.com_go-ldap_ldap_v3.txt` |
| `github.com/google/uuid` | 1.6.0 | BSD-3-Clause | Идентификаторы UUID | `go/github.com_google_uuid.txt` |
| `github.com/lib/pq` | 1.12.3 | MIT | Драйвер PostgreSQL | `go/github.com_lib_pq.txt` |
| `github.com/mfridman/interpolate` | 0.2.0 | MIT | Подстановка переменных в SQL | `go/github.com_mfridman_interpolate.txt` |
| `github.com/pressly/goose/v3` | 3.30.2 | MIT | SQL-миграции | `go/github.com_pressly_goose_v3.txt` |
| `github.com/richardlehane/mscfb` | 1.0.10 | Apache-2.0 | Чтение файлов Excel | `go/github.com_richardlehane_mscfb.txt` |
| `github.com/richardlehane/msoleps` | 1.0.6 | Apache-2.0 | Чтение файлов Excel | `go/github.com_richardlehane_msoleps.txt` |
| `github.com/tiendc/go-deepcopy` | 1.7.2 | MIT | Копирование структур Excel | `go/github.com_tiendc_go-deepcopy.txt` |
| `github.com/xuri/efp` | 0.0.3-0.20260924042702-217b81952dec | BSD-3-Clause | Формулы Excel | `go/github.com_xuri_efp.txt` |
| `github.com/xuri/excelize/v2` | 2.11.1 | BSD-3-Clause | Импорт и экспорт Excel | `go/github.com_xuri_excelize_v2.txt` |
| `github.com/xuri/nfp` | 0.0.2-0.20250530014748-2ddeb826f9a9 | BSD-3-Clause | Форматы чисел Excel | `go/github.com_xuri_nfp.txt` |
| `go.uber.org/multierr` | 1.11.0 | MIT | Объединение ошибок Goose | `go/go.uber.org_multierr.txt` |
| `golang.org/x/crypto` | 0.62.0 | BSD-3-Clause | Пароли и шифрование | `go/golang.org_x_crypto.txt` |
| `golang.org/x/net` | 0.65.0 | BSD-3-Clause | Сетевые функции LDAP | `go/golang.org_x_net.txt` |
| `golang.org/x/sync` | 0.25.0 | BSD-3-Clause | Синхронизация | `go/golang.org_x_sync.txt` |
| `golang.org/x/sys` | 0.51.0 | BSD-3-Clause | Служба Windows и системные вызовы | `go/golang.org_x_sys.txt` |
| `golang.org/x/text` | 0.45.0 | BSD-3-Clause | Обработка текста | `go/golang.org_x_text.txt` |

## Веб-интерфейс (UI)

| Компонент | Версия | Лицензия | Назначение | Файл |
| --- | --- | --- | --- | --- |
| `@fontsource-variable/inter` | 5.3.2 | OFL-1.1 | Шрифт Inter | `ui/@fontsource-variable_inter.txt` |
| `lucide-react` | 0.545.0 | ISC и MIT | Набор значков | `ui/lucide-react.txt` |
| `react` | 19.2.4 | MIT | Веб-интерфейс | `ui/react.txt` |
| `react-dom` | 19.2.4 | MIT | Веб-интерфейс | `ui/react-dom.txt` |
| `scheduler` | 0.27.0 | MIT | Планировщик React DOM | `ui/scheduler.txt` |
