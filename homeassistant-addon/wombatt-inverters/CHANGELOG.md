# Changelog

## 0.10.0 - 2026-12-28

### 🐛 Bug Fixes
- **Modbus TCP Frame Length Panic**: Bound MBAP frame lengths to 3–254 bytes so malformed `0xFFFE`/`0xFFFF` lengths return an error instead of overflowing `uint16` and panicking.
- **Port Reopen Races & Leaks**: Track reopen generations so concurrent reconnects do not tear down freshly opened ports, prevent port leaks on context cancellation, and use `DialContext` for TCP connections.
- **PI30 Nil Receiver Panic**: Guard `(*pi30.QPIGSResponse).Valid` against nil receivers during response validation.
- **MQTT & Home Assistant Discovery**: Escape backslashes and single quotes in Home Assistant `value_template` strings so sensor names with apostrophes produce valid Jinja2; wait for the MQTT publisher to finish before disconnecting and abort discovery loops promptly on cancellation.
- **Web Dashboard**: Keep battery voltage, current, and SOC visible on inverter cards.
- **Serial Read Timeout**: Preserve `ReadTimeout` when opening serial ports.

### 🛠 Maintenance
- Updated to Go 1.27 and migrated to `encoding/json/v2`.
- Improved CLI error handling and added unit tests for port reopens, PI30 validation, and MQTT discovery.
- **Dependency Updates**:
  - Updated `github.com/gonzalop/mq` to v0.14.0.
  - Updated `golang.org/x/sys` to v0.51.0.

## 0.9.0 - 2026-11-04

### ⚠️ Breaking Changes
- **EG4 6000XP Values**: Registers are now decoded big-endian, as the device sends them, and 32-bit values low word first. Before, every 16-bit reading had its bytes swapped, so the published values were wrong. Expect all 6000XP readings to change, and reset any history or alerts built on the old values.
- **EG4 18kPV 32-bit Values**: 32-bit counters (lifetime energy and similar) are now decoded low word first, as the protocol spec says. They were wrong before.

### 🚀 Improvements
- **EG4 18kPV Reads**: Input registers are read in blocks aligned to the 40-register groups the protocol requires (0-39, 40-79, 80-119, 120-152). Some devices rejected the old reads with Modbus exception 0x02.
- **Stale Data Removal**: When a port can't be opened or the reader can't be set up, that inverter's old readings are now removed from the web page and `/metrics`.
- **Hung Devices**: hidraw devices now have a 5 second read timeout, and TCP connections use the configured read timeout. A device that stopped answering could block the monitor forever.
- **Quieter Logs**: A failed command is logged once instead of twice when MQTT is enabled.

### 🐛 Bug Fixes
- **Monitors Option**: The `monitors` option is now split on spaces only. Each monitor uses commas internally, so the documented example (`/dev/ttyUSB0,QPIRI:QPGS1,eg4_1,pi30`) failed at startup. Separate several inverters with spaces.
- **EG4 State Names**: The EG4 18kPV and 6000XP `State` field now shows names (e.g. "PV charging") instead of the raw number.
- **PI30 Machine Type**: `machine_type` now shows grid-tie, off-grid or hybrid instead of the raw number.
- **PI30 Retry Errors**: An I/O error on a retry is no longer hidden behind the previous NAK error. Both are reported.
- **MQTT Disconnect**: The disconnect timeout on shutdown was 250 nanoseconds instead of 250 milliseconds.
- **Crash on Failed Reads**: A failed EG4 or Solark read no longer crashes the monitor when neither MQTT nor the web server is enabled.
- **Modbus TCP**: Late replies are discarded before each request, and replies from a different unit id are rejected. Behind a TCP gateway, a late reply could be read as the answer to the next request.
- **Modbus RTU**: 256-byte frames, the largest size allowed, are no longer rejected.
- **Web Dashboard**: Device names and values are escaped before display, and a slow refresh can no longer overlap the next one. A slow `/metrics` client no longer delays updates.
- **Reconnect Race**: Two reconnect attempts at the same time no longer leak a file descriptor.

### 🛠 Maintenance
- `wombatt --version` now prints the build date.
- Shutdown now waits for in-flight commands, so they no longer leak goroutines.
- More tests for Solark, Modbus and port handling. Fixed flaky tests.
- **Dependency Updates**:
  - Updated `github.com/gonzalop/mq` to v0.11.0.
  - Bumped `github.com/alecthomas/kong` to v1.17.0.
  - Bumped `golang.org/x/sys` to v0.49.0.

## 0.8.0 - 2026-10-16

### ⚠️ Breaking Changes
- **Solark Lifetime Energy**: The `Total Active Power Low` and `Total Active Power High` fields were replaced by a single `Total Active Power` field. The two halves of the 32-bit counter were published as separate kWh values, which was wrong. Update dashboards or Prometheus queries that used `wombatt_total_active_power_low`/`_high` to use `wombatt_total_active_power`.
- **EG4 State of Charge**: On EG4 18kPV and 6000XP, the SOC field (register 5, %) is now named `State of Charge`. Before, it shared the name `Battery Capacity` with the Ah capacity (register 97), which overwrote it, so the state of charge never appeared in the web UI, MQTT or metrics.
- **Solark Serial Number**: The five unnamed serial number byte fields were replaced by a single `serial_number` field. They used to be published under an empty key.

### 🚀 Improvements
- **Home Assistant Discovery for Solark and EG4**: Field names with spaces, slashes or parentheses (e.g. `PV1 Voltage`, `DC/DC Transformer Temperature`) are now made safe for discovery topics and unique ids, and value templates use the `value_json['...']` form. Before this, Home Assistant rejected these configs and none of the Solark, EG4 18kPV or EG4 6000XP sensors showed up. The MQTT state payload keys did not change, and PI30 topics and unique ids are unchanged.
- **Inverter Display Precision**: `suggested_display_precision` is now sent in discovery configs for inverter sensors. It used to be dropped.
- **Clean Shutdown**: Port reconnect backoff now stops as soon as the add-on is stopped. If a USB adapter or TCP gateway was gone, the monitor used to stay in a reconnect loop for up to 40 seconds until it was killed.
- **Stale Data Removal**: When an inverter stops responding, its readings are removed from the web page and `/metrics`, so Prometheus alerts can fire.

### 🐛 Bug Fixes
- **PI30 Battery Over Voltage**: Status bit groups are now parsed as binary instead of hex, so "Battery over voltage" is reported.
- **Solark Crash on Empty Reply**: A short or empty reply to the intrinsic attributes read no longer panics and stops the monitor.
- **Modbus RTU Exceptions**: Exception replies are parsed correctly, with the right exception code. Before, they ended in a read timeout and a "short frame data" error.
- **Modbus RTU Reply Checks**: Replies with the wrong device id or function code are dropped with a warning instead of being used as data.
- **Modbus TCP Robustness**: Short TCP frames no longer panic and stop the monitor, and exception replies now return the device's error instead of "short read".

### 🛠 Maintenance
- Removed the `cenkalti/backoff` and `howeyc/crc16` dependencies. The PI30 checksum (CRC-16/XMODEM) is now computed in place.
- Removed dead code and shared the Modbus register-reading code across inverters.
- Added tests for MQTT key validity and uniqueness across all inverter structs.
- **Dependency Updates**:
  - Updated `github.com/gonzalop/mq` to v0.10.0.
  - Bumped `github.com/alecthomas/kong` to v1.16.1.
  - Bumped `github.com/stretchr/testify` to v1.12.1.

## 0.7.2 - 2026-08-07

### 🐛 Bug Fixes
- **Home Assistant MQTT Entity Naming**: Fixed MQTT entity naming for recent Home Assistant versions by setting `has_entity_name: true`, stripping redundant device name prefixes from entity names in discovery payloads, and ensuring `default_entity_id` includes the required `sensor.` domain prefix in long-form.

## 0.7.1 - 2026-07-29

### 🚀 Improvements
- **PI30 Transient NAK Retry**: Implemented automatic command retries (up to 3 attempts with 150ms delay) in `pi30.RunCommand` to recover seamlessly when inverters are busy with internal parallel synchronization (fixes #74).
- **Fast TCP Dial Timeout**: Replaced 10-second default TCP dialing timeout with `opts.ReadTimeout` (3s max) so connection attempts fail fast when target bridges or devices are powered off.
- **Immediate Context Cancellation**: Added context error checks in `monitorBatteries` and `monitorInverters` loops to ensure immediate Ctrl-C exit without hanging.

### 🐛 Bug Fixes
- **TCP Socket Buffer Flushing**: Extended `ResetInputBuffer` to non-blocking TCP socket connections to purge stale pending bytes prior to command execution.
- **Goroutine Staggering & Safety**: Added a 100ms stagger between inverter monitoring tasks and added safety guards against nil response pointers during context cancellation.

## 0.7.0 - 2026-07-12

### 🚀 Improvements
- **Robust Protocol Parsing**: LifePower4 (LFP4) protocol parsing is now more robust, scanning and aligning to the SOI byte (0x7e) first.
- **Persistent Port Connections**: Monitor port connections are now kept persistent across polling cycles and will reconnect automatically on error.
- **Improved MQTT Reliability**: Added a 15-second timeout to MQTT publish operations to prevent indefinite hangs.

### 🐛 Bug Fixes
- **Concurrency & Deadlock Fixes**: Resolved a deadlock in `internalPort` by separating high-level lock from the internal connection mutex, and fixed a data race panic during concurrent port reopening.
- **Resource & Goroutine Leak Fixes**: Fixed a goroutine leak in battery monitoring and resource leaks by ensuring proper deferment of port closure in commands.
- **Modbus Safety**: Fixed potential out-of-bounds panics on truncated Modbus blocks.

### 🛠 Maintenance
- **Performance Optimization**: Precompiled Prometheus metrics sanitizer regular expression at the package level.
- **Dependency Updates**:
  - Updated `github.com/gonzalop/mq` to v0.9.8.
  - Bumped `go.bug.st/serial` to v1.7.1.

## 0.6.4 - 2026-05-18

### 🛠 Maintenance
- **Fix Permissions**: Reverted non-root execution to resolve "Permission denied" errors when reading Home Assistant configuration files.

## 0.6.3 - 2026-04-28

### 🛠 Maintenance
- **Fix Docker Build**: Enhanced Docker build robustness with fallback base images and automated versioning.

## 0.6.2 - 2026-04-28

### 🛠 Maintenance
- **Fix Docker Build**: Finalized Docker build structure for reliable Home Assistant add-on installation.

## 0.6.1 - 2026-04-28

### 🛠 Maintenance
- **Fix Docker Build**: Resolved an issue where the Home Assistant add-on failed to build due to an uninitialized `BUILD_FROM` argument.

## 0.6.0 - 2026-04-28

### 🚀 Improvements
- **Battery Monitoring Stability**: Fixed a panic in the `monitor-batteries` command and implemented retry logic for unreachable battery addresses, improving overall robustness in multi-battery setups.

### 🛠 Maintenance
- **Dependency updates**:
    - Updated `golang.org/x/sys` to v0.43.0.
    - Updated `github.com/alecthomas/kong` to v1.15.0.
    - Bumped other internal dependencies for improved security and performance.

## 0.5.3 - 2026-03-08

### 🛠 Maintenance
- **Go version upgrade**: Updated to Go 1.25.0 for improved performance and modern language features.
- **Dependency updates**: Updated messaging library (`github.com/gonzalop/mq`) to v0.9.5 and `golang.org/x/sys` to v0.42.0.
- **Enhanced linting**: Migrated from `golangci-lint` to `revive` for more targeted and efficient code quality checks.
- **CLI improvements**: Refactored command-line context handling using `kong.Bind` and `kong.BindTo` for better consistency and reliability.

## 0.5.2 - 2026-02-23

### 🛡 Security & Hardening
- **Reduced container privileges**: Removed unnecessary `SYS_RAWIO` capability.
- **Non-root execution**: The add-on now runs as a non-privileged `wombatt` user for improved security.
- **Credential protection**: MQTT passwords are now passed via environment variables and hidden from logs and the process list.
- **AppArmor support**: Enabled AppArmor profile for better container isolation.
- **Startup script hardening**: Replaced `eval` with a safer configuration parsing method and used Bash arrays for robust argument handling.
- **Web server hardening**: Added HTTP timeouts, security headers, and properly isolated the server using a private mux.

### 🚀 Improvements
- **Graceful shutdown**: Implemented proper signal handling (SIGINT/SIGTERM) to ensure clean cleanup of resources (MQTT, serial ports, web server) on stop.
- **Improved Home Assistant security rating**: Explicitly declared security features in `config.yaml`.

## 0.5.1 - 2026-02-08

### ✨ New Features
- **Optimized MQTT communication**: Switched to a new MQTT library and implemented Home Assistant abbreviations for discovery keys, significantly reducing the size of discovery messages.
- **Improved MQTT performance**: Optimized the use of topic aliases and message retention for more efficient data publishing.

### 🛠 Maintenance
- **Internal code modernization**: Updated the codebase to use modern Go features (Go 1.22+).
- **Dependency updates**: Updated internal and external dependencies.

## 0.5.0 - 2026-01-05

### 🚀 Major Changes

#### Add-on Split
The Home Assistant add-on has been split into two dedicated add-ons:
- **Wombatt for Batteries**: For monitoring BMS systems (EG4, LifePower4, etc.).
- **Wombatt for Inverters**: For monitoring inverters (Solark, EG4, PI30, etc.).

#### Configuration Refactor
The configuration structure has been significantly refactored for better organization and usability.

- **`common` section removed**: Options have been moved to dedicated sections.
- **New `mqtt_config` section**:
    - `mqtt_broker` is now `address`.
    - `mqtt_user` and `mqtt_password` are kept as is (to prevent browser autofill issues).
    - `auto_discovery` option added.
- **New `logging` section**:
    - `log_level` is now `level` under this section.

### ✨ New Features

- **MQTT Auto-Discovery**: Both add-ons now support automatic discovery of MQTT settings from Home Assistant. This is enabled by default.
    - *Note*: SSL is currently not supported for auto-discovery.
    - *Note*: If the Home Assistant MQTT service is found, it will overwrite manual `address`, `user`, and `password` settings.


## 0.0.16 - 2026-01-04

Initial add-on release.
