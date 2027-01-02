# HelioDash

[English](README.md) | Українська

[![ci](https://github.com/gorbyo/heliodash/actions/workflows/ci.yml/badge.svg)](https://github.com/gorbyo/heliodash/actions/workflows/ci.yml)
[![release](https://github.com/gorbyo/heliodash/actions/workflows/release.yml/badge.svg)](https://github.com/gorbyo/heliodash/actions/workflows/release.yml)

**Моніторинг і керування сонячною станцією на власному обладнанні.** Один бінарний файл на Go читає інвертори, BMS батарей і лічильники через Modbus та Bluetooth, об'єднує їх в одне подання станції, зберігає історію в SQLite, показує вебпанель і передає все в Home Assistant через MQTT. Без хмари й без облікового запису.

Простими словами про HelioDash розказано на [сайті](https://heliodash.org).

![Вебпанель: потоки енергії, підсумки за сьогодні та групи батарей](docs/screenshots/web-panel-live-uk.png)

Більше знімків екрана — у [docs/PANEL.uk.md](docs/PANEL.uk.md#знімки-екрана).

## Як це працює

```mermaid
flowchart LR
  I[Інвертори] --> H
  B[BMS батарей] --> H
  M[Лічильники] --> H
  H[HelioDash<br/>опитування, подання станції, автоматизація]
  H <--> P[Вебпанель, HTTP API]
  H <--> Q[MQTT, Home Assistant]
  H --> S[(Історія SQLite)]
  H --> N[Telegram, ntfy, Gotify, webhook]
```

Кожен пристрій описано YAML-профілем, який зіставляє його регістри з
метриками, спільними для всіх виробників. Ядро працює лише з цими метриками,
тож новому пристрою Modbus потрібен профіль, а не код. Подробиці — у
[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).

## Можливості

**Підключення**
- Modbus RTU через послідовний порт, RTU over TCP, Modbus TCP
- WiFi-логери Solarman V5 (LSW-3 та подібні) і нові логери Deye через Modbus TCP
- Bluetooth через власний адаптер хоста (BlueZ) або проксі ESPHome

**Станція**
- кілька інверторів, батарей і лічильників в [одному поданні станції](docs/DEVICES.md#the-system-view)
- час роботи від батареї за поточного навантаження та лічильник ампер-годин для батареї без зв'язку з BMS
- похвилинна історія за 30 днів і погодинна назавжди; енергія за добу, вартість енергії з мережі за тарифом

**Відключення й автоматизація**
- планові відключення з YASNO, outage-data-ua або будь-якого календаря iCalendar і погодні попередження Meteoalarm та NWS (США)
- заряд від мережі на інверторах SRNE: вручну, у нічній зоні тарифу або перед відключенням, з поверненням попередніх налаштувань
- [сповіщення](docs/NOTIFICATIONS.md) про відключення, низький заряд, несправності пристроїв і пристрої, що замовкли

**Обслуговування**
- [власні профілі](docs/PANEL.uk.md#власні-профілі-пристроїв), які додають і перевіряють у панелі, та перевірка зв'язку перед збереженням
- [резервна копія та відновлення](docs/PANEL.uk.md#резервна-копія-та-відновлення) всієї інсталяції одним файлом
- [журнал змін](docs/HISTORY.md#audit-log) з кожним записом у пристрої та зміною налаштувань і діагностичний файл для звернень

**Інтеграція**
- Home Assistant через MQTT Discovery, із датчиками та змінюваними налаштуваннями, або як [add-on](docs/HOME_ASSISTANT.md#add-on) з панеллю в бічному меню
- [HTTP API](docs/API.md) з JSON
- MQTT необов'язковий: без брокера панель, історія та автоматизація працюють так само

## Підтримуване обладнання

| Пристрій | Профіль | Перевірено на залізі |
|---|---|---|
| Однофазні інвертори SRNE ASF і ASP (48 В) | `srne/asp` | так, два ASP48100S200-H |
| Трифазні інвертори SRNE ASP SH3, які також продаються як SPI-8K/10K/12K-H3P | `srne/asp_sh3` | так, SPI-12K-H3P; доповнення, зроблені на однофазних, — ні |
| Однофазні гібридні інвертори SRNE HESP (3,6–12 кВт), лише читання | `srne/hesp` | ні, спробуйте й напишіть нам |
| Гібридні трифазні інвертори SRNE HESP SH3 | `srne/hesp_sh3` | ні |
| RFN BMS у пакетах LiFePO4 GSL Energy | `rfn/bms`, `rfn/bms_battery` або `rfn/bms_pack` для кожної батареї групи | так |
| Seplos BMS V3 (Seplos POLO L), один пакет | `seplos/bms_v3` | так, два пакети POLO L через Bluetooth |
| Seplos BMS V3, з'єднані пакети через RS485, прослуховування | `seplos/bms_v3_listen` | так, два пакети POLO L |
| Seplos BMS V3, паралельна група через Bluetooth | `seplos/bms_v3_system` | так, два пакети POLO L |
| Однофазні гібридні інвертори Deye SUN-SG LP1, лише читання | `deye/sg_lp1` | основні значення збігаються на SUN-8K-SG05LP1-EU-AM2-P без мережі; значення мережі не перевірено |
| Трифазні низьковольтні гібридні інвертори Deye SUN-SG LP3, лише читання | `deye/sg_lp3` | ні, спробуйте й напишіть нам |
| Однофазні автономні інвертори SANDISOLAR SD-4862W через RS485, лише читання | `sandisolar/offgrid` | ні, спробуйте й напишіть нам |
| Автономні інвертори Voltronic Axpert KS, MKS до MKS IV, V, VM III і IV, MS, MSX, KING, MAX і MAX II, PIP-GK і PIP-MK через USB або RS232 (протокол PI30), лише читання | `voltronic/pi30`, `voltronic/pi30_king`, `voltronic/pi30_max`, `voltronic/pi30_vm` | ні, спробуйте й напишіть нам |
| JBD (Jiabaida) smart BMS через RS485, UART або Bluetooth, лише читання, крім серії UP | `jbd/bms`, `jbd/bms_16s` | ні, спробуйте й напишіть нам |
| JK (Jikong) BMS серії JK-PB через RS485, 16 комірок, лише читання | `jk/pb`, для з'єднаних `jk/pb_listen` | читає JK-PB2A20P |
| PACE BMS через RS485 з протоколом PACE_MODBUS, 16 комірок, лише читання | `pace/bms` | ні, спробуйте й напишіть нам |
| PACE BMS через RS232 або RS485 з протоколом ASCII 2.5, лише читання | `pace/ascii`, `pace/ascii_16s` | ні, спробуйте й напишіть нам |
| Лічильник Eastron SDM120-Modbus | `eastron/sdm120` | ні |

ASP48100S200-H підключається звичайним кабелем USB A–B, без адаптера RS485;
див. [docs/inverters/srne/ASP.md](docs/inverters/srne/ASP.md#connections).
Для будь-якого іншого пристрою Modbus можна написати профіль:
[docs/PROFILES.md](docs/PROFILES.md).

HelioDash працює на Linux `amd64` і `arm64`, навіть на обладнанні нижнього
сегмента, як-от Orange Pi Zero 2W, а також на 64-розрядній Windows 10 і новішій.

## Встановлення

### Docker або Podman

```bash
docker run -d --name heliodash --restart unless-stopped \
  -p 8080:8080 -e TZ=Europe/Kyiv -v heliodash-data:/data \
  --device /dev/ttyUSB0:/dev/ttyUSB0 \
  docker.io/gorbyo/heliodash:latest
```

Якщо пристрої доступні через мережу, `--device` не потрібен. Файли для Podman
Quadlet описано в [docs/DOCKER.md](docs/DOCKER.md#podman-quadlet).

### Docker Compose

Збережіть це як `docker-compose.yml` у порожній теці:

```yaml
services:
  heliodash:
    image: docker.io/gorbyo/heliodash:latest
    container_name: heliodash
    restart: unless-stopped
    ports:
      - "8080:8080"
    environment:
      TZ: Europe/Kyiv
    volumes:
      - ./data:/data:Z
    devices:                          # не потрібно для пристроїв у мережі
      - /dev/ttyUSB0:/dev/ttyUSB0
```

Запустіть у цій теці; так само потім і оновлюйте:

```bash
mkdir -p data
docker compose pull
docker compose up -d
```

Налаштування й історія зберігаються в `data`. Ще немає брокера MQTT чи Home
Assistant? У [`deploy/docker`](deploy/docker) є готовий набір з обома, див.
[docs/DOCKER.md](docs/DOCKER.md#all-in-one-stack).

### Add-on для Home Assistant

На Home Assistant OS або Supervised
[додайте репозиторій](https://my.home-assistant.io/redirect/supervisor_add_addon_repository/?repository_url=https%3A%2F%2Fgithub.com%2Fgorbyo%2Fheliodash-ha-addon)
`https://github.com/gorbyo/heliodash-ha-addon` і встановіть add-on; див.
[docs/HOME_ASSISTANT.md](docs/HOME_ASSISTANT.md#add-on).

### Бінарний файл із systemd

Візьміть архів із
[Releases](https://github.com/gorbyo/heliodash/releases) і встановіть його за
[docs/DEPLOYMENT.md](docs/DEPLOYMENT.md).

### Windows

Візьміть `HelioDash-Setup-<версія>.exe` у
[Releases](https://github.com/gorbyo/heliodash/releases); він є там від версії
0.20, разом із її бетами (Pre-release). HelioDash працює як служба,
від увімкнення комп'ютера, а налаштування й історія зберігаються окремо від
програми; див.
[docs/DEPLOYMENT.md](docs/DEPLOYMENT.md#windows).

### Перший запуск

Відкрийте `http://<host>:8080` і одразу встановіть пароль панелі: його
задає перший відвідувач. Якщо у вас add-on, відкрийте панель із бічного меню
Home Assistant.

## Конфігурація

Усе налаштовується в панелі, і те саме записано в одному файлі YAML:

```yaml
mode: information        # лише читає; full дозволяє й запис

buses:
  - id: main
    port: /dev/ttyUSB0   # або tcp://host:port
    network_protocol: rtu

devices:
  - id: inverter
    name: SRNE inverter
    bus: main
    slave_id: 1
    profile: srne/asp

mqtt:
  broker: tcp://192.168.1.10:1883   # порожнє значення: робота без MQTT
```

Усі секції є в [configs/config.example.yaml](configs/config.example.yaml), а
пояснення до них — у [docs/DEVICES.md](docs/DEVICES.md).

## Безпека й доступ

- Нова інсталяція стартує в **інформаційному режимі** й нічого не записує в
  пристрої. Для керування потрібен повний режим, який вмикають у
  Налаштуваннях.
- Кожен запис перевіряється на допустимі межі й правила, а потім значення
  читається назад для підтвердження.
- Панель має пароль власника та, за бажанням,
  [пароль гостя](docs/PANEL.uk.md#гостьовий-доступ) лише для перегляду.
- Панель працює через звичайний HTTP: у недовіреній мережі ставте її за HTTPS.

Хибні налаштування інвертора можуть пошкодити батарею чи інвертор або
позбавити гарантії.

## Документація

Починаєте з HelioDash? [Посібник користувача](https://heliodash.org/docs/uk/)
проведе від встановлення до перших показників і підкаже, що робити, коли щось
не працює.

Нижче технічний довідник. Усі його сторінки, крім PANEL, англійською.

| Сторінка | Про що |
|---|---|
| [DEVICES](docs/DEVICES.md) | Шини, пристрої, подання станції, відключення, тариф, заряд |
| [PROFILES](docs/PROFILES.md) | Як написати YAML-профіль пристрою |
| [PANEL](docs/PANEL.uk.md) | Пароль, режими, гостьовий доступ, телефон, мови |
| [HOME_ASSISTANT](docs/HOME_ASSISTANT.md) | Сутності MQTT і add-on |
| [NOTIFICATIONS](docs/NOTIFICATIONS.md) | Telegram, ntfy, Gotify, webhook |
| [HISTORY](docs/HISTORY.md) · [METRICS](docs/METRICS.md) | Що зберігається, і спільні метрики |
| [DOCKER](docs/DOCKER.md) · [DEPLOYMENT](docs/DEPLOYMENT.md) | Встановлення й оновлення, зокрема із SolarGo |
| [API](docs/API.md) · [ARCHITECTURE](docs/ARCHITECTURE.md) | Запити HTTP і будова HelioDash |

## Розробка

```bash
go run ./cmd/heliodash --config ./configs/config.example.yaml
go test ./...
```

Панель у `web/dist` — це звичайні HTML, CSS і JavaScript без етапу збирання.
Розробка йде в гілці `dev`, а `main` містить випущений код.

- [CONTRIBUTING.md](CONTRIBUTING.md): як запропонувати зміну, і [правила поведінки](CODE_OF_CONDUCT.md)
- [ROADMAP.md](ROADMAP.md) і [CHANGELOG.md](CHANGELOG.md): що заплановано і що змінилося
- [SECURITY.md](SECURITY.md): як приватно повідомити про вразливість
- [docs/RELEASE_CHECKLIST.md](docs/RELEASE_CHECKLIST.md): як випускається реліз

## Подяки

HelioDash, який до v0.5 називався SolarGo, походить від [`SPDG/srne-inverter-to-mqtt`](https://github.com/SPDG/srne-inverter-to-mqtt) Томаша Скрента (Tomasz Skręt), що поширюється за ліцензією Apache License 2.0. Той проєкт заклав карту регістрів SRNE, міст MQTT і вебпанель, на яких побудовано HelioDash. Атрибуцію записано у файлі [`NOTICE`](NOTICE).

Дякуємо учасникам спільноти та проєктам із відкритим кодом, які допомогли закласти основу протоколу та регістрів, використану в цій реалізації:

- Обговорення в спільноті Home Assistant: <https://community.home-assistant.io/t/integrating-srne-mppt-inverter-with-ha/490475/103?page=4>
- `cole8888/SRNE-Solar-Charge-Controller-Monitor`: <https://github.com/cole8888/SRNE-Solar-Charge-Controller-Monitor>
- `SeByDocKy/myESPhome`: <https://github.com/SeByDocKy/myESPhome>
- документ `SRNE_MODBUS Protocol V3.9`, на який посилається репозиторій ESPHome

## Ліцензія

`AGPL-3.0-only`, див. [`LICENSE`](LICENSE), а також умови збереження
атрибуції та торговельної марки за розділом 7 у [`NOTICE`](NOTICE) і
[`TRADEMARK.md`](TRADEMARK.md). Комерційне використання теж безкоштовне, на
тих самих умовах.

Частини, успадковані від `SPDG/srne-inverter-to-mqtt`, зберігають атрибуцію
Apache-2.0 у [`NOTICE`](NOTICE) та [`LICENSES/Apache-2.0.txt`](LICENSES/Apache-2.0.txt).
Релізи до 0.13.3 включно залишаються під Apache-2.0.
