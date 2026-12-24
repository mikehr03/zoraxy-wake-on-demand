# Changelog

All notable changes to zoraxy-wake-on-demand.

## 1.1.0 – 2026-12-24

Drop-in update: an existing `config.json` keeps working and behaves as before.

### Waking through the wake-on-demand container (optional)

- New section `wake_on_demand` (`url`, `token`, `server`, `instance`, `fallback`): the plugin asks the
  [wake-on-demand container](https://github.com/mikehr03/wake-on-demand) (1.5 or newer) to wake the
  server. Zoraxy no longer has to be in the server's network, and both share one cooldown, one history
  and one cost ledger. Setup: [docs/container.md](docs/container.md).
- If the container is unreachable and `server.mac` is set, the plugin sends the magic packet itself.
  `"fallback": false` turns that off.
- When the container refuses (UPS on battery, client in quarantine), Zoraxy answers `503` right away,
  shown in its log as `plugin-deny:wake-on-demand-blocked`.
- The plugin reports activity to the container, so auto-sleep sees that the server is in use.
- The status page shows which way is used and why a wake was refused. The container's dashboard lists
  the plugin with its version (container 1.6 or newer).

### Look and documentation

- New icon and banner.
- Short README; all options with their defaults are in [docs/configuration.md](docs/configuration.md).

## 1.0.0 – 2026-12-03

First release: wake on the first request, hold it until the service is up, ignore rules, status page
and config editor in Zoraxy, install through the Zoraxy App Store.
