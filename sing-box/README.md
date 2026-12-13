# sing-box

https://github.com/SagerNet/sing-box

## Tools

- Generate config from TOML + template (see [config.toml](config.toml) and [config.template](config.template)):
  `sing-box tools generate config.toml`
  - Top-level keys: `template`, `output`, `gateway`, `clash_api_port`
  - Sections: `[outbounds]` (`default`, `urltest`), `[[subscriptions]]` (`url` / `content` / `file`), `[direct]`, `[proxy]`, `[block]`, `[[dns_rules]]`, `[[route_rules]]`, `[[rule_sets]]`
- Self-upgrade from GitHub releases (`yvvw/my-packages` by default, verified with `checksums.txt`):
  `sing-box tools upgrade [-f] [-R <repo>]`
