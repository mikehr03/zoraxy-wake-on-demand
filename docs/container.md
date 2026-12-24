# Waking through the wake-on-demand container

[← README](../README.md)

If you also run the [wake-on-demand container](https://github.com/mikehr03/wake-on-demand) (1.5 or
newer), the plugin can leave the waking to it. Then there is one cooldown, one history and one cost
ledger for both ways in. The plugin only holds the request and watches the port.

The container refuses a wake while the UPS runs on battery and for clients in quarantine (1.6 or
newer). Its quiet hours and its wake limit per client are **not** applied to requests from the plugin
(as of 1.6.0). Ignore rules are the plugin's own.

Zoraxy no longer has to be in the server's VLAN. It only has to reach the container's API port and the
service port.

```json
"wake_on_demand": {
  "url": "http://192.168.7.5:8080",
  "token": "token with the permission peer",
  "server": "big",
  "instance": "zoraxy-dmz"
}
```

- `token` – create it in the container under Settings → API tokens with the permission `peer`.
- `server` – the server key in the container's config. Service keys should match the container's
  (otherwise its first service of that server is used).
- `instance` – name shown in the container's history (default `zoraxy`).
- `fallback` – if the container is unreachable and `server.mac` is set, the plugin sends the magic
  packet itself. `"fallback": false` turns that off. `server.mac` is optional in this mode.

While the service is up, the plugin reports activity at most once a minute, so the container's
auto-sleep sees that the server is in use. When the container refuses (e.g. on battery), Zoraxy
answers `503` right away (`plugin-deny:wake-on-demand-blocked`).
