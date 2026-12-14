# Several devices

One SolarGo instance polls any number of devices: several inverters, a grid
meter, a BMS. Each device has its own driver, profile, telemetry, MQTT topics
and Home Assistant device. The dashboard combines their data into one view of
the installation.

## Buses and devices

A **bus** is a connection: a serial port or a serial-to-Ethernet gateway. A
**device** is one Modbus slave on a bus.

```yaml
buses:
  - id: main
    port: /dev/serial/by-id/usb-FTDI_RS485-if00-port0
    network_protocol: rtu
    baud_rate: 9600
    data_bits: 8
    parity: N
    stop_bits: 1
    timeout: 3s
  - id: garage
    port: tcp://192.168.6.50:8001
    network_protocol: modbus_tcp
    timeout: 3s

devices:
  - id: inverter
    name: House inverter
    bus: main
    slave_id: 1
    driver: srne
    profile: asp
  - id: meter
    name: Grid meter
    bus: main
    slave_id: 2
    driver: modbus
    profile: eastron_sdm120
  - id: garage
    name: Garage inverter
    bus: garage
    slave_id: 1
    driver: srne
    profile: spi_h3p
```

- Devices on one bus share its connection and take turns: a poll cycle or a
  verified write of one device completes before the next device speaks.
  Each needs its own slave ID on that bus.
- A bus left out of the settings defaults to 9600 8N1 and a 3 s timeout.
- Device and bus IDs use `a-z`, `0-9` and `_`. A device's ID names it in MQTT
  topics and in Home Assistant, so changing it creates a new Home Assistant
  device.
- The web panel's Settings view edits buses and devices. Saving applies the
  change without a restart: added devices start, removed devices stop, and a
  device moved to another bus reconnects.

## MQTT and Home Assistant

Each device publishes under its own topic prefix:

| Setting | Default |
|---|---|
| `devices[].topic_prefix` | `<mqtt.topic_prefix>/<device id>` |

States go to `<prefix>/state/<point>` and commands are read from
`<prefix>/command/<point>`. All devices share one availability topic,
`<mqtt.topic_prefix>/availability`. In Home Assistant each device appears
under its name, with `identifiers` set to the device ID and entity unique IDs
`<device id>_<point>`. Removing a device removes its entities.

## The system view

The dashboard shows the installation as a whole. For every
[canonical metric](METRICS.md) of the grid, PV, battery and load, it combines
the values of the devices that report it:

- power, current and energy are summed;
- voltage, frequency, state of charge and temperature are averaged.

Inverter output and SolarGo's own derived totals are not combined; the
dashboard shows them for the device selected at the top of the page. The same
selector picks the device for the telemetry list, RAW data and controls.

When two devices measure the same thing, such as an inverter's grid input and
a meter at the grid connection, name the device to use for that part:

```yaml
system:
  grid: [meter]       # only the meter counts for the grid
  battery: [inverter] # only the house inverter's battery
```

A part without a list combines every device. `GET /api/v1/status` returns the
combined metrics in `system`.

## Storm charge and the clock

Storm charge runs on one device: the first that offers the `storm_charge`
feature. Its Home Assistant controls belong to that device. The inverter clock
panel shows the selected device's clock when its driver has the `clock`
feature.

## HTTP API

`GET /api/v1/status`, `POST /api/v1/registers/{id}/write` and the
`/api/v1/inverter/clock` endpoints take `?device=<id>`; without it they
address the first device. `status` lists every device in `devices`, the
selected one in `device` with its `telemetry`, and the combined metrics in
`system`.

## Upgrading from one device

A configuration with the earlier `device:` and `serial:` sections is converted
on start: the serial settings become bus `main`, and the device gets an ID
made from its name (`srne-main` becomes `srne_main`) and keeps
`mqtt.topic_prefix` as its topic prefix. Topics and Home Assistant entities
therefore stay the same. The converted file is saved, and the original is
kept next to it as `config.yaml.single-device.bak`.
