# krot

[English](README.md) | **Русский** | [简体中文](README.zh.md) | [繁體中文](README.zh-Hant.md) | [Español](README.es.md) | [Português](README.pt.md) | [한국어](README.ko.md) | [日本語](README.ja.md) | [العربية](README.ar.md) | [Français](README.fr.md) | [Deutsch](README.de.md)

`krot` — консольная утилита для управления туннелями **WireGuard** и **AmneziaWG**
(1.x, 2.0, 3.1) на Linux-серверах: создание и удаление интерфейсов, управление клиентами
(peer'ами), выдача клиентских конфигов, QR-кодов и ключей AmneziaVPN (`vpn://…`).

Название **krot** — это «крот»: животное, которое роет туннели.

- Один статический бинарь без зависимостей (Go, `CGO_ENABLED=0`).
- Операции с клиентами **не перезапускают и не пересоздают интерфейс**: только точечные
  `wg|awg set <if> peer …` — остальные клиенты не затрагиваются.
- Конфиг интерфейса — единственный источник правды: никаких отдельных баз, метаданные krot
  хранятся в комментариях, конфиги, созданные не krot, читаются и сохраняются без изменений.
- Предсказуемый вывод: таблицы для людей, `--json` и коды выхода для автоматизации.
- NAT, forwarding и firewall krot не настраивает.

Полное техническое задание — [`docs/SPEC.md`](docs/SPEC.md).

## Требования

| | |
|---|---|
| ОС | Ubuntu 22.04 / 24.04 / 26.04, Debian 12 / 13, AlmaLinux (Rocky, RHEL) 9 / 10 |
| Архитектуры | `amd64`, `arm64` |
| Для `--type wg` | `wireguard-tools` (`wg`, `wg-quick`), модуль ядра WireGuard |
| Для `--type awg*` | `amneziawg-tools` (`awg`, `awg-quick`) и модуль ядра AmneziaWG **или** `amneziawg-go` |
| Всегда | `iproute2` (`ip`), `systemd` |
| Права | root (кроме `--help`, `--version`, `--doctor`, `--udp-checker`; `--udp-listener` — root только для портов `<1024` или при недоступном `/proc/net/udp{,6}`) |

krot сам ничего из этого не устанавливает. Если программы нет — ошибка с кодом `6` и
названием пакета.

### Версии AmneziaWG

Перед `--create` krot проверяет, что установленная AmneziaWG поддерживает запрошенный тип:

| Тип | amneziawg-tools | модуль ядра | netlink-семейство | amneziawg-go |
|---|---|---|---|---|
| `awg` (1.0) | 1.0.20240213 | — | ≥ 1 | 0.1.0 |
| `awg` с `--i1` (1.5) | 1.0.20250901 | 1.0.20251009 | ≥ 2 | 0.2.13 |
| `awg2` (2.0) | 1.0.20250901 | 1.0.20251009 | ≥ 2 | 0.2.15 |
| `awg3` (3.1) | 3.1.20260812 | 3.1.20260812 | ≥ 3 | 3.1.20260812 |

Некоторые сборки сообщают версию-«заглушку» (например, `awg --version` у tools 1.x почти
всегда печатает `1.0.20210914`, модуль, собранный `make`, — `1.0.0`). Такие версии дают
предупреждение, а не ошибку; ошибка `6` — только если версия надёжно распознана и ниже нужной.
Если версия на самом деле старая, не запустится unit, и krot откатит изменения.

## Установка

### Автоматические обновления из APT- и DNF-репозиториев

Установите начальный DEB или RPM из GitHub Releases, как показано ниже. Пакет сам
устанавливает публичный ключ и конфигурацию репозитория:
- APT: `/usr/share/keyrings/krot-repo.gpg` и `/etc/apt/sources.list.d/krot.list` с
  `signed-by=/usr/share/keyrings/krot-repo.gpg`.
- DNF: `/usr/share/krot/krot-repo.asc` и `/etc/yum.repos.d/krot.repo` с
  `gpgcheck=1`, `repo_gpgcheck=1` и локальным `gpgkey`.

Repo-конфиги имеют тип `config|noreplace`: обновление пакета обновляет ключи и
неизменённые конфиги, сохраняя локальные изменения администратора. Публичный ключ и его
отпечаток доступны для проверки по адресам
<https://snmp161.github.io/krot/krot-repo.asc> и
<https://snmp161.github.io/krot/krot-repo-fingerprint.txt>.

После первичной установки обновляйте Debian и Ubuntu так:

```sh
sudo apt update
sudo apt install --only-upgrade krot
```

В RPM-системах (AlmaLinux, Rocky, RHEL):

```sh
sudo dnf upgrade krot
```

### Ручная загрузка из GitHub Releases

Устанавливайте из пакетов или бинарей со страницы релизов
<https://github.com/snmp161/krot/releases>, обязательно проверяя контрольную сумму.

`gh attestation verify` требует GitHub CLI 2.49 или новее. Если дистрибутив
предлагает более старую версию (например, Ubuntu 24.04), установите актуальный `gh`
со [страницы официальных релизов GitHub CLI](https://github.com/cli/cli/releases).

```sh
VERSION=0.12.0
BASE=https://github.com/snmp161/krot/releases/download/v$VERSION

# скачать пакет и список контрольных сумм
wget "$BASE/krot_${VERSION}_amd64.deb" "$BASE/SHA256SUMS"
# проверить: должно быть "krot_..._amd64.deb: OK"
gh attestation verify SHA256SUMS --repo snmp161/krot
sha256sum --check --ignore-missing SHA256SUMS
# установить
sudo dpkg -i "krot_${VERSION}_amd64.deb"
```

RPM-системы (AlmaLinux, Rocky, RHEL):

```sh
wget "$BASE/krot-${VERSION}-1.x86_64.rpm" "$BASE/SHA256SUMS"
gh attestation verify SHA256SUMS --repo snmp161/krot
sha256sum --check --ignore-missing SHA256SUMS
sudo rpm -i "krot-${VERSION}-1.x86_64.rpm"
```

Бинарь без пакета: скачайте `krot-linux-amd64` (или `krot-linux-arm64`) и `SHA256SUMS`,
проверьте так же и установите `sudo install -m 0755 krot-linux-amd64 /usr/bin/krot`.

```sh
wget "$BASE/LICENSE" "$BASE/THIRD_PARTY_NOTICES"
```

Для `arm64` используйте файлы `*_arm64.deb`, `*.aarch64.rpm`, `krot-linux-arm64`.

## Использование

```
krot <действие> [флаги]
```

Ровно одно действие за запуск; флаги только в длинной форме `--flag value` или `--flag=value`.
Флаг, не подходящий к действию, — ошибка `2`. Полная справка — `krot --help`.

### Туннели

```sh
# создать AmneziaWG 2.0 (dual-stack), имя выберется автоматически: awg0, awg1, …
sudo krot --create --type awg2 --ip 10.8.0.1/24,fd00:8::1/64 --port 51820 \
          --endpoint vpn.example.com --dns 1.1.1.1,9.9.9.9

# WireGuard с явным именем и MTU
sudo krot --create --type wg --interface wg0 --ip 10.9.0.1/24 --port 51821 \
          --endpoint 203.0.113.10 --mtu 1420

# AmneziaWG 1.5 с пакетом-сигнатурой I1 (krot проверяет синтаксис CPS и длину — до 2048 символов)
sudo krot --create --type awg --ip 10.10.0.1/24 --port 51822 --endpoint vpn.example.com \
          --i1 '<b 0xf6ab3267fa><r 16>'

# AmneziaWG 3.1 (Header Protection, RandomTrailers, DisableCookies включены всегда)
sudo krot --create --type awg3 --ip 10.11.0.1/24 --port 51823 --endpoint vpn.example.com

sudo krot --list                         # все туннели
sudo krot --list --type awg2 --json      # фильтры --type/--interface/--ip/--port, по И
sudo krot --down --interface awg0        # systemctl stop awg-quick@awg0
sudo krot --up --interface awg0          # systemctl start; повторный --up — «already up», код 0
sudo krot --delete --interface awg0      # спросит подтверждение, если есть клиенты
sudo krot --delete --interface awg0 --yes
```

### Диагностика

```sh
krot --doctor   # работает и без root: утилиты, модули ядра, версии AmneziaWG, каталоги
```

Вывод — таблица `CHECK/STATUS/DETAIL` со статусами `ok` / `warn` / `fail`. Код выхода
`0`, если нет ни одного `fail`, иначе `6`. Ничего не меняет, блокировку не берёт.

#### Диагностика UDP-портов

`krot` умеет проверять, какие UDP-порты реально проходят между двумя хостами. Это полезно,
когда хостинг или его uplink фильтрует часть портов (например, из-за DDoS-правил).

На сервере запускается listener:

```sh
# один порт
sudo krot --udp-listener --port 51820 --listen-duration 30m

# диапазон портов (до 1024 портов, по сокету на порт)
sudo krot --udp-listener --port 51820:51830
```

Listener отвечает на три типа датаграмм:
- `ping SEQ:N` → `pong SEQ:N`;
- `ECHO <text>` → `<text>`;
- `TIME` → текущее unix-время в миллисекундах.

Listener — открытый UDP-отражатель на всех интерфейсах. Запускайте его только
на время диагностики и обязательно останавливайте после неё (`Ctrl+C`/`SIGTERM`).

На клиенте запускается checker:

```sh
# проверить один порт
krot --udp-checker --address 203.0.113.1 --port 51820

# проверить диапазон
krot --udp-checker --address 203.0.113.1 --port 51820:51830

# увеличить размер echo-payload (1–1400 байт, по умолчанию 64) — можно подобрать MTU
krot --udp-checker --address 203.0.113.1 --port 51820 --echo-size 1400

# задать число воркеров и показывать прогресс
krot --udp-checker --address 203.0.113.1 --port 51820:51830 --workers 64 --verbose
```

Checker по умолчанию шлёт по 3 пакета каждого типа на порт (`--count`, 1–100) и ждёт
ответа `--timeout` (по умолчанию 2s). Порты проверяются параллельно в 32 воркера;
`--workers` задаёт значение от 1 до 100. `--verbose` выводит диапазон и результаты портов
по мере готовности в stderr; у listener этот флаг включает журнал клиентов и типов запросов.
Вывод — таблица:

```
PORT     STATUS   PING    ECHO    TIME (min/avg/max)   DETAIL
51820    ok       3/3     3/3     12/24/45 ms          -
51821    filtered 0/3     0/3     -                    timeout
```

Статусы:
- `ok` — все ping и echo получили корректные ответы;
- `filtered` — хотя бы один пакет не получил ответа (порт, скорее всего, фильтруется);
- `error` — получен некорректный ответ.

При `--json` выводится массив объектов с полями `port`, `status`, `ping_sent`, `ping_ok`,
`echo_sent`, `echo_ok`, `time_sent`, `time_ok`, `rtt_min_ms`, `rtt_avg_ms`, `rtt_max_ms`,
`detail`.

При `Ctrl+C`/`SIGTERM` checker выводит результаты полностью проверенных портов в выбранном
формате и завершается с кодом `10`; незавершённые порты в предварительный вывод не входят.

`--udp-checker` работает без root. `--udp-listener` требует root только если в диапазоне
есть порты `<1024` или `/proc/net/udp` и `/proc/net/udp6` недоступны текущему пользователю.
По умолчанию listener останавливается через 15 минут. Изменить предел можно флагами
`--listen-duration N`, `--listen-duration Nm` или `--listen-duration Nh`, максимум
до 24 часов. По истечении времени выводится сообщение в stderr и программа
завершается с кодом `0`.

Пример `--list`:

```
INTERFACE  TYPE  VERSION  ADDRESS                   PORT   STATUS  CLIENTS
awg0       awg2  2.0      10.8.0.1/24,fd00:8::1/64  51820  up      12 (1 locked)
wg0        wg    -        10.9.0.1/24               51821  down    3
```

MTU по умолчанию: `wg` — 1420, `awg`/`awg2` — 1376, `awg3` — 1280. Параметры обфускации
(Jc, S1–S4, H1–H4, …) генерируются автоматически в безопасных диапазонах и проверяются
валидатором (раздел 7 ТЗ).

### Клиенты

```sh
# добавить клиента: адреса выдаются автоматически (первый свободный /32 и /128),
# клиентский конфиг печатается ОДИН раз — приватный ключ клиента нигде не хранится
sudo krot --add-client --interface awg0 --id phone-sergei --allowed-ips 0.0.0.0/0,::/0

# с PresharedKey и QR-кодом в терминале
sudo krot --add-client --interface awg0 --id laptop --allowed-ips 0.0.0.0/0 --psk --qr

# ключ для приложения AmneziaVPN: одна строка vpn://…
sudo krot --add-client --interface awg0 --id tablet --allowed-ips 0.0.0.0/0,::/0 --amnezia-key

# команды CLI KeeneticOS: подключить роутер Keenetic клиентом (wg и awg 1.0/1.5/2.0, только IPv4)
sudo krot --add-client --interface wg0 --id keenetic --allowed-ips 0.0.0.0/0 --keenetic

# команды UCI OpenWrt (WireGuard и AmneziaWG)
sudo krot --add-client --interface wg0 --id openwrt --allowed-ips 0.0.0.0/0 --openwrt
sudo krot --add-client --interface awg0 --id openwrt-awg --allowed-ips 0.0.0.0/0 --openwrt

# команды MikroTik RouterOS и VyOS CLI (только нативный WireGuard)
sudo krot --add-client --interface wg0 --id mikrotik --allowed-ips 0.0.0.0/0 --mikrotik
sudo krot --add-client --interface wg0 --id vyos --allowed-ips 0.0.0.0/0 --vyos

# конкретный адрес клиента
sudo krot --add-client --interface awg0 --id router --allowed-ips 10.8.0.0/24 --ip 10.8.0.50/32

# конфиг, созданный не krot, без метаданных: endpoint передаётся явно (в конфиг сервера не пишется)
sudo krot --add-client --interface office --id guest --allowed-ips 0.0.0.0/0 --endpoint 203.0.113.10

# свой DNS для одного клиента (в конфиг сервера не пишется)
sudo krot --add-client --interface awg0 --id kid-phone --allowed-ips 0.0.0.0/0 --dns 94.140.14.15

sudo krot --list-client --interface awg0
sudo krot --list-client --interface awg0 --id phone-sergei --json
sudo krot --lock-client   --interface awg0 --id laptop    # повторно — «already locked», код 0
sudo krot --unlock-client --interface awg0 --id laptop
sudo krot --delete-client --interface awg0 --id laptop
```

`--allowed-ips` — это `AllowedIPs` в конфиге **клиента** (что клиент направляет в туннель).
DNS клиента: `--dns`, если задан; иначе `# krot:dns` интерфейса (`--dns` при `--create`); иначе
строки `DNS` из `[Interface]` конфига сервера; если DNS нет нигде — строки `DNS` в конфиге клиента нет.
Адреса клиентам выдаются из подсети интерфейса, кроме адреса сети, broadcast и адреса сервера.
Подсети `/31` и `/127` (RFC 3021, RFC 6164) тоже поддерживаются: в них оба адреса рабочие, поэтому
туннель «сервер + один клиент» можно создать так: `--create … --ip 10.8.0.0/31,fd00:8::/127`.
При автоматической выдаче широкие `AllowedIPs` peer'ов (шире `/32` и `/128`) считаются
маршрутами, а не занятыми адресами. Поэтому клиент может получить адрес внутри такого
маршрута. Перед добавлением клиентов проверяйте существующие site-to-site-маршруты.
Сохраните выданный конфиг сразу: повторно получить его нельзя, только удалить клиента и
добавить заново. QR выводится компактными Unicode quadrant-символами (2×2 модуля
на ячейку) и рассчитан на тёмный фон терминала.

При наличии `--qr`, `--amnezia-key`, `--keenetic`, `--openwrt`, `--mikrotik` или `--vyos`
стандартный конфиг не печатается. Все выбранные представления выводятся в порядке:
AmneziaVPN key, QR-код, команды KeeneticOS, OpenWrt, MikroTik RouterOS и VyOS.

`--amnezia-key` печатает ключ AmneziaVPN — одну строку `vpn://…`, которую
вставляют в приложении AmneziaVPN («Вставить ключ»), например, переслав через мессенджер. Внутри
тот же клиентский конфиг: `vpn://` + base64url без `=` от `qCompress` из Qt (4 байта длины
big-endian + zlib). Ключ работает для всех типов, включая `wg`. QR-код при `--qr` содержит текст
конфига — его можно отсканировать в AmneziaVPN и AmneziaWG, а для типа `wg` — и в WireGuard.

`--openwrt`, `--mikrotik` и `--vyos` печатают команды OpenWrt UCI, MikroTik RouterOS
и VyOS CLI соответственно. OpenWrt поддерживает WireGuard и AmneziaWG; MikroTik
и VyOS — только нативный WireGuard. Все три формата поддерживают IPv4 и IPv6.
Создаются только интерфейс, его адреса и peer; маршруты, NAT, forwarding и firewall
настраивает администратор. Для AmneziaWG на OpenWrt требуются `amneziawg-tools`
с `kmod-amneziawg` или `amneziawg-go`; для `awg3` нужна реализация с поддержкой
AWG 3.1. DNS выводится только комментарием и не применяется. Формат — в разделе 6.16 ТЗ.

`--keenetic` печатает блок команд CLI KeeneticOS — подключение роутера
Keenetic клиентом туннеля. Блок повторяет синтаксис running-config KeeneticOS и
вставляется в CLI роутера (SSH/telnet или «Интерфейс командной строки» в веб-интерфейсе)
как есть. KeeneticOS поддерживает обфускацию AmneziaWG (параметры ASC): AWG 1.0 — с
KeeneticOS 4.2, AWG 1.5/2.0 — с 5.1; для awg-туннелей в блок добавляется строка
`wireguard asc …` (CPS-строки I1–I5 — в кавычках, надёжнее импортировать конфиг файлом
через веб-интерфейс). AWG 3.1 не поддерживается. Только IPv4; при несовпадении MTU
туннеля с дефолтом 1420 выводится примечание. Формат — в разделе 6.13 ТЗ.

Пример `--list-client`:

```
ID            PUBLIC KEY  ADDRESS                    STATUS  LAST HANDSHAKE  RX       TX
phone-sergei  aB3d…Xy9=   10.8.0.2/32,fd00:8::2/128  active  1m ago          12.4MiB  1.1GiB
laptop-old    Qw7e…Zz1=   10.8.0.3/32                locked  -               -        -
```

### Мимикрия (пакеты I1–I5)

Начиная с версии 1.5 AmneziaWG может перед каждым рукопожатием отправлять до пяти
пакетов-сигнатур `I1`–`I5`: пакетов, похожих на начало другого протокола (DNS, STUN,
NTP, SSDP, DTLS). krot генерирует такие цепочки сам — флаг `--mimic <profile>`:

```sh
# профиль по умолчанию для всех клиентов интерфейса
krot --create --type awg --ip 10.8.0.1/24 --port 51820 --endpoint vpn.example.com --mimic dns
# переопределение для одного клиента
krot --add-client --interface awg0 --id phone --allowed-ips 0.0.0.0/0 --mimic stun
```

Профили: `dns` (три запроса A/AAAA/HTTPS), `stun` (Binding Request), `ntp`, `ssdp`
(M-SEARCH), `dtls` (ClientHello). Цепочка генерируется при `--add-client` (своя у каждого
клиента) и пишется только в клиентский конфиг: I-пакеты отправляет инициатор рукопожатия,
серверу они не нужны. Клиенту требуется AmneziaWG 1.5+ — см. раздел 6.12 ТЗ.

Помимо встроенных профилей krot принимает готовую CPS-строку через `--i1` при `--create` —
например, для QUIC: встроенные профили QUIC не генерируются, один QUIC Initial — это
2400–2500 символов, при лимите 2048 (из-за
[amneziawg-tools#69](https://github.com/amnezia-vpn/amneziawg-tools/issues/69)) в `I1` он
не помещается. Готовую строку можно получить сторонними генераторами (оба под лицензией
MIT, krot с ними не связан):

- [payloadGen](https://github.com/Sketchystan1/payloadGen) — веб-страница: откройте `index.html`
  в браузере, выберите протокол и возьмите первую строку (I1);
- `cpsgen.py` из [awg-multi-script](https://github.com/pumbaX/awg-multi-script)
  (`src/py/cpsgen.py`) — консольная версия payloadGen на Python 3, root не нужен. Профили:
  `dns`, `ntp`, `rtp`, `stun`, `sip`, `ssdp`, `webrtc`, `quic`, `curl_quic`; второй аргумент — домен.

```sh
# скачать генератор и просмотреть его код перед запуском
git clone --depth 1 https://github.com/pumbaX/awg-multi-script
less awg-multi-script/src/py/cpsgen.py

# сгенерировать только I1 и проверить длину (не больше 2048 символов)
I1=$(python3 awg-multi-script/src/py/cpsgen.py dns example.com --only-i1)
echo ${#I1}

sudo krot --create --type awg2 --ip 10.8.0.1/24 --port 51820 --endpoint vpn.example.com --i1 "$I1"
```

Что учесть:

- `I1` задаётся только при `--create`, пишется в конфиг сервера и копируется во все клиентские
  конфиги. `I2`–`I5` krot не принимает.
- Длина — не больше 2048 символов (см. [Ограничения](#ограничения)), иначе код `3`. Пакеты профилей
  `quic` и `curl_quic` занимают около 2400 символов и не проходят. Подходят короткие профили:
  `rtp` (~30 символов), `dns` и `ntp` (~100), `stun` (~250–350), `ssdp` (~400), `sip` (~1200).
- `--type awg` с `--i1` — это AmneziaWG 1.5 со своими минимальными версиями (см.
  [Версии AmneziaWG](#версии-amneziawg)). Теги `<rc N>`/`<rd N>` (их выдаёт профиль `sip`)
  amneziawg-go понимает с версии 0.2.15, поэтому для 1.5 лучше профили без них.
- Клиент должен поддерживать AmneziaWG 1.5 или новее.
- С длинным `I1` конфиг может не поместиться в QR: тогда `--qr` завершится кодом `3` до
  добавления клиента и ничего не выведет. Сократите `I1` или повторите команду без `--qr`,
  чтобы передать конфиг файлом или ключом `--amnezia-key`.

### История и восстановление

krot хранит историю конфига каждого интерфейса и журнал своих операций в
`/var/lib/krot` (режим `0700`, файлы истории — `0600`). После каждого успешного
изменения конфиг сохраняется пронумерованной ревизией. Журнал фиксирует, что каждая
операция изменила в конфиге и в работающем интерфейсе, включая проверки и компенсацию
после ошибок. Изменения в обход krot, например ручная правка конфига или `wg set` и
`awg set` на работающем интерфейсе, записываются отдельно как `external` при следующем
запуске krot для этого интерфейса.

```sh
sudo krot --history --interface awg0                  # ревизии и журнал
sudo krot --history --interface awg0 --id phone-sergei --json
sudo krot --restore --interface awg0 --revision 12    # с подтверждением
sudo krot --restore --interface awg0 --at "2026-12-01 10:00" --yes
sudo krot --prune-history --interface awg0 --keep 100
sudo krot --prune-history --interface awg0 --before 2026-06-01 --yes
```

- `--restore` записывает выбранную ревизию и приводит к ней peers работающего интерфейса
  только точечными командами `wg set` и `awg set`, поэтому сессии остальных клиентов
  сохраняются. Восстановление текущей ревизии заново синхронизирует работающий
  интерфейс с конфигом. Восстановление создаёт новую ревизию, поэтому его можно отменить.
- Если настройки `[Interface]` в ревизии отличаются, а интерфейс поднят, восстановление
  завершается кодом `5`: их применение требует перезапуска, который затронет всех
  клиентов, поэтому сначала выполните `--down`.
- `--at` выбирает ревизию, действовавшую в указанный момент. Принимаются `YYYY-MM-DD` и
  `YYYY-MM-DDTHH:MM[:SS]` с необязательным `Z` или `±HH:MM`; время без смещения считается
  временем UTC. Внешние изменения датируются моментом, когда krot их обнаружил.
- История сохраняется после `--delete`: `--restore` воссоздаёт конфиг, а интерфейс
  остаётся остановленным до `krot --up`.
- Если `wg set` или `awg set` завершается ошибкой или по таймауту, krot проверяет
  работающий интерфейс. Фактически применённое изменение сохраняется с предупреждением,
  частичное компенсируется только для затронутых peers, а конфиг откатывается.
  Результаты в журнале: `ok`, `failed`, `compensated`, `inconsistent`, `unknown`,
  `interrupted`.
- Автоматической очистки нет: `--prune-history` удаляет старые ревизии по `--keep N` или
  `--before TIME`, а последняя ревизия сохраняется всегда.
- Файлы истории содержат приватный ключ сервера и PSK клиентов. Приватные ключи клиентов
  не хранятся нигде.

### JSON

`--list --json` — массив объектов `interface`, `type`, `version`, `addresses[]`, `port`,
`status`, `clients_total`, `clients_locked`. `--list-client --json` — массив объектов `id`,
`public_key`, `addresses[]`, `status`, `latest_handshake` (unix time или `null`), `rx_bytes`,
`tx_bytes`, `endpoint` (или `null`), `created` (или `null` у peer'ов, не управляемых krot). Пустой результат — `[]`.

`--history --json` — массив записей журнала; поля перечислены в разделе 5.6 ТЗ.

`--udp-listener --json` после успешного открытия всех сокетов выводит одну стартовую строку:
`{"port_start":51820,"port_end":51822,"status":"listening"}`. Для одного порта
`port_start` и `port_end` совпадают.

## Коды выхода

| Код | Значение |
|---|---|
| 0 | успех |
| 1 | внутренняя или неожиданная ошибка (в т.ч. не удалось применить изменение к работающему интерфейсу — конфиг откатан) |
| 2 | ошибка использования CLI (флаги; удаление с клиентами, восстановление или очистка истории без `--yes`, когда stdin не терминал) |
| 3 | ошибка валидации значений (в т.ч. нет endpoint, «config too large for QR») |
| 4 | объект не найден (интерфейс, клиент, ревизия, история) |
| 5 | конфликт: уже существует, адрес или порт занят, нет свободных адресов, для восстановления нужен `--down` |
| 6 | окружение: нет root, нет утилит, неподходящая версия AmneziaWG |
| 7 | не удалось получить блокировку `/run/lock/krot.lock` за 10 секунд |
| 10 | операция отменена пользователем |

Вывод — в stdout, ошибки и предупреждения — в stderr с префиксом `krot:`.

## Где и как хранятся данные

| Тип | Конфиг | systemd unit | Утилита |
|---|---|---|---|
| `wg` | `/etc/wireguard/<if>.conf` | `wg-quick@<if>` | `wg` |
| `awg`, `awg2`, `awg3` | `/etc/amnezia/amneziawg/<if>.conf` | `awg-quick@<if>` | `awg` |

Метаданные — комментарии, которые `wg-quick`/`awg-quick` игнорируют:

```ini
# krot:type=awg2
# krot:endpoint=vpn.example.com
# krot:dns=1.1.1.1,9.9.9.9
[Interface]
PrivateKey = ...
Address = 10.8.0.1/24, fd00:8::1/64
ListenPort = 51820
MTU = 1376
Jc = 6
...
# PreUp =
# PostUp =
# PreDown =
# PostDown =

# krot:id=phone-sergei
# krot:created=2026-10-17T01:30:00Z
[Peer]
PublicKey = ...
AllowedIPs = 10.8.0.2/32, fd00:8::2/128

# krot:id=laptop-old
# krot:created=2026-10-01T10:00:00Z
# krot:locked=2026-10-16T12:00:00Z
#~ [Peer]
#~ PublicKey = ...
#~ AllowedIPs = 10.8.0.3/32
```

- Заблокированный клиент — блок `[Peer]`, закомментированный префиксом `#~ `.
- Закомментированные хуки `PreUp`/`PostUp`/`PreDown`/`PostDown` можно раскомментировать и заполнить
  (например, правилами NAT) — krot их не трогает.
- Конфиги без метаданных krot (созданные вручную) поддерживаются: `--list` их показывает,
  `--list-client` выводит их peer'ов с id `-` (к таким peer'ам операции по `--id` не применимы),
  а при любой записи все исходные строки, комментарии и порядок сохраняются байт-в-байт.
- Конфиги интерфейсов могут быть символическими ссылками на обычные файлы, как в
  `wg-quick`/`awg-quick`. Имя ссылки становится именем интерфейса. Изменения записываются
  в целевой файл без замены ссылки, а `--delete` удаляет только ссылку. Битые ссылки
  пропускаются с предупреждением.
- Запись атомарная (временный файл → `fsync` → `rename` → `fsync` каталога), права `0600`.
- Все изменяющие действия берут эксклюзивный `flock` на `/run/lock/krot.lock` — параллельные
  запуски (например, Salt и человек) не теряют изменений.
- История конфигов и журнал операций хранятся в `/var/lib/krot`; см. раздел
  «История и восстановление».

## Ограничения

- NAT, forwarding, firewall, sysctl — вне рамок krot (используйте хуки `PostUp`/`PostDown`).
- Установка WireGuard/AmneziaWG, миграция туннеля между типами не поддерживаются.
  Генерация сигнатур мимикрии — встроенными профилями (`--mimic`); профили QUIC и кастомные
  сигнатуры — через `--i1` и сторонние генераторы, см. [Мимикрия](#мимикрия-пакеты-i1i5).
- `--i1` — не длиннее 2048 символов: из-за бага
  [amneziawg-tools#69](https://github.com/amnezia-vpn/amneziawg-tools/issues/69) при длинных
  `I1`–`I5` (примерно от 3600 символов) `awg show` зависает, а `awg set`/`setconf` падает.
- Приватные ключи клиентов не хранятся, повторная выдача клиентского конфига невозможна.

## Разработка

Нужны Go из `go.mod` (сейчас 1.27.5), Docker для интеграционных и пакетных тестов,
а также GnuPG (`gpg`) для подготовки публичного keyring APT при сборке пакетов.

```sh
make check        # все локальные проверки: форматирование, тесты, модули, безопасность и workflow
make fuzz-smoke   # ограниченный по времени fuzzing всех targets
make build        # статический bin/krot (CGO_ENABLED=0), версия из git describe
make build-arm64
make integration  # интеграционные тесты в privileged docker-контейнере с systemd
make changelog      # пересоздать changelog из release notes
make repro-check    # проверить побайтовую воспроизводимость сборки
make docs-check    # проверить переводы README, приложения, справки и man
make docs-hashes   # обновить baseline только после синхронизации и вычитки переводов
make package-preflight # lint/lifecycle/smoke пакетов и проверки подписанных репозиториев
make repository-preflight # изолированный bootstrap, подписанные APT/DNF upgrade и tamper-тесты
make analysis      # report-only анализ сложности, дублей и покрытия
make mutation-diff # report-only mutation testing изменений относительно origin/main
make mutation-all  # полный report-only mutation-аудит
```

Правила работы в репозитории — [`AGENTS.md`](AGENTS.md): ТЗ первично, сначала тесты, коммит на
каждую задачу.

- **Unit-тесты** не требуют root и не трогают систему: каталоги подменяются временными,
  внешние команды (`wg`, `awg`, `systemctl`, `ip`, …) — фейковым исполнителем с записью вызовов.
  Отдельные тесты проверяют, что клиентские операции вызывают только `wg|awg show` и
  `wg|awg set <if> peer …`.
- **Golden-файлы** лежат в `testdata/` пакетов. Сгенерированные выводы (`internal/app`,
  `internal/qr`) обновляются только осознанно — `go test ./internal/app ./internal/qr -update`,
  с объяснением изменений в коммите; остальные golden-файлы написаны вручную по ТЗ.
- **Интеграционные тесты** (`test/integration`, build tag `integration`) требуют root и systemd и
  работают только в отдельных network namespace: unit'ы тестовых интерфейсов помещаются в netns
  через drop-in `NetworkNamespacePath`. Проверяются полный цикл для всех типов, незаметность
  клиентских операций (непрерывный ping без потерь, неизменный ifindex и handshake), IPv6,
  конфиги, созданные вручную, и параллельные запуски. Локально — `scripts/integration-docker.sh`, в CI — под `sudo`.
- `scripts/collect-versions.sh` пересобирает реальные выводы версий AmneziaWG для golden-тестов.
- **CI** (`.github/workflows/ci.yml`): локальные проверки качества, unit-тесты с shuffle,
  `-race` и покрытием (минимум 90%), bounded fuzzing, интеграционные тесты,
  package preflight и сборки `amd64`/`arm64`.
  **Релиз** (`release.yml`, тег `v*`): бинари, пакеты `.deb`/`.rpm` (nfpm, `packaging/nfpm.yaml`),
  smoke-тесты пакетов на всех ОС (`scripts/smoke.sh`), GitHub Release с `SHA256SUMS`.

- **Репозитории** (`repositories.yml`): проверка SHA-256 и attestations релизов,
  публикация подписанных APT/DNF-репозиториев на GitHub Pages и HTTPS-проверки
  upgrade/package bootstrap на Ubuntu/AlmaLinux для `amd64`/`arm64`.

## Лицензия

[Apache License 2.0](LICENSE). Copyright 2026 Sergey Ovchinnikov.
