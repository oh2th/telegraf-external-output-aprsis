# telegraf-external-output-aprsis

External Telegraf output plugin for sending APRS position reports to APRS-IS through `[[outputs.execd]]`.

## What it does

- reads Telegraf metrics from `stdin` using the Telegraf external-plugin shim
- maps GPS fields into APRS position packets for APRS-IS
- logs in to APRS-IS using `user <callsign> pass <passcode>`
- keeps a reusable TCP connection and reconnects on write failures
- optionally applies SmartBeacon-style rate limiting before sending packets

Metrics are consumed as an additional output, so the same Telegraf stream can still be sent to InfluxDB or other outputs.

## Expected input fields

The plugin looks for these Telegraf fields:

- `latitude` (required, decimal degrees)
- `longitude` (required, decimal degrees)
- `fix_status` (optional, values `> 0` are treated as valid fixes)
- `angle` (optional, degrees, mapped to APRS course)
- `speed` (optional, assumed to be meters/second, converted to knots for APRS and km/h for SmartBeacon)
- `altitude` (optional, assumed to be meters, converted to feet for APRS)
- `device` (optional tag or field, appended to the APRS comment by default)

If latitude/longitude are missing, out of range, or `fix_status` indicates no fix, the metric is skipped.

## APRS packet mapping

The plugin emits APRS position packets in the form:

```text
CALLSIGN>APTG01,TCPIP*:!DDMM.mmN/DDDMM.mmE>CCC/SSS/A=AAAAAA comment
```

Defaults and assumptions:

- symbol table: `/`
- symbol code: `>`
- missing course/speed are sent as `000/000`
- missing altitude is sent as `A=000000`
- configured `comment` is appended after the APRS payload
- when a `device` value is present, `device=<value>` is appended to the comment

## Build

```bash
go build -o bin/telegraf-external-output-aprsis ./cmd/telegraf-external-output-aprsis
```

## Plugin configuration

A separate plugin config file is required for the shim. Example: [`plugin.conf`](./plugin.conf)

```toml
[[outputs.aprsis]]
  callsign = "N0CALL-1"
  passcode = "12345"
  server = "euro.aprs2.net:14580"
  symbol_table = "/"
  symbol_code = ">"
  comment = "telegraf"
  device_field = "device"

  [outputs.aprsis.smartbeacon]
    enabled = true
    low_speed_kmh = 5.0
    low_rate = 1800
    high_speed_kmh = 100.0
    high_rate = 180
    turn_time = 45
    turn_min = 20.0
    turn_slope = 60.0
```

### Config options

- `callsign`: APRS source callsign
- `passcode`: APRS-IS passcode
- `server`: APRS-IS hostname or `host:port`; port defaults to `14580`
- `symbol_table`: APRS symbol table character
- `symbol_code`: APRS symbol code character
- `comment`: optional static comment text
- `device_field`: tag or field name used to find the device identifier
- `smartbeacon.enabled`: enable SmartBeacon filtering
- `smartbeacon.low_speed_kmh`: below this speed, use `low_rate`
- `smartbeacon.low_rate`: beacon interval in seconds when stopped/slow
- `smartbeacon.high_speed_kmh`: at or above this speed, use `high_rate`
- `smartbeacon.high_rate`: fastest beacon interval in seconds
- `smartbeacon.turn_time`: minimum seconds between turn-triggered beacons
- `smartbeacon.turn_min`: minimum heading change in degrees
- `smartbeacon.turn_slope`: additional turn threshold component calculated as `turn_slope / current_speed_kmh`

## Telegraf configuration

Point `[[outputs.execd]]` at the compiled binary and separate plugin config file:

```toml
[[outputs.execd]]
  command = ["/usr/local/bin/telegraf-external-output-aprsis", "-config", "/etc/telegraf/aprsis-plugin.conf"]
  signal = "none"
  restart_delay = "10s"
```

A complete example is included in [`telegraf.conf.example`](./telegraf.conf.example).

## Example behavior

For input values like:

```text
time=2026-05-11T07:29:11Z latitude=60.196879 longitude=24.590172 altitude=25.5 angle=359.5 speed=0 device=goa753 fix_status=1
```

The plugin will produce an APRS-IS packet similar to:

```text
OH2TH-10>APTG01,TCPIP*:!6011.81N/02435.41E>000/000/A=000084 telegraf device=goa753
```

## Development

Run focused validation with:

```bash
go test ./...
```
