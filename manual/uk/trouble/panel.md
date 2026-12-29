# Панель не відкривається

## Контейнер не запускається

Причину Docker пише одразу під час запуску, а якщо контейнер запустився й
зупинився, вона в журналі: `docker logs heliodash`.

**`no such file or directory` про `/dev/ttyUSB0`.** Docker не знайшов
USB-адаптер. Перевірте, чи його видно:

```bash
ls -l /dev/serial/by-id/
```

Якщо пристрій підключено через мережу, приберіть `--device` (у Compose — рядки
`devices`). Якщо адаптер є, але має іншу назву, вкажіть її ліворуч від
двокрапки: `/dev/ttyUSB1:/dev/ttyUSB0`.

**Порт 8080 зайнятий** (`port is already allocated` або `address already in use`). Візьміть інший, наприклад
`-p 8090:8080`, і відкривайте панель на `:8090`.

## Контейнер працює, а сторінки немає

- Відкривайте `http://`, а не `https://`.
- Вказуйте адресу комп'ютера з HelioDash. `localhost` працює лише на ньому
  самому.
- Перевірте на самому комп'ютері: `curl http://127.0.0.1:8080/healthz` має
  відповісти `{"status":"ok"}`. Якщо відповідає, а з іншого комп'ютера ні, порт
  закриває брандмауер.
- Без контейнера HelioDash типово слухає лише `127.0.0.1`. Щоб відкрити панель
  для домашньої мережі, задайте у файлі конфігурації `http.listen: 0.0.0.0:8080` і
  перезапустіть HelioDash.

## Порт 8080 не пускає, хоч HelioDash стоїть у Home Assistant

Пароль для цього порту ще не задано. Відкрийте HelioDash з бічного меню як
адміністратор і встановіть його в **Налаштування → Загальне**.

Якщо й адміністратор бачить панель як гість, без налаштувань, оновіть Home
Assistant Supervisor: потрібна версія 2026.10.4 або новіша.

## Забули пароль

=== "Docker"

    ```bash
    docker exec -it heliodash heliodash password -config /data/config.yaml
    docker restart heliodash
    ```

=== "Home Assistant"

    Відкрийте панель з бічного меню: там пароль не потрібен. Новий задайте в
    **Налаштування → Загальне**.

=== "systemd"

    ```bash
    sudo /opt/heliodash/heliodash password -config /etc/heliodash/config.yaml
    sudo systemctl restart heliodash.service
    ```
