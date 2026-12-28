# Changelog

## 0.10.0 - 2026-12-28

### 🐛 Bug Fixes
- **Modbus TCP Frame Length Panic**: Bound MBAP frame lengths to 3–254 bytes so malformed `0xFFFE`/`0xFFFF` lengths return an error instead of overflowing `uint16` and panicking.
- **LFP4 Bus Framing**: Validate the start-of-frame marker (`0x7e`) and battery address (`ADR`) in LFP4 responses so late replies on shared buses are not attributed to the wrong battery ID.
- **Port Reopen Races & Leaks**: Serialize BMS port reopens and track reopen generations so concurrent reconnects do not tear down freshly opened ports or let stale I/O touch a new handle; prevent port leaks on context cancellation and use `DialContext` for TCP connections.
- **MQTT & Home Assistant Discovery**: Escape backslashes and single quotes in Home Assistant `value_template` strings so sensor names with apostrophes produce valid Jinja2; wait for the MQTT publisher to finish before disconnecting, abort discovery loops promptly on cancellation, and drop overflow battery updates when MQTT is stalled so web/metrics polling does not freeze.
- **Web Dashboard**: Stop hiding Power / Battery Power on battery cards.
- **Serial Read Timeout**: Preserve `ReadTimeout` when opening serial ports.

### 🛠 Maintenance
- Updated to Go 1.27 and migrated to `encoding/json/v2`.
- Improved CLI error handling and added unit tests for concurrent port reopens, LFP4 frame errors, and MQTT discovery.
- **Dependency Updates**:
  - Updated `github.com/gonzalop/mq` to v0.14.0.
  - Updated `golang.org/x/sys` to v0.51.0.

## 0.9.0 - 2026-11-04

### ⚠️ Breaking Changes
- **Pace Warning Flags**: `WarningFlag` had 15 labels for 16 bits, so bits 14 to 0 had the wrong names ("environment high temp" was missing, and "charging high temp" was labeled "discharging low temp"). Labels now follow the PACE V1.3 spec. Update any automations that match on the old warning text.

### 🚀 Improvements
- **Hung Devices**: TCP connections now use the configured read timeout, and hidraw devices default to 5 seconds. A battery that stopped answering could block the monitor forever.

### 🐛 Bug Fixes
- **Overlapping Reads**: A read abandoned on timeout now finishes before the next read uses the port, and queued reads that already timed out are dropped. Before, they could mix replies between batteries or deadlock later reads.
- **Lifepower4 Alarm Info**: The checksum and end-of-message bytes are no longer included in the parsed data.
- **MQTT Disconnect**: The disconnect timeout on shutdown was 250 nanoseconds instead of 250 milliseconds.
- **Web Dashboard**: Device names and values are escaped before display, and a slow refresh can no longer overlap the next one. A slow `/metrics` client no longer delays updates.
- **Reconnect Race**: Two reconnect attempts at the same time no longer leak a file descriptor.
- **String Fields**: Model, serial and firmware strings nested inside another struct no longer cause a crash.

### 🛠 Maintenance
- `wombatt --version` now prints the build date.
- The EG4-LL v2 and Pace drivers share their read-and-check code.
- More Pace error-path tests. Fixed flaky tests.
- **Dependency Updates**:
  - Updated `github.com/gonzalop/mq` to v0.11.0.
  - Bumped `github.com/alecthomas/kong` to v1.17.0.
  - Bumped `golang.org/x/sys` to v0.49.0.

## 0.8.0 - 2026-10-16

### 🚀 Improvements
- **Clean Shutdown**: Battery reads and port reconnect backoff now stop as soon as the add-on is stopped. If a USB adapter or TCP gateway was gone, the monitor used to stay in a reconnect loop for up to 40 seconds until it was killed.
- **Stale Data Removal**: When a battery stops responding, its readings are removed from the web page and `/metrics`, so Prometheus alerts can fire. Battery read errors are now logged.

### 🐛 Bug Fixes
- **Modbus RTU Shared Bus**: Replies with the wrong device id or function code are dropped with a warning. A late reply from one battery on a shared RS485 bus could be shown as another battery's data.
- **Modbus RTU Exceptions**: Exception replies are parsed correctly, with the right exception code. Before, they ended in a read timeout and a "short frame data" error.
- **Modbus TCP Robustness**: Short TCP frames no longer panic and stop the monitor, and exception replies now return the device's error instead of "short read".

### 🛠 Maintenance
- Removed the `cenkalti/backoff` dependency.
- Removed dead code and simplified the battery monitor. Battery and inverter monitors now share the Home Assistant discovery code; battery topics and unique ids are unchanged.
- Added tests for MQTT key validity and uniqueness across all BMS structs.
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
