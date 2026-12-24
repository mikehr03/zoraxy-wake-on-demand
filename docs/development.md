# Development

[← README](../README.md)

```bash
go test -race ./...
go build -ldflags "-X main.Version=1.0.0" -o wake-on-demand .
./wake-on-demand -introspect
```

## How it hooks into Zoraxy

The plugin uses Zoraxy's *dynamic capture*: for every request on a rule with the plugin's tag, Zoraxy
asks the plugin first ("sniff"). The plugin never serves content itself. It only waits and then lets
Zoraxy continue.

`mod/zoraxy_plugin` is the official plugin library from the
[Zoraxy repository](https://github.com/tobychui/zoraxy/tree/main/src/mod/plugins/zoraxy_plugin),
included unmodified.
