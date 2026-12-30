# Встановлення

Виберіть один спосіб. Якщо у вас Home Assistant OS, найпростіше поставити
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
       [Releases](https://github.com/gorbyo/heliodash/releases) і запустіть.
    2. Windows може попередити про невідомого видавця: файл не підписано.
       Натисніть «Докладніше» → «Виконати в будь-якому разі». Захист не вимикайте.
    3. Дозвольте інсталятору вносити зміни й пройдіть його кроки.

    HelioDash працює як служба: запускається разом із комп'ютером, навіть якщо
    ніхто не ввійшов у систему. Відкрити панель, перезапустити або зупинити його
    можна в меню «Пуск», тека **HelioDash**.

    Поки комп'ютер спить, дані не читаються. Якщо він має стежити за станцією
    постійно, вимкніть сон у налаштуваннях живлення Windows.

    Налаштування й історія зберігаються окремо від програми, у
    `%LOCALAPPDATA%\HelioDash`. Щоб оновити HelioDash, запустіть новий
    інсталятор: вони лишаться.

=== "Без контейнера"

    Візьміть архів для своєї системи на сторінці
    [Releases](https://github.com/gorbyo/heliodash/releases) і встановіть за
    [інструкцією для systemd](https://github.com/gorbyo/heliodash/blob/main/docs/DEPLOYMENT.md)
    (англійською).

!!! tip "Немає `/dev/ttyUSB0`?"
    Якщо пристрій підключено через мережу, приберіть з команди `--device`, а з
    файлу — рядки `devices`. З ними контейнер без USB-адаптера не запуститься.

Далі: [перший вхід](first-login.md).
