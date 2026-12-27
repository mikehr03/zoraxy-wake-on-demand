<div align="center">

<img src="docs/brand/banner.png" alt="zoraxy-wake-on-demand by Mike Ehrenberg: Wake-on-LAN plugin for Zoraxy" width="100%">

**A [Zoraxy](https://github.com/tobychui/zoraxy) plugin that wakes a sleeping server when someone opens one of its services.**
**No extra container, configured right in the Zoraxy UI.**

[![CI](https://github.com/mikehr03/zoraxy-wake-on-demand/actions/workflows/ci.yml/badge.svg)](https://github.com/mikehr03/zoraxy-wake-on-demand/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/mikehr03/zoraxy-wake-on-demand)](https://github.com/mikehr03/zoraxy-wake-on-demand/releases)
[![License: AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0-blue)](LICENSE)

[Install](#-install) · [Configuration](docs/configuration.md) · [With the container](docs/container.md) · [Changelog](CHANGELOG.md) · [Deutsch ↓](#-deutsch)

</div>

---

```
Request ─► Zoraxy ──asks──► plugin: service up? ──yes──► Zoraxy proxies as usual
                                  │ no
                                  ▼
                       send magic packet, hold the request,
                       poll the port until it answers ──► Zoraxy proxies as usual
                                  │ timeout
                                  ▼
                       Zoraxy answers 503 Service Unavailable
```

## ✨ Features

- **Wakes on the first request** and holds it until the port answers (configurable timeout)
- **One wake for many requests**: concurrent requests share a single wake, with a cooldown
- **Ignore rules** for background polling (path prefixes / User-Agents): these get a quick `503` instead
  of waking the server
- **Short "is up" cache**, so normal traffic adds no TCP probe per request
- **Status page and config editor** inside the Zoraxy UI, plus a "Wake now" button
- **Single static binary**, no dependencies

## ⚠️ Does it fit your network?

Zoraxy itself sends the Wake-on-LAN broadcast, and broadcasts do not cross routers or VLANs.

| Setup | Use |
|---|---|
| Zoraxy and server in the same network/VLAN | this plugin |
| Zoraxy in a DMZ / other VLAN than the server | this plugin [together with the wake-on-demand container](docs/container.md) in the server's network, or only the container |
| Another reverse proxy | the [wake-on-demand container](https://github.com/mikehr03/wake-on-demand) |

Some routers can route directed broadcasts across VLANs, but that widens what other networks can
trigger. The container is the cleaner solution.

## 🚀 Install

1. In Zoraxy open **Plugins → Open App Store** → settings → **Plugin Store Sources** → **Add Source**:
   ```
   https://github.com/mikehr03/zoraxy-wake-on-demand/releases/latest/download/index.json
   ```
2. Install **wake-on-demand** from the App Store and enable it.
3. Open the plugin's UI and enter MAC, IP, services and hostnames. All options:
   [Configuration](docs/configuration.md).
4. Assign the plugin to a tag (e.g. `wake`) and add that tag to the HTTP proxy rules of the sleeping
   server.
5. Put the server to sleep and open the site. The plugin log in Zoraxy shows `starting wake` →
   `reachable after …s`.

<details>
<summary>Install manually</summary>

Download the binary for your platform (`linux_amd64`, `linux_arm64`, `linux_arm` for Raspberry Pi 32-bit,
`windows_amd64`) from the
[latest release](https://github.com/mikehr03/zoraxy-wake-on-demand/releases/latest) and place it as:

```
<zoraxy>/plugins/wake-on-demand/wake-on-demand        (Windows: wake-on-demand.exe)
```

Make it executable (`chmod +x`) and restart Zoraxy.

</details>

### Updating

- **Zoraxy 3.3.4 or newer:** the App Store shows the new version and updates the plugin in place. Your
  configuration stays.
- **Older Zoraxy:** stop the plugin, replace the binary as in "Install manually" and restart Zoraxy.
  Uninstalling in Zoraxy deletes the plugin folder with your `config.json`, so copy the configuration
  first if you go that way.

What changed: [Changelog](CHANGELOG.md).

## 📚 More

- [Configuration](docs/configuration.md): all options, and what happens to a request
- [Waking through the container](docs/container.md): one logic and one history for both
- [Development](docs/development.md): building and testing

## License

**AGPL-3.0**, see [LICENSE](LICENSE). This plugin includes Zoraxy's plugin library, which is part of
Zoraxy (AGPL-3.0). The [standalone wake-on-demand service](https://github.com/mikehr03/wake-on-demand)
is a separate project under the MIT license.

Third-party components, including the Go parts in the finished files: [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md).
Releases after 1.1.0 carry the license texts as `licenses.zip`.

---

## 🇩🇪 Deutsch

**Ein Zoraxy-Plugin, das einen schlafenden Server weckt, sobald jemand einen seiner Dienste öffnet.**

Die Anfrage wartet, bis der Dienst antwortet. Ein eigener Container ist nicht nötig, eingerichtet wird
alles in der Zoraxy-Oberfläche. Zoraxy und der Server müssen dafür im selben Netz/VLAN sein. Steht
Zoraxy in einer DMZ, übernimmt der
[wake-on-demand-Container](docs/container.md) im Netz des Servers das Wecken.

1. In Zoraxy unter **Plugins → Open App Store** → Einstellungen → **Plugin Store Sources** die Adresse aus
   [Install](#-install) hinzufügen.
2. **wake-on-demand** installieren und aktivieren.
3. In der Plugin-Oberfläche MAC, IP, Dienste und Hostnamen eintragen.
4. Dem Plugin einen Tag geben (z. B. `wake`) und denselben Tag bei den Proxy-Regeln des Servers setzen.

---

<div align="center">

<img src="docs/brand/me-logo.png" width="40" alt="ME"><br>
<sub>Made by <b>Mike Ehrenberg</b> · <a href="https://github.com/mikehr03">github.com/mikehr03</a> · <a href="LICENSE">AGPL-3.0 License</a></sub>

</div>
