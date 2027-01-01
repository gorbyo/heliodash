# Notifications

HelioDash can tell of what happens at the installation in a Telegram chat,
through ntfy, Gotify or another webhook, and in Home Assistant. Nothing
leaves the house until a channel is set up, in Settings → Notifications or
in `config.yaml`; Home Assistant gets the messages over MQTT.

## What is told of

| Event | `skip` name | Message |
|---|---|---|
| Outage | `outage` | The power is out: since when, the battery, how long it lasts, and until when by the schedule. The power is not back 15 minutes after it was due, by the schedule or by [what the owner entered](DEVICES.md#when-the-power-comes-back): once for each time. The power is back: how long it was out. |
| Low battery | `low_battery` | The system battery stays at or below `low_soc` for 2 minutes. Told again only after it charged 5% above the limit. |
| Device fault | `fault` | The device and since when, and when it is over. The code stays in the panel, in the History tab. |
| Silent device | `offline` | A device did not answer for more than 5 minutes, and when it answers again. |
| Grid charge | `charge` | How a storm charge ended. One that reached its target comes without a sound; one that somebody cancelled is not told of. A charge at night or before an outage that was cut short and cannot go on for 30 minutes, though the power is on and the inverter answers: once, such as when the inverter's own breaker is off. |

Outages, faults, silences and charges are the events of the
[history](HISTORY.md#outages), so with `history.disabled` only the low
battery is told of. An event more than 6 hours old when HelioDash sees it, as
after a long stop, is left out.

## Configuration

```yaml
notifications:
  language: uk            # en (default) or uk
  low_soc: 20             # percent, default 20
  # skip: [charge]        # events not to tell of
  telegram:
    token: "123456:ABC-DEF"
    chats:                # up to 20 people, groups or channels
      - {id: "123456789", name: Olena}
      - {id: "-1001234567890", name: Home}
  webhook:
    url: https://ntfy.sh/a-topic-nobody-can-guess
    format: ntfy          # ntfy or json (default)
    # token: tk_...       # sent as Authorization: Bearer
```

### Telegram

1. Write `/newbot` to [@BotFather](https://t.me/BotFather) and copy the token.
2. Everyone who should get the messages writes anything to the new bot: a bot
   cannot write to a person first. Or add it to a group.
3. In Settings → Notifications paste the token, press "Find the chats", tick
   those to write to and save.

Each chat has its own queue: one who blocked the bot does not hold up the
others, and Settings show the last error of each. Telegram gives a bot the
chats of the last 24 hours. `chat_id`, the only chat in 0.15.0, still works;
the panel turns it into `chats` when it saves.

The messages go through Telegram's servers. They name the devices as the
configuration does, and hold no address, coordinates or fault codes.

### ntfy

`url` is the address of the topic and `format` is `ntfy`. On the public
ntfy.sh anyone who knows a topic's name reads it.

### Gotify and other webhooks

With `format: json` HelioDash posts:

```json
{"event": "outage_started", "title": "The power is out", "message": "Since 21:02. Battery 78%.", "priority": 8, "time": "2026-12-19T21:02:20+02:00"}
```

For Gotify `url` ends in `/message` and `token` is the application's.
`priority` is 2, 5 or 8. `event` is `outage_started`, `outage_overdue`, `outage_ended`,
`battery_low`, `fault_started`, `fault_ended`, `offline_started`,
`offline_ended`, `charge_ended`, `charge_stalled` or `test`.

## Without the internet

The internet often goes with the power. A message that cannot be sent waits
in `<config>.notifications.json`, across restarts too, and is tried again
every 10 seconds to 5 minutes for up to 12 hours; the times in it are those
of the event. A message the service refuses, as with a wrong token, is
dropped: Settings show the last error of each channel. To hear of an outage
as it starts, the router has to run on the battery.

A message whose answer was lost on the way may arrive twice.

## Home Assistant

With [MQTT](HOME_ASSISTANT.md#entities-over-mqtt) the messages are also
published as the event entity `event.solargo_system_notification`, with
`title`, `message` and `priority` as attributes, whether or not another
channel is set. `skip`, `language` and `low_soc` apply. An automation that
passes them to a phone:

```yaml
triggers:
  - trigger: state
    entity_id: event.solargo_system_notification
    not_from: unavailable
    not_to: unavailable
actions:
  - action: notify.mobile_app_phone
    data:
      title: "{{ trigger.to_state.attributes.title }}"
      message: "{{ trigger.to_state.attributes.message }}"
```

A message that waited for the broker more than 10 minutes is not published.

## HTTP API

For the owner only:

- `GET /api/v1/notifications`: `lastSent`, `error` and `pending` of
  each channel, and of each Telegram chat, named in `recipient`;
- `POST /api/v1/notifications/test`: sends a test message by the
  notification settings in the body, saved or not;
- `POST /api/v1/notifications/telegram/chats`: the chats that wrote to the
  bot of late.
