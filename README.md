<p align="center">
  <img src="docs/brand/banner.png" alt="zoraxy-wake-on-demand by Mike Ehrenberg: Wake-on-LAN plugin for Zoraxy" width="100%">
</p>

[![CI](https://github.com/mikehr03/zoraxy-wake-on-demand/actions/workflows/ci.yml/badge.svg)](https://github.com/mikehr03/zoraxy-wake-on-demand/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/mikehr03/zoraxy-wake-on-demand)](https://github.com/mikehr03/zoraxy-wake-on-demand/releases)
[![License: AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0-blue)](LICENSE)

A **[Zoraxy](https://github.com/tobychui/zoraxy) plugin** that wakes a sleeping server via
**Wake-on-LAN** as soon as someone opens one of its services – and holds the request until
the service is up. No extra container, configured right in the Zoraxy UI.

> **Not using Zoraxy, or Zoraxy and the server are in different VLANs?**
> Use the standalone service **[wake-on-demand](https://github.com/mikehr03/wake-on-demand)**
> instead – same idea, works with any reverse proxy via forward-auth.

## ⚠️ Network requirement: same network / VLAN

The plugin runs **inside Zoraxy**, so **Zoraxy sends the Wake-on-LAN broadcast**. Broadcasts
do not cross routers or VLANs. The plugin therefore only works if Zoraxy and the sleeping
server are in the **same layer-2 network**.

| Setup | Use |
|---|---|
| Zoraxy and server in the same network/VLAN | ✅ this plugin |
| Zoraxy in a DMZ / other VLAN than the server | ✅ this plugin with `wake_on_demand` (below) + the [wake-on-demand container](https://github.com/mikehr03/wake-on-demand) in the server's network |

(Routing directed broadcasts across VLANs is possible on some routers, but it widens what
other networks can trigger – the standalone service is the cleaner solution.)

## How it works

```
Request ─► Zoraxy ──"sniff"──► plugin: service up? ──yes──► Zoraxy proxies as usual
                                     │ no
                                     ▼
                          send magic packet, hold the request,
                          poll the port until it answers ──► Zoraxy proxies as usual
                                     │ timeout
                                     ▼
                          Zoraxy answers 503 Service Unavailable
```

The plugin uses Zoraxy's *dynamic capture*: for every request on a rule with the plugin's
tag, Zoraxy asks the plugin first. The plugin never serves content itself – it only waits
and then lets Zoraxy continue.

## Features

- Wake on first request, request is held until the port answers (configurable timeout)
- **One wake for many requests** – concurrent requests share a single wake, with a cooldown
- **Ignore rules** for background polling (path prefixes / User-Agents): these get a quick
  `503` instead of waking the server
- Short "is up" cache, so normal traffic adds no TCP probe per request
- Status page and config editor inside the Zoraxy UI, plus a "Wake now" button
- Single static binary, no dependencies

## Installation

### From the Zoraxy App Store (recommended)

1. Zoraxy → **Plugins → Open App Store** → settings → **Plugin Store Sources** → **Add Source**:
   ```
   https://github.com/mikehr03/zoraxy-wake-on-demand/releases/latest/download/index.json
   ```
2. Install **wake-on-demand** from the App Store and enable it.

### Manually

Download the binary for your platform from the
[latest release](https://github.com/mikehr03/zoraxy-wake-on-demand/releases/latest) and place
it as:

```
<zoraxy>/plugins/wake-on-demand/wake-on-demand        (Windows: wake-on-demand.exe)
```

Make it executable (`chmod +x`) and restart Zoraxy.

Available: `linux_amd64`, `linux_arm64`, `linux_arm` (Raspberry Pi 32-bit), `windows_amd64`.

## Setup

1. **Configure** – open the plugin's UI in Zoraxy. On first start a template `config.json`
   is created; edit it there:
   ```json
   {
     "server": {
       "name": "Media Server",
       "mac": "AA:BB:CC:DD:EE:FF",
       "ip": "192.168.1.50",
       "broadcast": "255.255.255.255",
       "timeout": 120,
       "wake_cooldown": 300
     },
     "forward_auth": {
       "ignore_wake_paths": ["/branding/configuration", "/users/me"],
       "ignore_wake_user_agents": []
     },
     "services": { "jellyfin": { "name": "Jellyfin", "port": 8096 } },
     "host_service_map": { "jellyfin.example.com": "jellyfin" }
   }
   ```
   All `server` options of the [standalone version](https://github.com/mikehr03/wake-on-demand/blob/main/config.example.yaml)
   are supported (`wake_port`, `wake_packets`, `wake_packet_interval`, `check_interval`,
   `reachable_cache_seconds`). Keys are identical, just JSON instead of YAML.
2. **Tag** – in Zoraxy assign the plugin to a tag (e.g. `wake`) and add that tag to the
   HTTP proxy rules of the sleeping server.
3. **Test** – put the server to sleep and open the site. The plugin log in Zoraxy shows
   `starting wake` → `reachable after …s`.

## Waking through the wake-on-demand container (optional)

If you also run the [wake-on-demand container](https://github.com/mikehr03/wake-on-demand)
(1.5 or newer), the plugin can leave the decision and the waking to it. Then there is one
logic for both ways in: quiet hours, quarantine for false wakes, the wake limit, UPS, the
history and the cost ledger all live in the container. The plugin only holds the request and
watches the port. Zoraxy no longer has to be in the server's VLAN, it only has to reach the
container's API port and the service port.

```json
"wake_on_demand": {
  "url": "http://192.168.7.5:8080",
  "token": "token with the permission peer",
  "server": "big",
  "instance": "zoraxy-dmz"
}
```

- `server` is the server key in the container's config. Service keys should match the
  container's (otherwise its first service of that server is used).
- Create the token in the container under Settings → API tokens with the permission `peer`.
- While the service is up, the plugin reports activity at most once a minute, so the
  container's auto-sleep sees that the server is in use.
- If the container is unreachable and `server.mac` is set, the plugin sends the magic packet
  itself (`"fallback": false` turns that off). `server.mac` is optional in this mode.
- When the container refuses (e.g. quiet hours), Zoraxy answers `503` right away
  (`plugin-deny:wake-on-demand-blocked`).

## Behaviour

| Situation | Result |
|---|---|
| Host not in `host_service_map` | ignored, Zoraxy proxies normally |
| Service is up | passes immediately |
| Service down, request matches an ignore rule | `503`, **no** wake |
| Service down | wake, request held until up → passes |
| Server not up within `timeout` | `503` |
| With `wake_on_demand`: the container refuses (quiet hours, quarantine, UPS …) | `503`, no wait |

Requests denied by the plugin show up in Zoraxy's log as `plugin-deny:wake-on-demand-…`.

## Building

```bash
go test -race ./...
go build -ldflags "-X main.Version=1.0.0" -o wake-on-demand .
./wake-on-demand -introspect
```

`mod/zoraxy_plugin` is the official plugin library from the
[Zoraxy repository](https://github.com/tobychui/zoraxy/tree/main/src/mod/plugins/zoraxy_plugin),
included unmodified.

## License

**AGPL-3.0** – see [LICENSE](LICENSE). This plugin includes Zoraxy's plugin library, which is
part of Zoraxy (AGPL-3.0).
The [standalone wake-on-demand service](https://github.com/mikehr03/wake-on-demand) is a
separate project under the MIT license.

---

<div align="center">

<img src="docs/brand/me-logo.png" width="40" alt="ME"><br>
<sub>Made by <b>Mike Ehrenberg</b> · <a href="https://github.com/mikehr03">github.com/mikehr03</a> · <a href="LICENSE">AGPL-3.0 License</a></sub>

</div>
