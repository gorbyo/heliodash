# HelioDash

[English](README.md) | Українська

[![ci](https://github.com/gorbyo/heliodash/actions/workflows/ci.yml/badge.svg)](https://github.com/gorbyo/heliodash/actions/workflows/ci.yml)
[![release](https://github.com/gorbyo/heliodash/actions/workflows/release.yml/badge.svg)](https://github.com/gorbyo/heliodash/actions/workflows/release.yml)

Сервіс із відкритим кодом для моніторингу та керування сонячною станцією, створений насамперед для Linux і зібраний в один бінарний файл Go. Він опитує інвертори, батареї (BMS) і лічильники через Modbus RTU, Modbus TCP або Bluetooth (власний адаптер хоста чи проксі ESPHome), об'єднує їх в одне подання всієї системи й публікує поточну телеметрію та змінювані налаштування в Home Assistant через MQTT.

Для інверторів SRNE є окремий драйвер; батареї, лічильники та інші пристрої Modbus описуються YAML-профілями (див. [Підтримуване обладнання](#підтримуване-обладнання)). Мета — модульна платформа, не прив'язана до конкретного обладнання, з підтримкою інших сімейств інверторів і BMS.

HelioDash виріс із [`SPDG/srne-inverter-to-mqtt`](https://github.com/SPDG/srne-inverter-to-mqtt) і тепер розвивається як окремий проєкт; див. [Подяки](#подяки). До v0.5 він називався SolarGo: установка оновлюється без змін, див. [Upgrading from SolarGo](docs/DEPLOYMENT.md#upgrading-from-solargo).

## Основне

- один бінарний файл Go із вбудованою вебпанеллю,
- конфігурація в YAML без зовнішньої бази даних; історія — у вбудованому файлі SQLite,
- транспорти Modbus RTU, прозорий RTU-over-TCP, шлюз Modbus TCP і WiFi-логер Solarman V5, а також Bluetooth через власний адаптер хоста (BlueZ) чи проксі ESPHome для BMS без дротової шини,
- кілька пристроїв на одній або кількох шинах, об'єднані в одне подання системи; батарея системи береться з інверторів або з BMS,
- профілі SRNE з урахуванням моделі: однофазні ASF і ASP, трифазні ASP SH3 (SPI H3P) та HESP SH3,
- інші пристрої Modbus описуються YAML-профілями без коду: holding- та input-регістри, 16/32-бітні цілі, float32, рядки, бітові поля,
- Home Assistant MQTT Discovery для телеметрії та змінюваних налаштувань і готовий дашборд Home Assistant, який генерує панель; MQTT необов'язковий: без брокера HelioDash так само опитує пристрої, веде історію й показує панель,
- керований заряд від мережі на інверторах SRNE із цільовим SOC, обмеженням струму, тайм-аутом, відкатом і ручним скасуванням; за бажанням — сам, у нічній зоні тарифу і перед плановим відключенням,
- планові відключення (черги YASNO та outage-data-ua або будь-який календар iCal) і погодні попередження (Meteoalarm, NWS у США), з оцінкою, чи вистачить батареї на найближче відключення,
- тариф із вартістю енергії з мережі за день і місяць, час роботи від батареї за поточного навантаження та лічильник ампер-годин для батареї без зв'язку з BMS,
- вбудована панель керування з поточними даними, графіками історії (потужність, батарея, енергія за добу), пошуком у даних Modbus із позначенням обчислених значень, безпечним записом, налаштуванням годинника інвертора та пошуком послідовних портів,
- пароль для входу в панель і панель англійською та українською мовами,
- архіви релізів для Linux `amd64` і `arm64`, образ контейнера на Docker Hub (`gorbyo/heliodash`) і GHCR з налаштуваннями Docker Compose і Podman Quadlet, та юніт `systemd`.

## Знімки екрана

### Поточні дані: уся система

Потоки потужності, енергія за сьогодні, групи батарей і підсумки системи.

![Поточні дані, система](docs/screenshots/web-panel-live-uk.png)

### Поточні дані: один пристрій

Графіки за останні 24 години та всі точки, які читає драйвер, згруповані за розділами.

![Поточні дані, пристрій](docs/screenshots/web-panel-device-uk.png)

### Історія

![Графіки історії](docs/screenshots/web-panel-history-uk.png)

### Керування

Годинник інвертора та налаштування для запису.

![Керування](docs/screenshots/web-panel-controls-uk.png)

### Мобільна версія

<img src="docs/screenshots/web-panel-mobile-uk.png" alt="Вебпанель на мобільному" width="390">

## Підтримуване обладнання

| Пристрій | Профіль | Перевірено на залізі |
|---|---|---|
| Однофазні інвертори SRNE ASF і ASP (48 В) | `srne/asp` | так, два ASP48100S200-H |
| Трифазні інвертори SRNE ASP SH3, які також продаються як SPI-8K/10K/12K-H3P | `srne/asp_sh3` | так, SPI-12K-H3P; доповнення, зроблені на однофазних, — ні |
| Гібридні трифазні інвертори SRNE HESP SH3 | `srne/hesp_sh3` | ні |
| RFN BMS у пакетах LiFePO4 GSL Energy | `rfn/bms` | так |
| Seplos BMS V3 (Seplos POLO L), один пакет | `seplos/bms_v3` | ні |
| Seplos BMS V3, паралельна група через Bluetooth | `seplos/bms_v3_system` | так, два пакети POLO L |
| Лічильник Eastron SDM120-Modbus | `eastron/sdm120` | ні |

Інвертор SRNE ASP48100S200-H має порт USB типу B із вбудованим перетворювачем
USB-послідовний порт: досить кабелю USB A–B до комп'ютера, адаптер RS485 не
потрібен ([`docs/inverters/srne/ASP.md`](docs/inverters/srne/ASP.md#connections)).
HelioDash працює й на невеликому одноплатному комп'ютері, перевірено на Orange
Pi Zero 2W ([`docs/DEPLOYMENT.md`](docs/DEPLOYMENT.md#linux-host)).

Будь-який інший пристрій Modbus можна додати власним YAML-профілем, без коду
([`docs/PROFILES.md`](docs/PROFILES.md)).

## Що він робить

Сервіс може працювати поруч з інвертором через локальний послідовний USB-порт або підключатися до шлюзу serial-to-Ethernet. Так не потрібно прокидати USB через IP у Home Assistant.

Що вміє зараз:

- опитує набори регістрів SRNE відповідно до профілю, зокрема пофазну телеметрію та два входи PV на підтримуваних трифазних моделях,
- опитує кілька пристроїв, наприклад інвертори, батареї та лічильники, на одній або кількох шинах і об'єднує їх в одне подання системи ([`docs/DEVICES.md`](docs/DEVICES.md)); [`docs/METRICS.md`](docs/METRICS.md) перелічує метрики системи й те, як їх об'єднано,
- дає змінювати налаштування інвертора через вебпанель,
- публікує телеметрію в топіки стану MQTT,
- публікує Home Assistant Discovery як для датчиків лише для читання, так і для змінюваних елементів `select` / `number` / `text` і дій `button`,
- усе тримає в одному бінарному файлі для розгортання та одному YAML-файлі конфігурації, яким керує користувач.

## Швидкий старт

Найпростіше — образ контейнера з Docker Hub:

```bash
docker run -d --name heliodash --restart unless-stopped \
  -p 8080:8080 -e TZ=Europe/Kyiv -v heliodash-data:/data \
  --device /dev/ttyUSB0:/dev/ttyUSB0 \
  gorbyo/heliodash:latest
```

Для шлюзу RS485-Ethernet чи логера Solarman `--device` не потрібен. Далі
відкрийте `http://<host>:8080`. У [`docs/DOCKER.md`](docs/DOCKER.md) описано
й запуск разом із брокером Mosquitto та Home Assistant через Docker Compose
або Podman Quadlet. Без контейнерів завантажте архів для своєї машини з
[Releases](https://github.com/gorbyo/heliodash/releases) і встановіть його з
юнітом `systemd`, як описано в [`docs/DEPLOYMENT.md`](docs/DEPLOYMENT.md).

Запуск із вихідного коду з прикладом конфігурації:

```bash
go run ./cmd/heliodash --config ./configs/config.example.yaml
```

Якщо файлу конфігурації немає, сервіс створює типовий YAML-файл.

Типово вбудована вебпанель слухає на `http://127.0.0.1:8080`.

Панель питає пароль. Його встановлює перший відвідувач, тож відкрийте панель
одразу після першого запуску; доти HelioDash пише в журнал, що чекає на пароль.
Вхід діє 30 днів у цьому браузері, у шапці є кнопка «Вийти», а в Налаштуваннях
можна змінити пароль, і тоді всі інші браузери вийдуть із панелі. Пароль
зберігається як хеш (PBKDF2-SHA256) в `auth.json` поруч із файлом конфігурації.
Щоб скинути забутий пароль, виконайте `heliodash password -config <config.yaml>`,
введіть новий пароль і перезапустіть HelioDash; у контейнері —
`podman exec -it heliodash heliodash password -config /data/config.yaml`. Панель
працює по звичайному HTTP: у недовіреній мережі ставте її за HTTPS.

Вебпанель працює англійською та українською. Вона обирає мову браузера, а в
заголовку є перемикач; вибір зберігається в браузері. Назви точок, розділи й
текстові значення драйверів перекладаються лише в панелі: MQTT і Home Assistant
отримують англійські назви. Щоб додати мову, скопіюйте
[`web/dist/locales/uk.js`](web/dist/locales/uk.js), ключі якого — англійський
текст, перекладіть значення й додайте мову до
[`web/dist/i18n.js`](web/dist/i18n.js) та до скриптів сторінки.

## Конфігурація

Див. [`configs/config.example.yaml`](configs/config.example.yaml).

У Linux за можливості використовуйте стабільні символьні посилання з `/dev/serial/by-path/` або `/dev/serial/by-id/` замість назв `/dev/ttyUSB*`.

Конфігурація містить перелік шин `buses` (послідовні порти або шлюзи) і
пристроїв `devices` на них; кілька пристроїв можуть ділити одну лінію RS485 з
різними slave ID. Див. [`docs/DEVICES.md`](docs/DEVICES.md).

Перетворювачі serial-over-Ethernet підтримуються: вкажіть у `port` шини TCP-адресу, наприклад `tcp://192.168.6.50:502`. Для прозорих serial-серверів використовуйте `network_protocol: rtu_over_tcp`, а `network_protocol: modbus_tcp` — коли перетворювач налаштований як шлюз Modbus TCP. До WiFi-логерів Solarman (LSW-3 тощо) підключайтеся через `network_protocol: solarman_v5` з портом `tcp://<логер>:8899` і серійним номером логера в `logger_serial` (див. [`docs/DEVICES.md`](docs/DEVICES.md#solarman-wifi-data-loggers)). BMS із Bluetooth, наприклад Seplos BMS V3, можна читати через Bluetooth-проксі ESPHome з `network_protocol: esphome_ble` (див. [`docs/DEVICES.md`](docs/DEVICES.md#bluetooth-through-an-esphome-proxy)) або через власний Bluetooth-адаптер хоста з `network_protocol: bluez_ble` (див. [`docs/DEVICES.md`](docs/DEVICES.md#bluetooth-on-the-hosts-own-adapter)).

Кожен пристрій називає свій YAML-профіль, `виробник/модель`, що описує його
точки й поведінку; див. [`docs/PROFILES.md`](docs/PROFILES.md). Написати
власний профіль допомагають `heliodash profile export` і
`heliodash profile check`. Для інверторів SRNE:

- `srne/asp` — для однофазних автономних інверторів ASF і ASP (48 В), які
  повідомляють свою фазу змінного струму як фазу C,
- `srne/asp_sh3` — для трифазних автономних інверторів ASP SH3, які також
  продаються як SPI-8K/10K/12K-H3P,
- `srne/hesp_sh3` — для гібридних/мережевих трифазних інверторів HESP SH3.

Конфігурацію до v0.7.0, де вказано `driver`, HelioDash відхиляє й називає
профіль, яким її замінити (див.
[`docs/PROFILES.md`](docs/PROFILES.md#upgrading-from-v06)).

[`docs/inverters/srne/ASP.md`](docs/inverters/srne/ASP.md) перелічує моделі
обох профілів ASP і те, що читає кожен із них.

Заряд від мережі працює на всіх профілях SRNE (`srne/asp`, `srne/asp_sh3`,
`srne/hesp_sh3`); поки що його запускали лише на ASP SH3. Власної такої
функції немає в жодній моделі SRNE: HelioDash будує її на заряді від мережі за
розкладом. Типові параметри задаються в секції `storm_charge`.
Активний сеанс тимчасово вмикає заряд від мережі за розкладом,
застосовує вибране обмеження струму з боку батареї та цільовий SOC, а потім
точно відновлює попередній розклад і налаштування — після досягнення цілі,
закінчення часу, зникнення мережі, аварії або ручного скасування. Дані для
відновлення після збою автоматично записуються поруч з основною конфігурацією
у файл `<config>.storm-charge-state.yaml`.

У розділі «Керування» можна прочитати й встановити локальний годинник
інвертора. Панель бере локальні дату й час браузера, а не часовий пояс
сервера, і запис завжди виконується лише явно. Правильний годинник інвертора
потрібен для добових лічильників і вбудованого розкладу заряду.

Утиліта probe використовує ті самі транспорти, наприклад:

```bash
go run ./cmd/modbus-probe --port tcp://192.168.6.50:502 --network-protocol rtu_over_tcp --slave 1 --address 0x0100 --count 1
```

HelioDash зберігає хвилинні середні значення основних метрик 30 днів, а
погодинні — назавжди, у файлі `history.db` поруч із конфігурацією; див.
[`docs/HISTORY.md`](docs/HISTORY.md).

Подробиці розгортання та готовий юніт `systemd` описано в [`docs/DEPLOYMENT.md`](docs/DEPLOYMENT.md).

Щоб запустити HelioDash в контейнері або спробувати його разом із брокером
Mosquitto і Home Assistant, скористайтеся стеком Docker Compose або юнітами
Podman Quadlet, описаними в [`docs/DOCKER.md`](docs/DOCKER.md).

Нотатки щодо роботи з конкретним обладнанням — у
[`docs/inverters/srne/ASP.md`](docs/inverters/srne/ASP.md); посібники, на які
вони спираються, з джерелами та контрольними сумами, перелічено в
[`docs/reference/README.md`](docs/reference/README.md).

## HTTP API

- `GET /healthz`
- `GET /api/v1/auth`
- `POST /api/v1/auth/setup`, `POST /api/v1/auth/login`, `POST /api/v1/auth/logout`
- `POST /api/v1/auth/password`
- `GET /api/v1/status`
- `GET /api/v1/config`
- `PUT /api/v1/config`
- `GET /api/v1/serial/ports`
- `GET /api/v1/profiles`
- `POST /api/v1/registers/{id}/write`
- `GET /api/v1/storm-charge`
- `PUT /api/v1/storm-charge/settings`
- `POST /api/v1/storm-charge/start`
- `POST /api/v1/storm-charge/cancel`
- `GET /api/v1/inverter/clock`
- `POST /api/v1/inverter/clock`
- `GET /api/v1/history`
- `GET /api/v1/history/energy`

`/api/v1/status` повертає стан сервісу, налаштовані пристрої, зведені метрики
системи та телеметрію одного пристрою. Він, а також запис регістрів і
ендпоінти годинника приймають `?device=<id>`, а без нього звертаються до
першого пристрою. Ендпоінти історії описано в
[`docs/HISTORY.md`](docs/HISTORY.md).

Усі ендпоінти, крім `/healthz` і `/api/v1/auth*`, потребують сесійної cookie,
яку ставить вхід, а без неї відповідають 401. Після п'яти неправильних паролів
поспіль адреса чекає хвилину, а після кожного наступного — вдвічі довше, до
15 хвилин.

## Інтеграція з Home Assistant

Змінювані налаштування доступні в Home Assistant як елементи MQTT Discovery:

- регістри-переліки публікуються як `select`,
- числові змінювані регістри публікуються як `number`; їхній крок відповідає меню інвертора там, де він грубший, ніж приймає Modbus, наприклад 5 A для струмів заряду,
- час доби, наприклад слоти заряду за розкладом, публікується як `text` у форматі `HH:MM`,
- команди без стану, наприклад перезапуск контролера, публікуються як `button`,
- значення лише для читання залишаються звичайними сутностями `sensor`.

Так налаштування на кшталт пріоритету джерела живлення виходу чи пріоритету джерела заряду можна змінювати і з вбудованої вебпанелі, і безпосередньо з Home Assistant.

HelioDash слухає топік статусу Home Assistant (`homeassistant/status`, під
префіксом discovery) і, коли Home Assistant з'являється онлайн, заново публікує
discovery та всі стани. Пристрій, видалений у Home Assistant, або щойно
встановлений Home Assistant отримає сутності після перезапуску Home Assistant
чи перезавантаження його інтеграції MQTT, без перезапуску HelioDash.

Коли пристроїв два чи більше, з'являється ще пристрій **HelioDash System** зі
зведеними потужностями, рівнем заряду батареї та енергією всієї станції, готовими
для енергетичного дашборда ([`docs/DEVICES.md`](docs/DEVICES.md#the-heliodash-system-device)).

Заряд від мережі додає в Home Assistant `switch`, сутності `number` для
цільового SOC, максимального струму заряду від мережі й тайм-ауту, а також
датчики стану, крайнього терміну, залишку часу та оцінки потужності.

Вкладка «Конфіг HA» в панелі генерує YAML дашборда Home Assistant. Як і в
«Поточних даних», вона має вкладку «Система», коли пристроїв два чи більше, і
вкладку для кожного пристрою: «Система» дає поточну потужність, енергію за
сьогодні й загальні лічильники пристрою HelioDash System, а вкладка пристрою —
його картки потужності, енергії, діагностики, заряду від мережі й налаштувань. Вставте його в raw-редактор дашборда; ID сутностей
відповідають назвам, які Home Assistant дає сутностям MQTT.

## Подяки

HelioDash походить від [`SPDG/srne-inverter-to-mqtt`](https://github.com/SPDG/srne-inverter-to-mqtt) Томаша Скрента (Tomasz Skręt), що поширюється за ліцензією Apache License 2.0. Той проєкт заклав карту регістрів SRNE, міст MQTT і вебпанель, на яких побудовано HelioDash. Атрибуцію записано у файлі [`NOTICE`](NOTICE).

Дякуємо учасникам спільноти та проєктам із відкритим кодом, які допомогли закласти основу протоколу та регістрів, використану в цій реалізації:

- Обговорення в спільноті Home Assistant: <https://community.home-assistant.io/t/integrating-srne-mppt-inverter-with-ha/490475/103?page=4>
- `cole8888/SRNE-Solar-Charge-Controller-Monitor`: <https://github.com/cole8888/SRNE-Solar-Charge-Controller-Monitor>
- `SeByDocKy/myESPhome`: <https://github.com/SeByDocKy/myESPhome>
- документ `SRNE_MODBUS Protocol V3.9`, на який посилається репозиторій ESPHome

## Проєкт

- [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md): як влаштовано HelioDash.
- [`ROADMAP.md`](ROADMAP.md): що заплановано далі.
- [`CHANGELOG.md`](CHANGELOG.md): що змінилося в кожному релізі.
- [`CONTRIBUTING.md`](CONTRIBUTING.md): як запропонувати зміну.
- [`CODE_OF_CONDUCT.md`](CODE_OF_CONDUCT.md): правила поведінки в спільноті.
- [`SECURITY.md`](SECURITY.md): як приватно повідомити про вразливість.
- [`docs/RELEASE_CHECKLIST.md`](docs/RELEASE_CHECKLIST.md): як випускається реліз.

Ці документи англійською. Розробка йде в гілці `dev`, а `main` містить
випущений код. CI запускається для обох гілок і для pull request, а тег `v*`
збирає реліз з архівами для Linux `amd64` і `arm64` та їхніми контрольними
сумами.

## Ліцензія

Apache-2.0. Див. [`LICENSE`](LICENSE).
