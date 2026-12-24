# Configuration

[← README](../README.md)

Open the plugin's UI in Zoraxy. On first start a template `config.json` is created; edit it there.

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

## `server`

| Option | Default | Purpose |
|---|---|---|
| `name` | `Server` | Name shown in the UI and log |
| `mac` | – | MAC of the network card that receives Wake-on-LAN (required without `wake_on_demand`) |
| `ip` | – | IP used to check whether the services are up (required) |
| `broadcast` | `255.255.255.255` | Or the subnet broadcast, e.g. `192.168.1.255` |
| `timeout` | `120` | Seconds a request waits for the service |
| `wake_cooldown` | `300` | No new magic packets within this many seconds |
| `wake_port` | `9` | UDP port of the magic packet |
| `wake_packets` | `3` | Packets per wake |
| `wake_packet_interval` | `0.4` | Seconds between packets |
| `check_interval` | `1` | Seconds between port checks while waiting |
| `reachable_cache_seconds` | `5` | How long "service is up" is remembered |

## Other sections

- `services` – the services on that server, each with a `port` and an optional `name`.
- `host_service_map` – which public hostname belongs to which service.
- `forward_auth` – requests that never wake the server: `ignore_wake_paths` (path prefixes) and
  `ignore_wake_user_agents` (part of the User-Agent).
- `wake_on_demand` – optional, see [Waking through the container](container.md).

The keys are the same as in the single-server layout of the
[standalone version](https://github.com/mikehr03/wake-on-demand), just JSON instead of YAML.

## What happens to a request

| Situation | Result |
|---|---|
| Host not in `host_service_map` | ignored, Zoraxy proxies normally |
| Service is up | passes immediately |
| Service down, request matches an ignore rule | `503`, **no** wake |
| Service down | wake, request held until up, then passes |
| Server not up within `timeout` | `503` |
| With `wake_on_demand`: the container refuses (quiet hours, quarantine, UPS …) | `503`, no wait |

Requests denied by the plugin show up in Zoraxy's log as `plugin-deny:wake-on-demand-…`.
