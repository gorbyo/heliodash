# Встановлення

Ставте HelioDash на комп'ютер, який працює постійно: дані збираються, лише поки він
увімкнений.

## Виберіть спосіб { #method }

Потрібен лише один. Якщо у вас Home Assistant OS, найпростіше поставити
додаток.

=== "Home Assistant"

    Потрібен Home Assistant OS або Supervised.

    1. Встановіть додаток **Mosquitto broker** та інтеграцію **MQTT**, якщо їх
       ще немає. Без них HelioDash працює, але не передає дані в Home Assistant.
    2. [Додайте репозиторій HelioDash](https://my.home-assistant.io/redirect/supervisor_add_addon_repository/?repository_url=https%3A%2F%2Fgithub.com%2Fgorbyo%2Fheliodash-ha-addon).
       Або вручну: магазин додатків → ⋮ → Репозиторії →
       `https://github.com/gorbyo/heliodash-ha-addon`.
    3. Встановіть **HelioDash** і запустіть його.

    У Home Assistant Container додатків немає: поставте HelioDash поруч через
    Docker.

=== "Docker Compose"

    Збережіть як `docker-compose.yml` у порожній теці:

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

    Запустіть у цій теці:

    ```bash
    mkdir -p data
    docker compose up -d
    ```

    Налаштування й історія зберігаються в `data`.

=== "Docker"

    ```bash
    docker run -d --name heliodash --restart unless-stopped \
      -p 8080:8080 -e TZ=Europe/Kyiv -v heliodash-data:/data \
      --device /dev/ttyUSB0:/dev/ttyUSB0 \
      docker.io/gorbyo/heliodash:latest
    ```

    Налаштування й історія зберігаються в томі `heliodash-data`.

=== "Windows"

    Потрібні 64-бітна Windows 10 або новіша і права адміністратора.

    1. Завантажте `HelioDash-Setup-….exe` зі сторінки
       [Releases](https://github.com/gorbyo/heliodash/releases).
    2. Браузер може написати, що цей файл **рідко завантажують** («isn't commonly
       downloaded»). Так буває з новими файлами без підпису. В Edge наведіть курсор
       на файл у списку завантажень, натисніть **«…»** → **«Зберегти»** (Keep) →
       **«Показати більше»** → **«Усе одно зберегти»** (Keep anyway).
    3. Запустіть файл. Windows може попередити про невідомого видавця: натисніть
       «Докладніше» → «Виконати в будь-якому разі». Захист не вимикайте.
    4. Дозвольте інсталятору вносити зміни й пройдіть його кроки.

    ??? tip "Як перевірити, що файл справжній"
        Відкрийте PowerShell у теці із завантаженням і виконайте
        `Get-FileHash .\HelioDash-Setup-*.exe`. Рядок **Hash** має збігатися з
        числом у файлі `checksums.txt` на сторінці випуску; великі й малі літери не
        важать.

    HelioDash працює як служба: запускається разом із комп'ютером, навіть якщо
    ніхто не ввійшов у систему. Відкрити панель, перезапустити або зупинити його
    можна в меню «Пуск», тека **HelioDash**.

    Поки комп'ютер спить, дані не читаються. Якщо він має стежити за станцією
    постійно, вимкніть сон у налаштуваннях живлення Windows.

    Щоб оновити HelioDash, запустіть новий інсталятор: налаштування й історія
    лишаться. Вони [зберігаються окремо](#files) від програми.

=== "Без контейнера"

    Візьміть архів для своєї системи на сторінці
    [Releases](https://github.com/gorbyo/heliodash/releases) і встановіть за
    [інструкцією для systemd](https://github.com/gorbyo/heliodash/blob/main/docs/DEPLOYMENT.md)
    (англійською).

!!! tip "Немає `/dev/ttyUSB0`?"
    Якщо пристрій підключено через мережу, приберіть з команди `--device`, а з
    файлу — рядки `devices`. З ними контейнер без USB-адаптера не запуститься.

## Де лежать налаштування { #files }

Майже все змінюють у самій панелі, у **Налаштуваннях**. Файл `config.yaml` потрібен
хіба для резервної копії або коли панель не відкривається. Поруч із ним лежить історія.

| Встановлення | Де шукати |
|---|---|
| Home Assistant | тека `/addon_configs/…_heliodash`, видно в File editor чи Samba |
| Docker Compose | тека `data` поруч із `docker-compose.yml` |
| Docker | том `heliodash-data`, у контейнері це `/data` |
| Windows | `%ProgramData%\HelioDash` |
| systemd | `/etc/heliodash` |

**У Windows** ця тека прихована, тому в Провіднику її не видно. Вставте
`%ProgramData%\HelioDash` в адресний рядок Провідника або відкрийте «Пуск» →
HelioDash → **«Тека даних HelioDash»**. Погодьтеся на доступ адміністратора: у
налаштуваннях є паролі. Щоб змінити файл, запустіть «Блокнот» від
імені адміністратора, а потім виберіть у меню «Пуск» **«Перезапустити HelioDash»**.

!!! warning "Не викладайте `config.yaml` у відкритий доступ"
    У ньому є адреси, а можуть бути й паролі. Для допомоги надішліть
    [діагностичний файл](../trouble/report.md).

Далі: [перший вхід](first-login.md).
